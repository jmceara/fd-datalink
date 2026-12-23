package app

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jmceara/fd-datalink/api"
	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/engine"
	"github.com/jmceara/fd-sdr/driver"
	"github.com/jmceara/fd-sdr/share"
)

// deviceRun is one receiver running under the supervisor: it is restarted, with back-off, when it fails, and
// stopped when its configuration changes or goes away.
type deviceRun struct {
	key    [32]byte
	cancel context.CancelFunc
	done   chan struct{}
}

func (d *deviceRun) stop() {
	d.cancel()
	<-d.done
}

// syncDevices starts a run for every enabled device with channels, restarts one whose configuration (or whose
// channels) changed and stops the ones that are gone.
func (r *Receiver) syncDevices(ctx context.Context, c *config.Config, runs map[string]*deviceRun) {
	want := map[string]bool{}
	extra := tableChannels(c, r.hf.table.Table())
	hop := hopping{On: !c.HFDL.Schedule.Off, Dwell: dwellOf(c)}
	for _, d := range c.Devices {
		if !d.Enabled {
			continue
		}
		chans := channelsFor(c, d, extra)
		if len(chans) == 0 {
			continue
		}
		want[d.ID] = true
		key := hashOf(d, chans, hop)
		if cur := runs[d.ID]; cur != nil {
			if cur.key == key {
				continue
			}
			cur.stop()
		}
		rctx, cancel := context.WithCancel(ctx)
		run := &deviceRun{key: key, cancel: cancel, done: make(chan struct{})}
		runs[d.ID] = run
		go func() {
			defer close(run.done)
			defer func() {
				if p := recover(); p != nil {
					r.o.Logf("device %s: panic: %v", d.ID, p)
				}
			}()
			r.runDevice(rctx, d, chans, hop)
		}()
	}
	for id, run := range runs {
		if !want[id] {
			run.stop()
			delete(runs, id)
		}
	}
}

// hopping is how the HFDL band planner runs: on, and the dwell on a band (exported fields: part of the run's key).
type hopping struct {
	On    bool
	Dwell time.Duration
}

// runDevice opens the device and feeds the engine from it, again and again until ctx ends.
func (r *Receiver) runDevice(ctx context.Context, d config.Device, chans []config.Channel, hop hopping) {
	plan, err := planWith(d, chans, planRates, hop.On)
	if d.Driver == "iqfile" || d.Driver == SharedDriver { // the feed validates the channels against the center and rate it really gets
		// a recording is fixed: the feed validates the channels against its own center and rate
		plan, err = Plan{}, nil
		for _, c := range chans {
			plan.Channels = append(plan.Channels, engine.ChannelInfo{ID: c.ID, FreqHz: c.FreqHz, Mode: linkMode(c)})
		}
	}
	if err != nil {
		r.o.Logf("device %s: %v", d.ID, err)
		return
	}
	for _, s := range plan.Skipped {
		r.o.Logf("device %s: %s", d.ID, s)
	}
	wait := time.Second
	defer r.setState(d.ID, api.DeviceState{State: "stopped"})
	for ctx.Err() == nil {
		r.setState(d.ID, api.DeviceState{State: "starting"})
		var lease share.Lease
		var dev driver.Device
		var err error
		if d.Driver == SharedDriver {
			if lease, err = r.requestFor(d, chans); err == nil {
				dev = newSharedDevice(lease)
				o := lease.Offer()
				r.setState(d.ID, api.DeviceState{State: "starting", Shared: o.Mode.String(), SharedWith: o.Device, Reason: o.Reason})
				r.holdLease(d.ID, lease, o.Mode == share.TimeShared)
			}
		} else {
			o := d
			if d.Driver == "spyserver" && o.SampleRate == 0 {
				o.SampleRate = plan.Rate
			}
			dev, err = r.o.Opener.Open(ctx, o)
		}
		if err == nil {
			if lease == nil && d.Driver != "iqfile" && d.Driver != "spyserver" {
				plan = r.replan(d, chans, plan, dev.Capabilities(), hop.On)
			}
			if lease == nil {
				r.applyDirectSampling(dev, d, plan.Center)
			}
			r.applySettings(dev, d)
			turns := len(plan.Turns)
			rate := plan.Rate
			if d.Driver == "spyserver" {
				rate = 0 // the server's own rates: the one chosen when it was opened stands
			}
			var tune *tuning
			var caps *api.DeviceCaps
			if lease == nil { // a shared dongle is set up by its owner
				tune = r.newTuning(dev, d)
				caps = capsOf(dev.Capabilities())
				r.holdTuning(d.ID, tune)
			}
			var hp *hopper
			switch {
			case plan.Hop:
				hp = newHopper(d.ID, plan, r.hf.bands, r.eng.Status, r.o.Logf)
				plan.Center = hp.next(r.o.Now())
			case turns > 1:
				r.o.Logf("device %s: the channels do not fit in one window: taking turns between %d", d.ID, turns)
				r.holdLease(d.ID, nil, true)
			}
			feed := &engine.DeviceFeed{ID: d.ID, Device: dev, Logf: r.o.Logf, Center: plan.Center, Rate: rate, Channels: plan.Channels, Turns: plan.Turns, Now: r.o.Now,
				CorrectIQ: lease == nil && d.IQCorrectionOn(),
				OnTuned: func(centre int64, rate int) {
					st := api.DeviceState{State: "running", CentreHz: float64(centre), SampleRate: rate, Caps: caps, Skipped: len(plan.Skipped), Turns: turns}
					if lease != nil {
						o := lease.Offer()
						st.Shared, st.SharedWith, st.Reason = o.Mode.String(), o.Device, o.Reason
						st.Turns = len(o.Centres)
					}
					r.setState(d.ID, st)
				}}
			if hp != nil {
				feed.Choose, feed.Dwell = hp.next, hop.Dwell
			}
			if tune != nil {
				feed.OnRaw = tune.raw
				if tune.drift != nil {
					feed.OnCarrier = tune.carrier
				}
			}
			started := time.Now()
			err = feed.Run(ctx, r.eng)
			if tune != nil {
				r.holdTuning(d.ID, nil)
				tune.close()
			}
			if hp != nil {
				r.hf.bands.release(d.ID)
			} else if lease != nil || turns > 1 {
				r.releaseLease(d.ID)
			}
			if time.Since(started) > time.Minute {
				wait = time.Second
			}
			if err == nil && ctx.Err() == nil {
				return // a recording that ended
			}
		}
		if ctx.Err() != nil {
			return
		}
		r.o.Logf("device %s: %v (retry in %s)", d.ID, err, wait)
		r.setState(d.ID, api.DeviceState{State: "retrying", Error: err.Error()})
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		limit := 30 * time.Second
		if errors.Is(err, driver.ErrBusy) {
			limit = time.Minute // someone else holds the dongle
		}
		wait = min(wait*2, limit)
	}
}

