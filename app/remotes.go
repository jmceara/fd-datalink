package app

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jmceara/fd-datalink/api"
	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/engine"
	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-datalink/remote"
	"github.com/jmceara/fd-sdr/driver"
	"github.com/jmceara/fd-sdr/driver/rtltcp"
	"github.com/jmceara/fd-sdr/driver/spyserver"
)

// Remote receivers run beside the devices under the same follower: an OpenWebRX site through the remote
// package, an IQ server (SpyServer, rtl_tcp) as a device with one channel, tried again with the same growing
// waits and given up the same way.

const (
	// rtltcpRate is a low rate rtl_tcp dongles accept: one channel needs no more, and the network is not ours.
	rtltcpRate = 240000
	// spyMinRate is the narrowest stream asked from a SpyServer; tuneAside keeps the channel off the centre
	// spike of the receiver.
	spyMinRate = 48000
	tuneAside  = 50000
)

// remoteStatus is what the follower knows about one remote receiver.
type remoteStatus struct {
	api.RemoteState
	day int
}

func (r *Receiver) userAgent() string {
	if r.o.Version == "" {
		return "fd-datalink"
	}
	return "fd-datalink/" + r.o.Version
}

// syncRemotes starts, restarts and stops the sessions as the configuration says.
func (r *Receiver) syncRemotes(ctx context.Context, c *config.Config, runs map[string]*deviceRun) {
	want := map[string]bool{}
	sites := map[string]bool{} // the hosts that already have a session
	for _, e := range c.Remotes {
		if !e.Enabled {
			continue
		}
		var link remote.Link
		if e.Type == "openwebrx" {
			var err error
			if link, err = remote.ParseLink(e.URL); err != nil {
				continue // the configuration refuses such an address
			}
			if sites[link.Host] && !e.ExtraSession {
				if cur := runs[e.ID]; cur != nil {
					cur.stop()
					delete(runs, e.ID)
				}
				want[e.ID] = true
				r.setRemote(e.ID, api.RemoteState{State: "other_session"})
				continue
			}
			sites[link.Host] = true
		}
		want[e.ID] = true
		key := hashOf(e, r.restarts(e.ID))
		if cur := runs[e.ID]; cur != nil {
			if cur.key == key {
				continue
			}
			cur.stop()
		}
		rctx, cancel := context.WithCancel(ctx)
		run := &deviceRun{key: key, cancel: cancel, done: make(chan struct{})}
		runs[e.ID] = run
		go func() {
			defer close(run.done)
			defer func() {
				if p := recover(); p != nil {
					r.o.Logf("remote %s: panic: %v", e.ID, p)
				}
			}()
			if e.Type == "openwebrx" {
				r.runSite(rctx, e, link)
			} else {
				r.runIQ(rctx, e)
			}
		}()
	}
	for id, run := range runs {
		if !want[id] {
			run.stop()
			delete(runs, id)
		}
	}
	r.dropRemotes(want)
}

// runSite listens to an OpenWebRX site.
func (r *Receiver) runSite(ctx context.Context, e config.Remote, link remote.Link) {
	channel := engine.ChannelInfo{ID: "remote:" + e.ID, FreqHz: e.FreqHz, SampleRate: remote.AudioRate, Station: link.Host}
	var in *engine.Input
	drop := func() {
		if in != nil {
			r.eng.Remove(in)
			in = nil
		}
	}
	defer drop()
	remote.NewClient(remote.Config{
		Link: link, FreqHz: e.FreqHz, Mode: e.Mode, SiteDecodes: e.Decode == "site",
		Profile: e.Profile, AllowProfile: e.AllowProfile, UserAgent: r.userAgent(), Delays: r.o.RemoteDelays,
		OnState: func(s remote.State) {
			if s.Kind != remote.StateReceiving && s.Kind != remote.StateError {
				drop() // a new session is a new stream of samples
			}
			if s.Kind != remote.StateStopped {
				r.o.Logf("remote %s (%s): %s %s", e.ID, link.Host, s.Kind, s.Detail)
			}
			st := api.RemoteState{State: s.Kind, Detail: s.Detail, Ends: s.Ends, Wanted: s.Wanted, Profiles: s.Profiles}
			if s.RetryIn > 0 {
				st.RetryAt = r.o.Now().Add(s.RetryIn)
			}
			r.setRemote(e.ID, st)
		},
		OnMessage: r.eng.Ingest,
		OnAudio: func(a []float32, at time.Time) {
			if in == nil {
				var err error
				if in, err = r.eng.Input(channel); err != nil {
					r.o.Logf("remote %s: %v", e.ID, err)
					return
				}
			}
			in.Audio(a, at)
		},
	}).Run(ctx)
}

