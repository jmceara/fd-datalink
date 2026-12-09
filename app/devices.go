package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/engine"
	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-sdr/device"
	"github.com/jmceara/fd-sdr/driver"
	"github.com/jmceara/fd-sdr/driver/airspy"
	"github.com/jmceara/fd-sdr/driver/airspyhf"
	"github.com/jmceara/fd-sdr/driver/iqfile"
	"github.com/jmceara/fd-sdr/driver/rtlsdr"
	"github.com/jmceara/fd-sdr/driver/rtltcp"
	"github.com/jmceara/fd-sdr/driver/soapy"
	"github.com/jmceara/fd-sdr/driver/spyserver"
	"github.com/jmceara/fd-sdr/share"
)

// Opener opens the receiver a configured device names.
type Opener interface {
	Open(ctx context.Context, d config.Device) (driver.Device, error)
}

// OpenerFunc adapts a function to an Opener.
type OpenerFunc func(ctx context.Context, d config.Device) (driver.Device, error)

// Open calls f.
func (f OpenerFunc) Open(ctx context.Context, d config.Device) (driver.Device, error) {
	return f(ctx, d)
}

// owner is the name the device manager records for this application's claims.
const owner = "datalink"

// nativeSources are the dongle drivers the device manager discovers; each library is loaded on first use, and a
// missing one only makes that driver unavailable.
func nativeSources() []device.Source {
	return []device.Source{
		device.SourceFuncs{
			Name:   "rtlsdr",
			ListFn: func(context.Context) ([]driver.Info, error) { return rtlsdr.List("") },
			OpenFn: func(_ context.Context, t device.Target) (driver.Device, error) {
				o := rtlsdr.Options{Index: t.Index}
				if t.Info.Serial != "" && !t.Duplicate {
					o.Serial = t.Info.Serial
				}
				return rtlsdr.Open(o)
			},
		},
		device.SourceFuncs{
			Name:   "airspy",
			ListFn: func(context.Context) ([]driver.Info, error) { return airspy.List("") },
			OpenFn: func(_ context.Context, t device.Target) (driver.Device, error) {
				o := airspy.Options{Index: t.Index}
				if t.Info.Serial != "" && !t.Duplicate {
					o.Serial = t.Info.Serial
				}
				return airspy.Open(o)
			},
		},
		device.SourceFuncs{
			Name:   "airspyhf",
			ListFn: func(context.Context) ([]driver.Info, error) { return airspyhf.List("") },
			OpenFn: func(_ context.Context, t device.Target) (driver.Device, error) {
				o := airspyhf.Options{Index: t.Index}
				if t.Info.Serial != "" && !t.Duplicate {
					o.Serial = t.Info.Serial
				}
				return airspyhf.Open(o)
			},
		},
		device.SourceFuncs{
			Name: "soapy",
			ListFn: func(context.Context) ([]driver.Info, error) {
				infos, err := soapy.List("")
				if err != nil {
					return nil, err
				}
				return withoutNativeUnits(infos, map[string]bool{
					"rtlsdr": rtlsdr.Available(), "airspy": airspy.Available(), "airspyhf": airspyhf.Available()}), nil
			},
			OpenFn: func(_ context.Context, t device.Target) (driver.Device, error) {
				return soapy.Open(soapy.Options{Args: strings.TrimPrefix(t.Info.ID, "soapy:")})
			},
		},
	}
}

// withoutNativeUnits drops the SoapySDR entries of a hardware family whose native driver is loaded: the Soapy modules
// list the same units, which would show each dongle twice. Without the native library Soapy keeps listing them.
func withoutNativeUnits(infos []driver.Info, native map[string]bool) []driver.Info {
	out := infos[:0:0]
	for _, inf := range infos {
		drop := false
		for _, kv := range strings.Split(strings.TrimPrefix(inf.ID, "soapy:"), ",") {
			if v, ok := strings.CutPrefix(kv, "driver="); ok && native[v] {
				drop = true
			}
		}
		if !drop {
			out = append(out, inf)
		}
	}
	return out
}

// managerOpener opens dongles through the device manager (one owner, never a unit an external program holds),
// a remote rtl_tcp server and an IQ recording directly.
func managerOpener(m *device.Manager) Opener {
	return OpenerFunc(func(ctx context.Context, d config.Device) (driver.Device, error) {
		switch d.Driver {
		case "rtltcp":
			return rtltcp.Open(ctx, rtltcp.Options{Addr: d.URL, Rate: d.SampleRate})
		case "iqfile":
			return iqfile.Open(recordingOptions(d.URL))
		case "spyserver":
			// the server decimates: d.SampleRate asks for the lowest offered rate that holds the channels
			return spyserver.Open(ctx, spyserver.Options{Addr: d.URL, Rate: d.SampleRate, ClientName: owner})
		case "sdrpp":
			return nil, fmt.Errorf("%w: no driver for an SDR++ server", driver.ErrUnavailable)
		}
		for _, en := range m.Snapshot() {
			if d.Driver != "" && en.Info.Driver != "" && en.Info.Driver != d.Driver {
				continue
			}
			if (d.Serial != "" && en.Info.Serial == d.Serial) || en.Info.ID == d.ID || en.Key == d.ID || (d.URL != "" && en.Info.ID == d.URL) {
				if en.Duplicate {
					return nil, fmt.Errorf("several dongles report the serial %q: give each one its own", en.Info.Serial)
				}
				return m.Claim(ctx, en.Key, owner)
			}
		}
		return nil, fmt.Errorf("%w: %s", driver.ErrNotFound, d.ID)
	})
}

