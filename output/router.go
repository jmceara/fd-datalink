package output

import (
	"context"
	"math/rand/v2"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jmceara/fd-datalink/aircraft"
	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/engine"
	"github.com/jmceara/fd-datalink/message"
)

// QueueSize is how many messages one output holds while it is slow or down.
const QueueSize = 1024

// Status is the state of one output.
type Status struct {
	ID        string
	Type      string
	Enabled   bool
	Sent      uint64
	Dropped   uint64
	Errors    uint64
	LastError string
	LastSent  time.Time
}

type job struct {
	line []byte
	at   time.Time
}

type running struct {
	cfg     config.Output
	render  renderer
	filter  *Filter
	station func() string
	q       chan job
	stop    chan struct{}
	done    chan struct{}

	sent, dropped, errs atomic.Uint64
	mu                  sync.Mutex
	lastErr             string
	lastSent            time.Time
}

// Router distributes engine events to the configured outputs.
type Router struct {
	station func() string
	logf    func(string, ...any)
	backoff func(attempt int) time.Duration
	lookup  aircraft.Lookup
	// frames is set while an output takes the link frames; changed wakes Run to subscribe or stop.
	frames  atomic.Bool
	changed chan struct{}

	mu   sync.Mutex
	outs map[string]*running
	bad  map[string]Status // outputs that could not be built (the reason is the LastError)
}

// Options configures a Router.
type Options struct {
	// Station returns the configured station id ("XX-ICAO"); the mode is appended per message.
	Station func() string
	Logf    func(string, ...any)
	// Backoff returns the wait before reconnect attempt n (1-based); default exponential with jitter, 60 s at most.
	Backoff func(attempt int) time.Duration
	// Aircraft gives the aircraft data the json and text formats add; nil for none.
	Aircraft aircraft.Lookup
}

// NewRouter returns a Router with no outputs; Apply sets them.
func NewRouter(o Options) *Router {
	r := &Router{station: o.Station, logf: o.Logf, backoff: o.Backoff, lookup: o.Aircraft, changed: make(chan struct{}, 1),
		outs: map[string]*running{}, bad: map[string]Status{}}
	if r.station == nil {
		r.station = func() string { return "" }
	}
	if r.logf == nil {
		r.logf = func(string, ...any) {}
	}
	if r.backoff == nil {
		r.backoff = defaultBackoff
	}
	return r
}

func defaultBackoff(n int) time.Duration {
	d := time.Second << min(n-1, 6)
	if d > 60*time.Second {
		d = 60 * time.Second
	}
	return d/2 + time.Duration(rand.Int64N(int64(d/2)+1))
}

func build(o config.Output, ext string) (sink, error) {
	switch o.Type {
	case "udp":
		return newUDP(o.Address)
	case "tcp":
		return newTCP(o.Address)
	case "airframes":
		addr := o.Address
		if addr == "" {
			addr = config.DefaultAirframes
		}
		return newUDP(addr)
	case "mqtt":
		return newMQTT(o.Address, o.Topic, o.Username, string(o.Password))
	case "file":
		return newFile(o.Dir, o.KeepDays, o.Rotate == "hourly", ext)
	case "program":
		return newProgram(o.Command)
	}
	return nil, errUnknownType
}

type typeError string

func (e typeError) Error() string { return string(e) }

const errUnknownType = typeError("unknown output type")

// Apply makes the running outputs match the configuration: a changed output is restarted, a removed or
// disabled one is stopped (its queue is discarded), a new one is started.
func (r *Router) Apply(outs []config.Output) {
	r.mu.Lock()
	defer r.mu.Unlock()
	want := map[string]config.Output{}
	for _, o := range outs {
		if o.Enabled {
			want[o.ID] = o
		}
	}
	for id, run := range r.outs {
		if o, ok := want[id]; !ok || o != run.cfg {
			run.shutdown()
			delete(r.outs, id)
		}
	}
	r.bad = map[string]Status{}
	for _, o := range outs {
		if !o.Enabled {
			r.bad[o.ID] = Status{ID: o.ID, Type: o.Type}
			continue
		}
		if _, ok := r.outs[o.ID]; ok {
			continue
		}
		f, err := ParseFilter(o.Filter)
		render := newRenderer(o, r.lookup)
		var s sink
		if err == nil {
			s, err = build(o, render.ext())
		}
		if err != nil {
			r.bad[o.ID] = Status{ID: o.ID, Type: o.Type, Enabled: true, LastError: err.Error()}
			r.logf("output %s: %v", o.ID, err)
			continue
		}
		run := &running{cfg: o, render: render, filter: f, station: r.station, q: make(chan job, QueueSize), stop: make(chan struct{}), done: make(chan struct{})}
		go run.loop(s, r.backoff, r.logf)
		r.outs[o.ID] = run
	}
	frames := false
	for _, o := range r.outs {
		frames = frames || o.cfg.IncludeFrames
	}
	if r.frames.Swap(frames) != frames {
		select {
		case r.changed <- struct{}{}:
		default:
		}
	}
}

