package engine

import (
	"context"
	"errors"
	"math"
	"sync"
	"sync/atomic"

	"github.com/jmceara/fd-sdr/calib"
)

// Calibration errors.
var (
	ErrDeviceNotRunning = errors.New("engine: the device is not receiving")
	ErrNotTuned         = errors.New("engine: the frequency is not inside the band the device receives now")
	ErrCalibrationBusy  = errors.New("engine: a calibration of this device is already running")
)

// CarrierMeasurement is the frequency of a known carrier as a device sees it.
type CarrierMeasurement struct {
	MeasuredHz float64
	SNRDB      float64
}

type calRequest struct {
	nearHz int64
	reply  chan calReply // buffered 1: the feed never waits for the caller
}

type calReply struct {
	cap *calib.Capture
	err error
}

type calRun struct {
	req *calRequest
	cap *calib.Capture
}

// calHub holds the calibration requests the feeds have not taken yet.
type calHub struct {
	pending atomic.Int32
	mu      sync.Mutex
	req     map[string]*calRequest
}

func (h *calHub) take(device string) *calRequest {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.req[device]
	if r != nil {
		delete(h.req, device)
		h.pending.Add(-1)
	}
	return r
}

// MeasureCarrier measures the strongest carrier near nearHz as the device sees it, from about a second of its
// stream. The frequency must lie in the band the device receives now; ctx bounds the wait.
func (e *Engine) MeasureCarrier(ctx context.Context, device string, nearHz int64) (CarrierMeasurement, error) {
	req := &calRequest{nearHz: nearHz, reply: make(chan calReply, 1)}
	h := &e.cal
	h.mu.Lock()
	if h.req == nil {
		h.req = map[string]*calRequest{}
	}
	if h.req[device] != nil {
		h.mu.Unlock()
		return CarrierMeasurement{}, ErrCalibrationBusy
	}
	h.req[device] = req
	h.pending.Add(1)
	h.mu.Unlock()
	var r calReply
	select {
	case r = <-req.reply:
	case <-ctx.Done():
		if h.take(device) != nil {
			return CarrierMeasurement{}, ErrDeviceNotRunning // no feed ever took it
		}
		return CarrierMeasurement{}, ctx.Err()
	}
	if r.err != nil {
		return CarrierMeasurement{}, r.err
	}
	c, err := calib.FindCarrier(r.cap.Samples(), r.cap.Rate(), calib.DefaultSpanHz)
	if err != nil {
		return CarrierMeasurement{SNRDB: c.SNRDB}, err
	}
	return CarrierMeasurement{MeasuredHz: float64(nearHz) + c.OffsetHz, SNRDB: c.SNRDB}, nil
}

// startCalibration takes a pending request of this device (feeding goroutine).
func (s *blockSink) startCalibration() {
	if s.cal != nil || s.e.cal.pending.Load() == 0 {
		return
	}
	req := s.e.cal.take(s.f.ID)
	if req == nil {
		return
	}
	off := float64(req.nearHz - s.center)
	if math.Abs(off)+calib.DefaultSpanHz > float64(s.rate)/2*0.9 {
		req.reply <- calReply{err: ErrNotTuned}
		return
	}
	c, err := calib.NewCapture(float64(s.rate), off)
	if err != nil {
		req.reply <- calReply{err: err}
		return
	}
	s.cal = &calRun{req: req, cap: c}
	s.calibrating.Store(true)
}

func (s *blockSink) feedCalibration(x []complex64) {
	if s.cal.cap.Push(x) {
		s.cal.req.reply <- calReply{cap: s.cal.cap}
		s.cal = nil
		s.calibrating.Store(false)
	}
}

func (s *blockSink) endCalibration(err error) {
	if s.cal != nil {
		s.cal.req.reply <- calReply{err: err}
		s.cal = nil
		s.calibrating.Store(false)
	}
}