// Sample rates the planner may choose: multiples of 12 kHz that every supported tuner accepts.
var planRates = []int{240000, 1200000, 1920000, 2400000}

// guardHz is kept free at each edge of the band: the receiver's own filter rolls off there.
const guardHz = 10000

// Plan is what one device runs at and the channels it carries.
type Plan struct {
	Center   int64
	Rate     int
	Channels []engine.ChannelInfo
	// Turns are the centres of a device that takes turns (Channels then holds every channel); nil when it stays
	// on one window.
	Turns []int64
	// Skipped are the channels that do not fit in one sample rate, with the reason.
	Skipped []string
	// Hop says that Turns are the HF bands the HFDL band planner chooses from (one at a time, for minutes), not
	// windows taken in turn every few seconds.
	Hop bool
	// Half is how far from a window's centre a channel's signal may sit.
	Half int64
}

// ratesFor are the sample rates the planner chooses from, ascending: for a receiver that lists discrete rates only
// (Airspy, Airspy HF+) its own that hold a whole number of channel samples, else planRates.
func ratesFor(caps driver.Capabilities) []int {
	if caps.RateMin != 0 || caps.RateMax != 0 {
		return planRates
	}
	var out []int
	for _, r := range caps.SampleRates {
		if r > 0 && r%engine.ChannelRate == 0 {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		return planRates
	}
	slices.Sort(out)
	return out
}

// widestRate is the rate taken when the channels do not fit anyway: the largest up to maxPlanRate, which a small
// computer keeps up with, or the lowest offered.
func widestRate(rates []int) int {
	best := rates[0]
	for _, r := range rates {
		if r <= maxPlanRate {
			best = r
		}
	}
	return best
}

const maxPlanRate = 2400000

// PlanDevice chooses the center and the sample rate that cover every channel the device carries. A device
// with a fixed sample rate keeps it; channels outside that span are skipped, never silently moved.
//
// HFDL channels that do not fit in one window are split in bands that the HFDL band planner chooses between (Hop);
// PlanDevice plans so, planWith with hop false keeps the window with the most channels.
func PlanDevice(d config.Device, chans []config.Channel) (Plan, error) {
	return planWith(d, chans, planRates, true)
}

// tunedHz is where a channel's signal sits: an HFDL carrier is above the listed frequency.
func tunedHz(c config.Channel) int64 {
	if linkMode(c) == message.ModeHFDL {
		return c.FreqHz + engine.HFDLOffsetHz
	}
	return c.FreqHz
}

// planWith is PlanDevice with the rates the receiver offers; hop lets HFDL channels take bands in turn.
func planWith(d config.Device, chans []config.Channel, rates []int, hop bool) (Plan, error) {
	var p Plan
	if len(chans) == 0 {
		return p, errors.New("no channels")
	}
	lo, hi := tunedHz(chans[0]), tunedHz(chans[0])
	width := int64(0) // the widest channel's half width
	allHF := true
	for _, c := range chans {
		lo, hi = min(lo, tunedHz(c)), max(hi, tunedHz(c))
		width = max(width, engine.HalfWidthHz(linkMode(c)))
		allHF = allHF && linkMode(c) == message.ModeHFDL
	}
	need := int(hi-lo) + 2*guardHz + 4*int(width)
	rate := d.SampleRate
	if rate == 0 {
		for _, r := range rates {
			if r >= need {
				rate = r
				break
			}
		}
	}
	if rate == 0 {
		rate = widestRate(rates)
	}
	if rate%engine.ChannelRate != 0 {
		return p, fmt.Errorf("sample rate %d is not a multiple of %d", rate, engine.ChannelRate)
	}
	half := int64(rate/2) - guardHz - width
	if half <= 0 {
		return p, fmt.Errorf("sample rate %d is too low", rate)
	}
	freqs := make([]int64, len(chans))
	for i, c := range chans {
		freqs[i] = tunedHz(c)
	}
	// the channels may not all fit: either the receiver takes turns between the windows that hold them, or it
	// stays on the window with the most channels and what is left out is said
	groups := share.Group(freqs, half, keepOffHz)
	p.Hop = len(groups) > 1 && hop && allHF && canTakeTurns(d.Driver)
	turns := len(groups) > 1 && (d.AllowTimeShare || p.Hop) && canTakeTurns(d.Driver)
	if turns && d.SampleRate == 0 {
		rate = widestRate(rates)
		half = int64(rate/2) - guardHz - width
		groups = share.Group(freqs, half, keepOffHz)
	}
	p.Rate, p.Half = rate, half
	best := groups[0]
	if len(groups) > 1 && !turns {
		sort.Slice(freqs, func(i, j int) bool { return freqs[i] < freqs[j] })
		bi, bn := 0, 0
		for i := range freqs {
			n := 0
			for j := i; j < len(freqs) && freqs[j]-freqs[i] <= 2*half; j++ {
				n++
			}
			if n > bn {
				bi, bn = i, n
			}
		}
		best = share.Group(freqs[bi:bi+bn], half, keepOffHz)[0]
	}
	p.Center = best.Center
	if turns && len(groups) > 1 {
		for _, g := range groups {
			p.Turns = append(p.Turns, g.Center)
		}
	}
	for _, c := range chans {
		if p.Turns == nil && abs(tunedHz(c)-p.Center) > half {
			p.Skipped = append(p.Skipped, fmt.Sprintf("%s (%d Hz) does not fit at %d samples/s", c.ID, c.FreqHz, rate))
			continue
		}
		p.Channels = append(p.Channels, engine.ChannelInfo{ID: c.ID, FreqHz: c.FreqHz, Mode: linkMode(c)})
	}
	if len(p.Channels) == 0 {
		return p, errors.New("no channel fits")
	}
	return p, nil
}

// keepOffHz keeps a channel away from the receiver's own offset (DC) at the centre of its window, which the IQ
// correction removes together with whatever sits there.
const keepOffHz = 15000

// canTakeTurns says whether a driver can be retuned while it streams.
func canTakeTurns(driverName string) bool {
	switch driverName {
	case "", "rtlsdr", "airspy", "airspyhf", "soapy", "rtltcp":
		return true
	}
	return false
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// channelsFor returns the enabled channels a device carries: the ones pinned to it, and, when only one device
// is enabled, the ones pinned to none. HFDL channels pinned to none (and those of the system table, extra) go to
// every enabled receiver that takes HF and carries no VHF channel: the band planner gives each a different band.
func channelsFor(c *config.Config, d config.Device, extra []config.Channel) []config.Channel {
	enabledDevices := 0
	for _, x := range c.Devices {
		if x.Enabled {
			enabledDevices++
		}
	}
	var out []config.Channel
	vhf := false
	for _, ch := range c.Channels {
		if !ch.Enabled {
			continue
		}
		hf := config.ChannelModeOf(ch) == config.ModeHFDL
		if ch.Device == d.ID || (ch.Device == "" && enabledDevices == 1) || (ch.Device == "" && hf && config.HFCapable(d.Driver)) {
			out = append(out, ch)
			vhf = vhf || !hf
		}
	}
	if vhf || !config.HFCapable(d.Driver) {
		return dropUnpinnedHF(out, d.ID, enabledDevices)
	}
	for _, ch := range extra {
		if !slices.ContainsFunc(out, func(o config.Channel) bool { return o.FreqHz == ch.FreqHz && linkMode(o) == message.ModeHFDL }) {
			out = append(out, ch)
		}
	}
	return out
}

// dropUnpinnedHF takes away the HFDL channels a VHF receiver only got because they are pinned to no receiver, when
// there is more than one receiver: those belong to the HF receivers.
func dropUnpinnedHF(chans []config.Channel, id string, enabled int) []config.Channel {
	if enabled == 1 {
		return chans
	}
	return slices.DeleteFunc(chans, func(c config.Channel) bool {
		return c.Device != id && config.ChannelModeOf(c) == config.ModeHFDL
	})
}

// recordingOptions reads the address of a recording: the path, optionally followed by "?realtime" (pace the samples at
// the recorded rate, like a live receiver) and "&loop" (start again at the end), which is how a recording stands in
// for a dongle on a bench or in a demonstration.
func recordingOptions(addr string) iqfile.Options {
	o := iqfile.Options{Path: addr}
	if i := strings.LastIndex(addr, "?"); i >= 0 {
		flags := addr[i+1:]
		known := true
		for _, f := range strings.Split(flags, "&") {
			switch f {
			case "realtime":
				o.Realtime = true
			case "loop":
				o.Loop = true
			default:
				known = false
			}
		}
		if known {
			o.Path = addr[:i]
		} else {
			o.Realtime, o.Loop = false, false
		}
	}
	return o
}

// linkMode is the message mode of a configured channel.
func linkMode(c config.Channel) message.Mode {
	switch config.ChannelModeOf(c) {
	case config.ModeVDL2:
		return message.ModeVDL2
	case config.ModeHFDL:
		return message.ModeHFDL
	}
	return message.ModeACARS
}