// Run sends every event of the engine until ctx ends, then stops the outputs. The link frames are read only while
// an output takes them.
func (r *Router) Run(ctx context.Context, e *engine.Engine) {
	ev, cancel := e.Subscribe(1024)
	defer cancel()
	defer r.Close()
	var fr <-chan engine.Frame
	stopFrames := func() {}
	defer func() { stopFrames() }()
	follow := func() {
		switch on := r.frames.Load(); {
		case on && fr == nil:
			fr, stopFrames = e.SubscribeFrames(1024)
		case !on && fr != nil:
			stopFrames()
			fr, stopFrames = nil, func() {}
		}
	}
	follow()
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.changed:
			follow()
		case f, ok := <-fr:
			if ok {
				r.SendFrame(f)
			}
		case x, ok := <-ev:
			if !ok {
				return
			}
			r.Send(x.Record.Msg)
		}
	}
}

func (r *Router) running() []*running {
	r.mu.Lock()
	defer r.mu.Unlock()
	outs := make([]*running, 0, len(r.outs))
	for _, o := range r.outs {
		outs = append(outs, o)
	}
	return outs
}

// stationID is what an output sends as its station: the configured one with the mode appended.
func (o *running) stationID(mode message.Mode) string {
	return StationID(o.station(), mode)
}

// SendFrame queues a link frame for the outputs that take frames (json and text with include_frames; a frame whose
// check failed only with include_corrupted). Filters apply to messages, not to frames.
func (r *Router) SendFrame(f engine.Frame) {
	for _, o := range r.running() {
		if line := o.render.frame(f, o.stationID(f.Mode)); line != nil {
			o.enqueue(job{line: line, at: f.Time})
		}
	}
}

// Send queues a message for every output whose filter accepts it, in the output's format. In the acarsdec format
// (and so to airframes.io) the messages that are not ACARS (Message.App set: ATN applications, HFDL reports, XID
// positions of VDL mode 2) are not sent; basestation sends only positions with an address.
func (r *Router) Send(m message.Message) {
	outs := r.running()
	cat := ""
	for _, o := range outs {
		if o.filter != nil && len(o.filter.terms) > 0 {
			if cat == "" {
				cat = categoryOf(m)
			}
			if !o.filter.Match(m, cat) {
				continue
			}
		}
		line := o.render.message(m, o.stationID(m.Mode))
		if line == nil {
			continue
		}
		o.enqueue(job{line: line, at: m.Time})
	}
}

// enqueue adds a job; when the queue is full the oldest is dropped and counted.
func (o *running) enqueue(j job) {
	select {
	case o.q <- j:
	default:
		select { // full: drop the oldest, keep the newest
		case <-o.q:
			o.dropped.Add(1)
		default:
		}
		select {
		case o.q <- j:
		default:
			o.dropped.Add(1)
		}
	}
}

// Status lists every configured output, by id.
func (r *Router) Status() []Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Status
	for _, s := range r.bad {
		out = append(out, s)
	}
	for _, o := range r.outs {
		o.mu.Lock()
		out = append(out, Status{ID: o.cfg.ID, Type: o.cfg.Type, Enabled: true, Sent: o.sent.Load(), Dropped: o.dropped.Load(),
			Errors: o.errs.Load(), LastError: o.lastErr, LastSent: o.lastSent})
		o.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Close stops every output.
func (r *Router) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, o := range r.outs {
		o.shutdown()
		delete(r.outs, id)
	}
}

func (o *running) shutdown() {
	close(o.stop)
	<-o.done
}

// loop sends the queue in order; after an error it waits (back-off) and retries the same message.
func (o *running) loop(s sink, backoff func(int) time.Duration, logf func(string, ...any)) {
	defer close(o.done)
	defer func() {
		if p := recover(); p != nil {
			logf("output %s: panic: %v", o.cfg.ID, p)
		}
		s.close()
	}()
	for {
		select {
		case <-o.stop:
			return
		case j := <-o.q:
			for attempt := 1; ; attempt++ {
				err := s.send(j.line, j.at)
				if err == nil {
					o.sent.Add(1)
					o.mu.Lock()
					o.lastErr, o.lastSent = "", time.Now()
					o.mu.Unlock()
					break
				}
				o.errs.Add(1)
				o.mu.Lock()
				o.lastErr = err.Error()
				o.mu.Unlock()
				if attempt == 1 {
					logf("output %s: %v", o.cfg.ID, err)
				}
				select {
				case <-o.stop:
					return
				case <-time.After(backoff(attempt)):
				}
			}
		}
	}
}