// openIQ opens the IQ server of a remote entry and says where to tune it.
func (r *Receiver) openIQ(ctx context.Context, e config.Remote) (dev driver.Device, rate int, err error) {
	if r.o.OpenRemote != nil {
		return r.o.OpenRemote(ctx, e)
	}
	if e.Type == "kiwisdr" {
		d, err := remote.OpenKiwi(ctx, remote.KiwiOptions{Addr: e.URL, Ident: r.userAgent()})
		if err != nil {
			return nil, 0, err
		}
		return d, remote.KiwiRate, nil
	}
	if e.Type == "spyserver" {
		d, err := spyserver.Open(ctx, spyserver.Options{Addr: e.URL, ClientName: r.userAgent(), PickRate: narrowRate, NoReconnect: true})
		if err != nil {
			return nil, 0, err
		}
		return d, d.Rate(), nil
	}
	d, err := rtltcp.Open(ctx, rtltcp.Options{Addr: e.URL, Rate: rtltcpRate, NoReconnect: true})
	if err != nil {
		return nil, 0, err
	}
	return d, rtltcpRate, nil
}

// narrowRate picks the lowest offered rate of at least spyMinRate, a multiple of the channel rate when there is one.
func narrowRate(rates []int) int {
	best, bestAny := 0, 0
	for _, v := range rates {
		if v < spyMinRate {
			continue
		}
		if bestAny == 0 || v < bestAny {
			bestAny = v
		}
		// an exact decimation is worth a stream up to twice as wide
		if v%engine.ChannelRate == 0 && (best == 0 || v < best) {
			best = v
		}
	}
	if best != 0 && best <= 8*bestAny {
		return best
	}
	return bestAny
}

// centreFor tunes beside the channel; a receiver that cannot go there (read-only) is asked for the channel
// itself, and one that cannot even do that is received where it already is.
func centreFor(dev driver.Device, freq int64, rate int) int64 {
	aside := min(int64(tuneAside), int64(rate/4))
	for _, c := range []int64{freq + aside, freq} {
		if dev.SetCenter(c) == nil {
			return c
		}
	}
	return 0
}

