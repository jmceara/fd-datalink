package app

import (
	"context"
	"errors"
	"sync"

	"github.com/jmceara/fd-sdr/driver"
	"github.com/jmceara/fd-sdr/share"

	"git.jonis.com.br/jmaurin/fd-datalink/api"
	"git.jonis.com.br/jmaurin/fd-datalink/config"
)

// SharedDriver is the driver name of a device that is not a dongle of its own but a share of one the host
// application's other receiver holds. It exists only when Options.Shared is set.
const SharedDriver = "shared"

// requestFor asks the host for the channels of a shared device.
func (r *Receiver) requestFor(d config.Device, chans []config.Channel) (share.Lease, error) {
	if r.o.Shared == nil {
		return nil, errors.New("sharing a dongle is not available here")
	}
	req := share.Request{Name: "datalink", AllowTimeShare: d.AllowTimeShare}
	for _, c := range chans {
		req.FreqsHz = append(req.FreqsHz, c.FreqHz)
	}
	return r.o.Shared.Attach(req)
}

// holdLease remembers the lease of a shared device (its measured fraction is read live) and, for a time-shared one,
// opens a period the statistics mark.
func (r *Receiver) holdLease(id string, l share.Lease, timeShared bool) {
	r.devMu.Lock()
	defer r.devMu.Unlock()
	if r.leases == nil {
		r.leases, r.periods = map[string]share.Lease{}, map[string][]api.SharePeriod{}
	}
	r.leases[id] = l
	if timeShared {
		r.periods[id] = append(r.periods[id], api.SharePeriod{Start: r.o.Now()})
		if n := len(r.periods[id]); n > 200 {
			r.periods[id] = r.periods[id][n-200:]
		}
	}
}

// releaseLease closes the open period of the device.
func (r *Receiver) releaseLease(id string) {
	r.devMu.Lock()
	defer r.devMu.Unlock()
	delete(r.leases, id)
	if p := r.periods[id]; len(p) > 0 && p[len(p)-1].End.IsZero() {
		p[len(p)-1].End = r.o.Now()
	}
}

// sharedDevice makes a lease look like a device: the feed that mixes channels out of a dongle's blocks does not
// care that the dongle is held by someone else, and the centre and the gain follow the owner.
type sharedDevice struct {
	lease share.Lease
	done  chan struct{}
	once  sync.Once
	wg    sync.WaitGroup
}

func newSharedDevice(l share.Lease) *sharedDevice {
	return &sharedDevice{lease: l, done: make(chan struct{})}
}

func (s *sharedDevice) Info() driver.Info {
	return driver.Info{ID: "shared:" + s.lease.Offer().Device, Driver: SharedDriver}
}
func (s *sharedDevice) Capabilities() driver.Capabilities { return driver.Capabilities{} }
func (s *sharedDevice) SetCenter(int64) error             { return nil }
func (s *sharedDevice) SetSampleRate(int) error           { return nil }
func (s *sharedDevice) SetGain(driver.GainSpec) error     { return nil }
func (s *sharedDevice) SetPPM(int) error                  { return nil }
func (s *sharedDevice) SetBiasTee(bool) error             { return nil }
func (s *sharedDevice) Done() <-chan struct{}             { return s.done }

// Start pumps the lease's blocks into sink until ctx ends or the lease is closed.
func (s *sharedDevice) Start(ctx context.Context, sink driver.Sink) error {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.once.Do(func() { close(s.done) })
		for {
			select {
			case <-ctx.Done():
				return
			case b, ok := <-s.lease.Blocks():
				if !ok {
					return
				}
				sink.Push(b)
			}
		}
	}()
	return nil
}

// Close ends the lease and waits for the pump.
func (s *sharedDevice) Close() error {
	s.lease.Close()
	s.wg.Wait()
	s.once.Do(func() { close(s.done) })
	return nil
}
