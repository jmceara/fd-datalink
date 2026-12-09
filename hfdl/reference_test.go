package hfdl_test

import (
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/hfdl"
	"github.com/jmceara/fd-datalink/hfdl/spdu"
	"github.com/jmceara/fd-datalink/internal/hfdlref"
	"github.com/jmceara/fd-datalink/message"
)

// TestReferenceOutput runs every MPDU the reference decoder printed in FD_HFDL_REF (see internal/hfdlref) through
// our decoder, one decoder per recording in the reference's order, and compares each LPDU it printed: type,
// address, assigned identifier, reason, the network unit and its fields, the ACARS block, and the address the
// aircraft cache gives the other side.
func TestReferenceOutput(t *testing.T) {
	dir := os.Getenv("FD_HFDL_REF")
	if dir == "" {
		t.Skip("FD_HFDL_REF not set")
	}
	files, err := hfdlref.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	refFreqs = freqTable(files)
	counts := map[string]int{}
	for _, name := range names {
		es := files[name]
		d := hfdl.NewDecoder(nil, nil)
		for i := 0; i < len(es); i++ {
			e := es[i]
			if e.Kind() != "mpdu" || e.Bool("mpdu", "err") {
				continue
			}
			mt := message.Meta{Time: time.Unix(int64(e.Num("t", "sec")), 0).UTC(), FreqHz: e.Num("freq")}
			dd := d.Decode(e.Raw, mt)
			if dd.MPDU == nil {
				t.Errorf("%s #%d: %v", name, i, dd.Err)
				continue
			}
			for k := range dd.Units {
				if i+1+k >= len(es) || es[i+1+k].Kind() != "lpdu" {
					break
				}
				r := es[i+1+k]
				where := fmt.Sprintf("%s #%d", name, i+1+k)
				if r.Bool("lpdu", "err") {
					if dd.Units[k].OK {
						t.Errorf("%s: reference says corrupted", where)
					}
					continue
				}
				for _, kind := range compareUnit(t, where, &dd.Units[k], dd.MPDU.Uplink, r) {
					counts[kind]++
				}
			}
		}
	}
	t.Logf("compared: %v", counts)
	if len(counts) == 0 {
		t.Fatal("no LPDU in the reference output")
	}
}