// runIQ receives one channel from an IQ server.
func (r *Receiver) runIQ(ctx context.Context, e config.Remote) {
	delays := r.o.RemoteDelays
	if delays == nil {
		delays = remote.DefaultDelays
	}
	failures := 0
	for ctx.Err() == nil {
		r.setRemote(e.ID, api.RemoteState{State: remote.StateConnecting})
		started := time.Now()
		dev, rate, err := r.openIQ(ctx, e)
		if err == nil {
			if e.Type == "rtltcp" {
				r.applyDirectSampling(dev, config.Device{ID: e.ID, Driver: "rtltcp"}, e.FreqHz)
			}
			if e.Type == "kiwisdr" {
				if err = dev.SetCenter(e.FreqHz + engine.HFDLOffsetHz); err != nil { // the narrow window sits on the carrier
					dev.Close()
				}
			} else {
				centreFor(dev, e.FreqHz, rate)
			}
		}
		if err == nil {
			err = r.feedIQ(ctx, e, dev)
			if err == nil {
				err = driver.ErrLost
			}
		}
		if ctx.Err() != nil {
			break
		}
		if time.Since(started) >= time.Minute {
			failures = 0
		}
		if failures >= len(delays) {
			r.o.Logf("remote %s: gave up: %v", e.ID, err)
			r.setRemote(e.ID, api.RemoteState{State: remote.StateGaveUp, Detail: err.Error()})
			return
		}
		wait := delays[failures]
		failures++
		state := remote.StateRetrying
		if errors.Is(err, driver.ErrBusy) {
			state = remote.StateFull
		}
		r.o.Logf("remote %s: %v (retry in %s)", e.ID, err, wait)
		r.setRemote(e.ID, api.RemoteState{State: state, Detail: err.Error(), RetryAt: r.o.Now().Add(wait)})
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}

// feedIQ runs the device into the engine until it stops.
func (r *Receiver) feedIQ(ctx context.Context, e config.Remote, dev driver.Device) error {
	feed := &engine.DeviceFeed{Device: dev, Logf: r.o.Logf, Now: r.o.Now,
		Channels: []engine.ChannelInfo{remoteChannel(e)},
		OnTuned: func(centre int64, rate int) {
			st := api.RemoteState{State: remote.StateReceiving}
			signal := e.FreqHz
			if e.Mode == config.ModeHFDL {
				signal += engine.HFDLOffsetHz
			}
			if math.Abs(float64(signal-centre)) > float64(rate)/2-4000 {
				st = api.RemoteState{State: remote.StateRetuned, Detail: "the receiver is tuned elsewhere"}
			}
			r.setRemote(e.ID, st)
		}}
	return feed.Run(ctx, r.eng)
}

func (r *Receiver) remoteLocked(id string) *remoteStatus {
	if r.remoteSt == nil {
		r.remoteSt = map[string]*remoteStatus{}
	}
	s := r.remoteSt[id]
	if s == nil {
		s = &remoteStatus{RemoteState: api.RemoteState{ID: id}}
		r.remoteSt[id] = s
	}
	return s
}

// setRemote replaces the state, keeping the day's count.
func (r *Receiver) setRemote(id string, st api.RemoteState) {
	r.devMu.Lock()
	defer r.devMu.Unlock()
	s := r.remoteLocked(id)
	st.ID, st.Messages = id, s.Messages
	if st.State == remote.StateStopped {
		st.State = ""
	}
	s.RemoteState = st
}

// countRemotes keeps today's total of every entry from the finished messages: a copy merged into a message of
// this station's own receivers counts for them, not for the remote one.
func (r *Receiver) countRemotes(ctx context.Context) {
	events, stop := r.eng.Subscribe(256)
	defer stop()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-events:
			if !ok {
				return
			}
			m := ev.Record.Msg
			if m.Origin != message.OriginRemote {
				continue
			}
			for _, e := range r.cfg.Current().Remotes {
				if e.Enabled && api.RemoteHost(e) == m.Station && math.Abs(m.FreqHz-float64(e.FreqHz)) < 1 {
					r.devMu.Lock()
					s := r.remoteLocked(e.ID)
					r.todayLocked(s)
					s.Messages++
					r.devMu.Unlock()
					break
				}
			}
		}
	}
}

// todayLocked starts the count again when the day changed.
func (r *Receiver) todayLocked(s *remoteStatus) {
	if day := r.o.Now().YearDay(); day != s.day {
		s.day, s.Messages = day, 0
	}
}

func (r *Receiver) dropRemotes(keep map[string]bool) {
	r.devMu.Lock()
	defer r.devMu.Unlock()
	for id := range r.remoteSt {
		if !keep[id] {
			delete(r.remoteSt, id)
		}
	}
}

// remoteStates lists what is known about the remote receivers.
func (r *Receiver) remoteStates() []api.RemoteState {
	r.devMu.Lock()
	defer r.devMu.Unlock()
	var out []api.RemoteState
	for _, e := range r.cfg.Current().Remotes {
		if s := r.remoteSt[e.ID]; s != nil {
			r.todayLocked(s)
			out = append(out, s.RemoteState)
		}
	}
	return out
}

func (r *Receiver) restarts(id string) int {
	r.devMu.Lock()
	defer r.devMu.Unlock()
	return r.again[id]
}

// restartRemote opens a new session for an entry that ended (the operator asked).
func (r *Receiver) restartRemote(id string) bool {
	for _, e := range r.cfg.Current().Remotes {
		if e.ID == id && e.Enabled {
			r.devMu.Lock()
			if r.again == nil {
				r.again = map[string]int{}
			}
			r.again[id]++
			r.devMu.Unlock()
			return true
		}
	}
	return false
}

// remoteChannel is the one channel of an IQ server entry.
func remoteChannel(e config.Remote) engine.ChannelInfo {
	ci := engine.ChannelInfo{ID: "remote:" + e.ID, FreqHz: e.FreqHz, Station: api.RemoteHost(e)}
	switch e.Mode {
	case config.ModeVDL2:
		ci.Mode = message.ModeVDL2
	case config.ModeHFDL:
		ci.Mode = message.ModeHFDL
	}
	return ci
}
