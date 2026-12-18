package frame

import "fmt"

// Message is a decoded signalling unit.
type Message struct {
	Type    byte
	Name    string
	Control *ChannelControl // for the P/R and T channel control units
	Detail  string          // one-line description
}

// ChannelControl announces a channel: its frequency, bit rate and whether it is a spot beam.
type ChannelControl struct {
	Channel   int
	FreqMHz   float64
	BitRate   int // 0 when the code is unknown
	SpotBeam  bool
	RateKnown bool
}

// ChannelFreqMHz converts a 15-bit channel number to MHz (L band, 2.5 kHz raster).
func ChannelFreqMHz(ch int) float64 { return 1510 + float64(ch)*0.0025 }

// Decode turns a unit into a message. Units with a bad CRC are not decoded.
// The channel control layout is from a reading of an open-source decoder and has
// not been checked against a live signal.
func Decode(su SU) (Message, bool) {
	if !su.CRCOK {
		return Message{}, false
	}
	m := Message{Type: su.Type, Name: TypeName(su.Type)}
	if m.Name == "" {
		m.Name = fmt.Sprintf("type 0x%02X", su.Type)
	}
	switch su.Type {
	case 0x40, 0x41:
		p := su.Payload // p[i] is unit byte i+1
		cc := &ChannelControl{}
		code := p[6] >> 4
		cc.BitRate, cc.RateKnown = rateCodes[code]
		cc.SpotBeam = p[7]&0x80 != 0
		cc.Channel = int(p[7]&0x7F)<<8 | int(p[8])
		cc.FreqMHz = ChannelFreqMHz(cc.Channel)
		m.Control = cc
		if cc.RateKnown {
			m.Detail = fmt.Sprintf("%.4f MHz at %d bit/s", cc.FreqMHz, cc.BitRate)
		} else {
			m.Detail = fmt.Sprintf("%.4f MHz, unknown rate code %d", cc.FreqMHz, code)
		}
		if cc.SpotBeam {
			m.Detail += " (spot beam)"
		}
	}
	return m, true
}

// BuildChannelControl makes a channel control unit (type 0x40 or 0x41).
func BuildChannelControl(typ byte, bitRate, channel int, spot bool) []byte {
	var code byte
	for c, r := range rateCodes {
		if r == bitRate {
			code = c
		}
	}
	p := make([]byte, 9)
	p[6] = code << 4
	p[7] = byte(channel >> 8 & 0x7F)
	if spot {
		p[7] |= 0x80
	}
	p[8] = byte(channel)
	return BuildSU(typ, p)
}
