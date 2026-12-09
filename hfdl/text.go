package hfdl

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/jmceara/fd-datalink/hfdl/frame"
	"github.com/jmceara/fd-datalink/hfdl/hfnpdu"
	"github.com/jmceara/fd-datalink/hfdl/lpdu"
	"github.com/jmceara/fd-datalink/hfdl/spdu"
	"github.com/jmceara/fd-datalink/hfdl/systable"
)

// Summary is a short name of what the segment carried: "Squitter", "Uplink: Logon confirm", "Downlink:
// Unnumbered data / Performance data", "MPDU check failed" and so on.
func (dd *Decoded) Summary() string {
	switch {
	case dd.SPDU != nil && dd.Err == nil:
		return "Squitter"
	case dd.SPDU != nil:
		return "Squitter (check failed)"
	case dd.MPDU == nil:
		return "Unreadable"
	}
	dir := "Downlink"
	if dd.MPDU.Uplink {
		dir = "Uplink"
	}
	var parts []string
	for _, u := range dd.Units {
		parts = append(parts, u.Summary())
	}
	return dir + ": " + strings.Join(parts, ", ")
}

// Summary names a unit: its LPDU type, then its network unit.
func (u *Unit) Summary() string {
	switch {
	case !u.OK:
		return "check failed"
	case u.LPDU == nil:
		return "unreadable"
	}
	s := lpdu.Name(u.LPDU.Type)
	if u.HFNPDU != nil {
		s += " / " + HFNPDUName(u.HFNPDU)
	}
	return s
}

// HFNPDUName names a network unit.
func HFNPDUName(h *hfnpdu.HFNPDU) string {
	if h.ISO8208 {
		return "ISO 8208"
	}
	switch h.Type {
	case hfnpdu.SystemTable:
		return "System table"
	case hfnpdu.PerformanceData:
		return "Performance data"
	case hfnpdu.SystemTableRequest:
		return "System table request"
	case hfnpdu.FrequencyData:
		return "Frequency data"
	case hfnpdu.DelayedEcho:
		return "Delayed echo"
	case hfnpdu.EnvelopedData:
		return "Enveloped data"
	}
	return fmt.Sprintf("Unknown (%02X)", h.Type)
}

// StationName is the name of station id in t, or "GS <id>" when t does not name it.
func StationName(t *systable.Table, id uint8) string {
	if n := t.Name(id); n != "" {
		return n
	}
	return "GS " + strconv.Itoa(int(id))
}

// freqName is frequency index i of station gs in kHz, or "#i" without a table entry.
func freqName(t *systable.Table, gs uint8, i int) string {
	if f, ok := t.FreqKHz(gs, i); ok {
		return strconv.FormatFloat(f, 'f', 1, 64)
	}
	return "#" + strconv.Itoa(i)
}

func freqList(t *systable.Table, gs uint8, mask uint32) string {
	var s []string
	for _, i := range spdu.BitIndexes(mask, 20) {
		s = append(s, freqName(t, gs, i))
	}
	if len(s) == 0 {
		return "none"
	}
	return strings.Join(s, ", ")
}

func clock(secs int) string {
	return fmt.Sprintf("%02d:%02d:%02d", secs/3600%24, secs/60%60, secs%60)
}

// Text describes the segment and everything it carried, one item per line, the way an operator reads it.
func (dd *Decoded) Text() string {
	var b strings.Builder
	t := dd.Table
	switch {
	case dd.SPDU != nil:
		writeSPDU(&b, t, dd.SPDU)
		if dd.Err != nil {
			b.WriteString("Check sequence failed\n")
		}
	case dd.MPDU != nil:
		m := dd.MPDU
		if m.Uplink {
			fmt.Fprintf(&b, "Uplink MPDU from %s", StationName(t, m.GS))
			for _, d := range m.Destinations {
				fmt.Fprintf(&b, "; to AC %d: %d LPDU, %d bit/s", d.Aircraft, d.LPDUs, frame.Rate(d.DDR))
			}
			b.WriteString("\n")
		} else {
			fmt.Fprintf(&b, "Downlink MPDU from AC %d to %s, uplink %d bit/s\n", m.Aircraft, StationName(t, m.GS), frame.Rate(m.UDR))
		}
		for i := range dd.Units {
			dd.Units[i].write(&b, t, dd.MPDU.Uplink)
		}
	default:
		fmt.Fprintf(&b, "Unreadable: %v\n", dd.Err)
	}
	return strings.TrimRight(b.String(), "\n")
}

func writeSPDU(b *strings.Builder, t *systable.Table, s *spdu.SPDU) {
	fmt.Fprintf(b, "Squitter from %s: version %d, RLS %v, ISO 8208 %v, change note: %s\n", StationName(t, s.GS), s.Version,
		s.RLS, s.ISO8208, spdu.ChangeNoteName(s.ChangeNote))
	fmt.Fprintf(b, " TDMA frame %d, slot offset %d, minimum priority %d, system table version %d\n", s.FrameIndex,
		s.FrameOffset, s.MinPriority, s.SystableVersion)
	for _, st := range s.Stations {
		if st.GS == 0 {
			continue
		}
		fmt.Fprintf(b, " %s: UTC sync %v, on the air: %s\n", StationName(t, st.GS), st.UTCSync, freqList(t, st.GS, st.Freqs))
	}
}