func compareUnit(t *testing.T, where string, u *hfdl.Unit, uplink bool, r hfdlref.Entry) []string {
	t.Helper()
	want := func(what string, got, ref any) {
		if fmt.Sprint(got) != fmt.Sprint(ref) {
			t.Errorf("%s %s: got %v, reference %v", where, what, got, ref)
		}
	}
	near := func(what string, got, ref float64) {
		if math.Abs(got-ref) > 1e-5 {
			t.Errorf("%s %s: got %.7f, reference %.7f", where, what, got, ref)
		}
	}
	icao := func(a uint32) string { return fmt.Sprintf("%06X", a) }
	if u.LPDU == nil {
		t.Errorf("%s: not read: %v", where, u.Err)
		return nil
	}
	kinds := []string{"lpdu"}
	want("type", u.LPDU.Type, r.Num("lpdu", "type", "id"))
	if s := r.Str("lpdu", "ac_info", "icao"); s != "" {
		want("icao", icao(u.LPDU.ICAO), s)
	}
	if v := r.Get("lpdu", "assigned_ac_id"); v != nil {
		want("assigned id", u.LPDU.AssignedID, v)
	}
	if v := r.Get("lpdu", "reason", "code"); v != nil {
		want("reason", u.LPDU.Reason, v)
	}
	other := "src"
	if uplink {
		other = "dst"
	}
	if s := r.Str("lpdu", other, "ac_info", "icao"); s != "" {
		kinds = append(kinds, "cached address")
		want("cached icao", fmt.Sprint(u.HasICAO, " ", icao(u.ICAO)), "true "+s)
	}
	if r.Get("lpdu", "hfnpdu") == nil {
		return kinds
	}
	h := u.HFNPDU
	if h == nil {
		t.Errorf("%s: no HFNPDU: %v", where, u.Err)
		return kinds
	}
	want("hfnpdu type", h.Type, r.Num("lpdu", "hfnpdu", "type", "id"))
	hp := func(p ...string) []string { return append([]string{"lpdu", "hfnpdu"}, p...) }
	clock := func(p ...string) string {
		return fmt.Sprintf("%02.0f:%02.0f:%02.0f", r.Num(append(hp(p...), "hour")...), r.Num(append(hp(p...), "min")...),
			r.Num(append(hp(p...), "sec")...))
	}
	hms := func(s int) string { return fmt.Sprintf("%02d:%02d:%02d", s/3600, s/60%60, s%60) }
	ids := func(p ...string) []int {
		v, _ := r.Get(hp(p...)...).([]any)
		var out []int
		for i := range v {
			out = append(out, int(r.Num(append(hp(p...), strconv.Itoa(i), "id")...)))
		}
		return out
	}
	switch {
	case h.Performance != nil:
		kinds = append(kinds, "performance")
		q := h.Performance
		want("pd version", q.Version, r.Num(hp("version")...))
		want("flight", q.FlightID, strings.TrimSpace(r.Str(hp("flight_id")...)))
		near("lat", q.Lat, r.Num(hp("pos", "lat")...))
		near("lon", q.Lon, r.Num(hp("pos", "lon")...))
		want("time", hms(q.Seconds), clock("time"))
		want("leg", q.FlightLeg, r.Num(hp("flight_leg_num")...))
		want("gs", q.GS, r.Num(hp("gs", "id")...))
		// the reference prints the frequency the transmitted index names, but its "id" is not that index (it shows
		// 4 for an index of 2); compare the frequency, through the indexes its own squitters and frequency data use
		if f, ok := refFreqs[[2]int{int(q.GS), int(q.FreqID)}]; ok {
			want("frequency", f, r.Num(hp("frequency", "freq")...))
		} else {
			t.Logf("%s: frequency %d of station %d not named by the reference", where, q.FreqID, q.GS)
		}
		want("search", fmt.Sprint(q.SearchCur, q.SearchPrev), fmt.Sprint(r.Num(hp("freq_search_cnt", "cur_leg")...), r.Num(hp("freq_search_cnt", "prev_leg")...)))
		want("disabled", fmt.Sprint(q.DisabledCur, q.DisabledPrev), fmt.Sprint(r.Num(hp("hfdl_disabled_duration", "this_leg")...), r.Num(hp("hfdl_disabled_duration", "prev_leg")...)))
		for i, rate := range []string{"300bps", "600bps", "1200bps", "1800bps"} {
			st := func(n string) float64 { return r.Num(hp("pdu_stats", n, rate)...) }
			want("rx "+rate, q.RxOK[i], st("mpdus_rx_ok_cnt"))
			want("rx err "+rate, q.RxErr[i], st("mpdus_rx_err_cnt"))
			want("tx "+rate, q.Tx[i], st("mpdus_tx_cnt"))
			want("delivered "+rate, q.Delivered[i], st("mpdus_delivered_cnt"))
		}
		want("spdus", fmt.Sprint(q.SPDUOK, q.SPDUMissed), fmt.Sprint(r.Num(hp("pdu_stats", "spdus_rx_ok_cnt")...), r.Num(hp("pdu_stats", "spdus_missed_cnt")...)))
		want("change", q.ChangeCode, r.Num(hp("last_freq_change_cause", "code")...))
	case h.Frequency != nil:
		kinds = append(kinds, "frequency")
		f := h.Frequency
		want("flight", f.FlightID, strings.TrimSpace(r.Str(hp("flight_id")...)))
		near("lat", f.Lat, r.Num(hp("pos", "lat")...))
		near("lon", f.Lon, r.Num(hp("pos", "lon")...))
		want("time", hms(f.Seconds), clock("utc_time"))
		fd, _ := r.Get(hp("freq_data")...).([]any)
		want("stations", len(f.Stations), len(fd))
		for i := 0; i < len(f.Stations) && i < len(fd); i++ {
			k := strconv.Itoa(i)
			want("gs "+k, f.Stations[i].GS, r.Num(hp("freq_data", k, "gs", "id")...))
			want("listening "+k, spdu.BitIndexes(f.Stations[i].Tuned, 20), ids("freq_data", k, "listening_on_freqs"))
			want("heard "+k, spdu.BitIndexes(f.Stations[i].Heard, 20), ids("freq_data", k, "heard_on_freqs"))
		}
	case r.Get(hp("acars")...) != nil:
		kinds = append(kinds, "acars")
		m := u.ACARS
		if m == nil {
			t.Errorf("%s: no ACARS", where)
			break
		}
		a := func(n string) string { return r.Str(hp("acars", n)...) }
		want("reg", m.Registration, strings.TrimLeft(a("reg"), "."))
		want("label", m.Label, a("label"))
		want("block", string(m.BlockID), a("blk_id"))
		want("mode", string(m.ModeChar), a("mode"))
		want("flight", m.Flight, a("flight"))
		want("msgno", m.MsgNo, a("msg_num")+a("msg_num_seq"))
		want("text", m.Text, a("msg_text"))
		want("more", m.MoreToCome, r.Bool(hp("acars", "more")...))
		ack := string(m.Ack)
		if m.Ack == 0 {
			ack = "!"
		}
		want("ack", ack, a("ack"))
		want("direction", m.Direction == message.DirUplink, uplink)
	default:
		kinds = append(kinds, "other hfnpdu")
	}
	return kinds
}

// refFreqs maps (station, frequency index) to kHz as the reference's squitters and frequency data name them.
var refFreqs map[[2]int]float64

func freqTable(files map[string][]hfdlref.Entry) map[[2]int]float64 {
	out := map[[2]int]float64{}
	add := func(e hfdlref.Entry, gs float64, list ...string) {
		v, _ := e.Get(list...).([]any)
		for i := range v {
			p := append(append([]string(nil), list...), strconv.Itoa(i))
			out[[2]int{int(gs), int(e.Num(append(p, "id")...))}] = e.Num(append(p, "freq")...)
		}
	}
	for _, es := range files {
		for _, e := range es {
			st, _ := e.Get("spdu", "gs_status").([]any)
			for i := range st {
				k := strconv.Itoa(i)
				add(e, e.Num("spdu", "gs_status", k, "gs", "id"), "spdu", "gs_status", k, "freqs")
			}
			fd, _ := e.Get("lpdu", "hfnpdu", "freq_data").([]any)
			for i := range fd {
				k := strconv.Itoa(i)
				gs := e.Num("lpdu", "hfnpdu", "freq_data", k, "gs", "id")
				add(e, gs, "lpdu", "hfnpdu", "freq_data", k, "listening_on_freqs")
				add(e, gs, "lpdu", "hfnpdu", "freq_data", k, "heard_on_freqs")
			}
		}
	}
	return out
}
