// Package siteaudio decodes (and, for tests, encodes) the audio an OpenWebRX site sends.
package siteaudio

import "encoding/binary"

// The audio of an OpenWebRX site arrives in binary WebSocket frames: one type byte, then 16-bit little-endian
// PCM, or IMA ADPCM when the site compresses. The compressed stream repeats a marker, "SYNC", followed by the
// decoder state (step index and predictor, 16-bit each) and a run of data bytes, so that a listener can join at
// any time. Each data byte holds two samples, the low nibble first. The ADPCM tables are those of the IMA
// Digital Audio recommendation.

// syncRun is how many data bytes follow a marker (a marker every 1009 bytes of the stream).
const syncRun = 1001

var imaIndex = [16]int{-1, -1, -1, -1, 2, 4, 6, 8, -1, -1, -1, -1, 2, 4, 6, 8}

var imaStep = [89]int{
	7, 8, 9, 10, 11, 12, 13, 14, 16, 17, 19, 21, 23, 25, 28, 31, 34, 37, 41, 45, 50, 55, 60, 66, 73, 80, 88, 97,
	107, 118, 130, 143, 157, 173, 190, 209, 230, 253, 279, 307, 337, 371, 408, 449, 494, 544, 598, 658, 724, 796,
	876, 963, 1060, 1166, 1282, 1411, 1552, 1707, 1878, 2066, 2272, 2499, 2749, 3024, 3327, 3660, 4026, 4428,
	4871, 5358, 5894, 6484, 7132, 7845, 8630, 9493, 10442, 11487, 12635, 13899, 15289, 16818, 18500, 20350,
	22385, 24623, 27086, 29794, 32767,
}

// ima is the state of one ADPCM stream.
type ima struct {
	index, predictor int
}

func (s *ima) sample(code byte) int {
	step := imaStep[s.index]
	diff := step >> 3
	if code&1 != 0 {
		diff += step >> 2
	}
	if code&2 != 0 {
		diff += step >> 1
	}
	if code&4 != 0 {
		diff += step
	}
	if code&8 != 0 {
		diff = -diff
	}
	s.predictor = min(max(s.predictor+diff, -32768), 32767)
	s.index = min(max(s.index+imaIndex[code&15], 0), len(imaStep)-1)
	return s.predictor
}

const (
	adpcmHunt = iota // looking for the marker
	adpcmState
	adpcmData
)

// Decoder decodes the marked ADPCM stream, whatever way it is cut into frames.
type Decoder struct {
	ima
	phase int
	match int // bytes of the marker seen
	head  [4]byte
	n     int // bytes of the state, or data bytes left
}

const marker = "SYNC"

// Decode appends the samples of p to out, scaled to -1…1.
func (d *Decoder) Decode(out []float32, p []byte) []float32 {
	for _, b := range p {
		switch d.phase {
		case adpcmHunt:
			if b == marker[d.match] {
				d.match++
				if d.match == len(marker) {
					d.phase, d.match, d.n = adpcmState, 0, 0
				}
			} else if d.match = 0; b == marker[0] {
				d.match = 1
			}
		case adpcmState:
			d.head[d.n] = b
			d.n++
			if d.n == len(d.head) {
				d.index = min(max(int(int16(binary.LittleEndian.Uint16(d.head[:]))), 0), len(imaStep)-1)
				d.predictor = int(int16(binary.LittleEndian.Uint16(d.head[2:])))
				d.phase, d.n = adpcmData, syncRun
			}
		case adpcmData:
			out = append(out, float32(d.sample(b&15))/32768, float32(d.sample(b>>4))/32768)
			if d.n--; d.n == 0 {
				d.phase = adpcmHunt
			}
		}
	}
	return out
}

// PCM appends 16-bit little-endian samples to out.
func PCM(out []float32, p []byte) []float32 {
	for i := 0; i+1 < len(p); i += 2 {
		out = append(out, float32(int16(binary.LittleEndian.Uint16(p[i:])))/32768)
	}
	return out
}

// Encoder makes the marked ADPCM stream, as a site does: it stands in for a site in tests and measurements.
type Encoder struct {
	ima
	left int // data bytes until the next marker
}

// code picks the nibble that moves the predictor closest to the sample and applies it.
func (e *Encoder) code(sample int) byte {
	step := imaStep[e.index]
	diff := sample - e.predictor
	var c byte
	if diff < 0 {
		c, diff = 8, -diff
	}
	for bit, s := byte(4), step; bit > 0; bit, s = bit>>1, s>>1 {
		if diff >= s {
			c |= bit
			diff -= s
		}
	}
	e.sample(c)
	return c
}

// Encode appends the stream of src (-1…1, an even number of samples) to out.
func (e *Encoder) Encode(out []byte, src []float32) []byte {
	q := func(v float32) int { return int(min(max(v*32767, -32768), 32767)) }
	for i := 0; i+1 < len(src); i += 2 {
		if e.left == 0 {
			out = append(out, marker...)
			out = binary.LittleEndian.AppendUint16(out, uint16(int16(e.index)))
			out = binary.LittleEndian.AppendUint16(out, uint16(int16(e.predictor)))
			e.left = syncRun
		}
		lo := e.code(q(src[i]))
		out = append(out, lo|e.code(q(src[i+1]))<<4)
		e.left--
	}
	return out
}