func (u *Unit) write(b *strings.Builder, t *systable.Table, uplink bool) {
	who := "AC " + strconv.Itoa(int(u.Aircraft))
	if u.HasICAO {
		who += " (" + icaoText(u.ICAO) + ")"
	}
	if !u.OK {
		fmt.Fprintf(b, "LPDU %s: check failed\n", who)
		return
	}
	l := u.LPDU
	if l == nil {
		fmt.Fprintf(b, "LPDU %s: %v\n", who, u.Err)
		return
	}
	fmt.Fprintf(b, "LPDU %s: %s\n", who, lpdu.Name(l.Type))
	switch {
	case l.Numbered:
		fmt.Fprintf(b, " RN %d, sequence %d, %d octets\n", l.RN, l.Seq, len(l.Payload))
	case l.Type == lpdu.LogonConfirm || l.Type == lpdu.LogonResumeConfirm:
		fmt.Fprintf(b, " ICAO %s, assigned AC %d\n", icaoText(l.ICAO), l.AssignedID)
	case l.Type == lpdu.LogonDenied || l.Type == lpdu.LogoffRequest:
		fmt.Fprintf(b, " ICAO %s, reason %d (%s)\n", icaoText(l.ICAO), l.Reason, lpdu.ReasonName(l.Type, l.Reason))
	case l.HasICAO:
		fmt.Fprintf(b, " ICAO %s\n", icaoText(l.ICAO))
	}
	if u.Err != nil {
		fmt.Fprintf(b, " %v\n", u.Err)
	}
	h := u.HFNPDU
	if h == nil {
		return
	}
	switch {
	case u.ACARS != nil:
		m := u.ACARS
		fmt.Fprintf(b, " ACARS: Reg %s", m.Registration)
		if m.Flight != "" {
			fmt.Fprintf(b, " Flight %s", m.Flight)
		}
		fmt.Fprintf(b, " Mode %c Label %s Block %c", nz(m.ModeChar), m.Label, nz(m.BlockID))
		if m.MsgNo != "" {
			fmt.Fprintf(b, " Msg %s", m.MsgNo)
		}
		if m.MoreToCome {
			b.WriteString(" More")
		}
		b.WriteString("\n")
		if m.Text != "" {
			b.WriteString(m.Text)
			b.WriteString("\n")
		}
	case h.Performance != nil:
		q := h.Performance
		fmt.Fprintf(b, " Performance data v%d: flight %s at %.5f, %.5f, %s, leg %d, %s frequency %s\n", q.Version, q.FlightID,
			q.Lat, q.Lon, clock(q.Seconds), q.FlightLeg, StationName(t, q.GS), freqName(t, q.GS, int(q.FreqID)))
		fmt.Fprintf(b, "  frequency searches %d (previous leg %d), HF data disabled %d s (previous leg %d s)\n",
			q.SearchCur, q.SearchPrev, q.DisabledCur, q.DisabledPrev)
		for _, row := range []struct {
			name string
			v    [4]uint8
		}{{"received", q.RxOK}, {"received with errors", q.RxErr}, {"transmitted", q.Tx}, {"delivered", q.Delivered}} {
			fmt.Fprintf(b, "  MPDUs %s: 300 %d, 600 %d, 1200 %d, 1800 %d\n", row.name, row.v[0], row.v[1], row.v[2], row.v[3])
		}
		fmt.Fprintf(b, "  squitters received %d, missed %d; last frequency change: %d (%s)\n", q.SPDUOK, q.SPDUMissed,
			q.ChangeCode, hfnpdu.ChangeCodeName(q.ChangeCode))
	case h.Frequency != nil:
		f := h.Frequency
		fmt.Fprintf(b, " Frequency data: flight %s at %.5f, %.5f, %s\n", f.FlightID, f.Lat, f.Lon, clock(f.Seconds))
		for _, s := range f.Stations {
			fmt.Fprintf(b, "  %s: listening on %s; heard on %s\n", StationName(t, s.GS), freqList(t, s.GS, s.Tuned),
				freqList(t, s.GS, s.Heard))
		}
	case h.Systable != nil:
		fmt.Fprintf(b, " System table version %d, part %d of %d\n", h.Systable.Version, h.Systable.Seq+1, h.Systable.Total)
		if u.Systable != nil {
			fmt.Fprintf(b, "  complete: %d stations\n", len(u.Systable.Stations))
			for _, s := range u.Systable.Stations {
				var fs []string
				for _, f := range s.FreqsKHz {
					fs = append(fs, strconv.FormatFloat(f, 'f', 1, 64))
				}
				fmt.Fprintf(b, "  %s at %.4f, %.4f: %s\n", StationName(u.Systable, s.ID), s.Lat, s.Lon, strings.Join(fs, ", "))
			}
		}
	case h.Request != nil:
		fmt.Fprintf(b, " System table request: parts %v\n", plusOne(spdu.BitIndexes(uint32(h.Request.Mask), 16)))
	case h.Type == hfnpdu.DelayedEcho && !h.ISO8208:
		fmt.Fprintf(b, " Delayed echo: %d octets\n", len(h.Data))
	case h.ISO8208:
		fmt.Fprintf(b, " ISO 8208 unit: %d octets\n", len(h.Data))
	}
}

func plusOne(v []int) []int {
	for i := range v {
		v[i]++
	}
	return v
}

func nz(c byte) byte {
	if c == 0 {
		return ' '
	}
	return c
}
