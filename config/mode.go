package config

// Channel modes (Channel.Mode).
const (
	ModeACARS = "acars"
	ModeVDL2  = "vdl2"
	ModeHFDL  = "hfdl"
)

// vdl2Usual are the frequencies where VDL mode 2 is what is normally heard: the common signalling channel
// 136.975 MHz and the other odd 25 kHz channels of the 136.7-137 MHz band that Europe and South America assign to
// VDL mode 2. Other frequencies of that band carry ACARS in some regions and VDL mode 2 in others (136.700,
// 136.750, 136.800, 136.850, 136.900 MHz): they default to ACARS and a channel there says vdl2 explicitly.
var vdl2Usual = map[int64]bool{
	136_725_000: true, 136_775_000: true, 136_825_000: true,
	136_875_000: true, 136_925_000: true, 136_975_000: true,
}

// ChannelModeOf returns the mode a channel is received in: its Mode when set, else the usual one of its frequency.
func ChannelModeOf(ch Channel) string {
	if ch.Mode != "" {
		return ch.Mode
	}
	if IsHF(ch.FreqHz) {
		return ModeHFDL
	}
	if vdl2Usual[ch.FreqHz] {
		return ModeVDL2
	}
	return ModeACARS
}
