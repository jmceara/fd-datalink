package frame

// Modulation of a packet channel.
type Modulation string

// Modulations used by the packet channels.
const (
	BPSK  Modulation = "bpsk"
	OQPSK Modulation = "oqpsk"
)

// Rate describes one channel bit rate: how its frames are laid out.
type Rate struct {
	BitRate    int        // bit/s
	Mod        Modulation // modulation
	Cols       int        // interleaver columns (rows are fec.Rows); 0 when not supported here
	InfoBits   int        // information bits per frame
	HeaderBits int        // header bits before the information (16 = format and frame counters)
	UWBits     int        // unique word bits closing a frame (32 or 64)
	Supported  bool       // true when this package can cut the frame
}

// Rates lists the channel rates. Only the rates whose layout is fully described
// (600, 1200 and 10500 bit/s) are marked Supported; the others are named so a
// channel assignment can be reported but are not decoded.
var Rates = []Rate{
	{600, BPSK, 6, 1152, 16, 32, true},
	{1200, BPSK, 9, 1152, 16, 32, true},
	{2400, BPSK, 0, 0, 0, 0, false},
	{4800, BPSK, 0, 0, 0, 0, false},
	{6000, OQPSK, 0, 0, 0, 0, false},
	{5250, OQPSK, 0, 0, 0, 0, false},
	{10500, OQPSK, 78, 4992, 16 + 178, 64, true},
	{8400, OQPSK, 4, 4096, 0, 0, false}, // punctured code: not implemented
	{21000, OQPSK, 0, 0, 0, 0, false},
}

// RateFor returns the entry for a bit rate.
func RateFor(bitRate int) (Rate, bool) {
	for _, r := range Rates {
		if r.BitRate == bitRate {
			return r, true
		}
	}
	return Rate{}, false
}

// rateCodes maps the 4-bit rate code of a channel control unit to a bit rate.
var rateCodes = map[byte]int{0: 600, 1: 1200, 2: 2400, 3: 4800, 4: 6000, 5: 5250, 6: 10500, 7: 8400, 9: 21000}

// FrameHeader is the 16-bit header that opens a continuous-mode frame.
type FrameHeader struct {
	FormatID     int
	SuperFrame   int
	Counter      int
	CounterCheck int // second copy of the frame counter; must equal Counter
}

// ParseHeader reads the 16 header bits, first bit most significant.
func ParseHeader(bits []byte) (FrameHeader, bool) {
	if len(bits) < 16 {
		return FrameHeader{}, false
	}
	var v uint16
	for _, b := range bits[:16] {
		v = v<<1 | uint16(b&1)
	}
	h := FrameHeader{FormatID: int(v>>12) & 15, SuperFrame: int(v>>8) & 15, Counter: int(v>>4) & 15, CounterCheck: int(v) & 15}
	return h, h.Counter == h.CounterCheck
}

// BuildHeader makes the 16 header bits.
func BuildHeader(h FrameHeader) []byte {
	v := uint16(h.FormatID&15)<<12 | uint16(h.SuperFrame&15)<<8 | uint16(h.Counter&15)<<4 | uint16(h.CounterCheck&15)
	b := make([]byte, 16)
	for i := range b {
		b[i] = byte(v>>uint(15-i)) & 1
	}
	return b
}