// replan makes the plan again with the rates the open receiver offers, when it does not offer the planned one; if no
// plan can be made the first one stands and the receiver's refusal is what the operator reads.
func (r *Receiver) replan(d config.Device, chans []config.Channel, plan Plan, caps driver.Capabilities, hop bool) Plan {
	rates := ratesFor(caps)
	if d.SampleRate != 0 || slices.Contains(rates, plan.Rate) {
		return plan
	}
	p, err := planWith(d, chans, rates, hop)
	if err != nil {
		r.o.Logf("device %s: %v", d.ID, err)
		return plan
	}
	for _, s := range p.Skipped {
		r.o.Logf("device %s: %s", d.ID, s)
	}
	return p
}

// capsOf is what the interface needs to know of a receiver.
func capsOf(c driver.Capabilities) *api.DeviceCaps {
	return &api.DeviceCaps{GainsDB: c.GainsDB, SampleRates: c.SampleRates, BiasTee: c.BiasTee, BiasTeeLocked: c.BiasTeeLocked, PPM: c.PPM, DirectSample: c.DirectSample}
}

func (r *Receiver) holdTuning(id string, t *tuning) {
	r.devMu.Lock()
	defer r.devMu.Unlock()
	if r.tunings == nil {
		r.tunings = map[string]*tuning{}
	}
	if t == nil {
		delete(r.tunings, id)
		return
	}
	r.tunings[id] = t
}

func (r *Receiver) setState(id string, s api.DeviceState) {
	s.ID = id
	r.devMu.Lock()
	defer r.devMu.Unlock()
	if r.devSt == nil {
		r.devSt = map[string]api.DeviceState{}
	}
	r.devSt[id] = s
}

// deviceStates lists the devices the supervisor has run, in configuration order.
func (r *Receiver) deviceStates() []api.DeviceState {
	r.devMu.Lock()
	defer r.devMu.Unlock()
	var out []api.DeviceState
	for _, d := range r.cfg.Current().Devices {
		if s, ok := r.devSt[d.ID]; ok && s.State != "stopped" {
			if l := r.leases[d.ID]; l != nil && s.Shared == share.TimeShared.String() {
				s.Fraction = l.Fraction() // measured now, not when the device started
			}
			s.Periods = append([]api.SharePeriod(nil), r.periods[d.ID]...)
			if t := r.tunings[d.ID]; t != nil {
				if db, smart, ppm := t.live(); s.State == "running" {
					s.PPMApplied = &ppm
					if smart {
						s.SmartGainDB = &db
					}
				}
			}
			out = append(out, s)
		}
	}
	return out
}
