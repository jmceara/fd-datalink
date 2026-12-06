// Package phy is the physical layer of VHF ACARS: it turns the complex
// baseband of one 25 kHz channel (or AM audio already demodulated elsewhere)
// into ACARS blocks whose block check sequence (BCS) is verified.
//
// Signal: amplitude modulation by an MSK audio signal at 2400 bit/s, tones of
// 1200 Hz and 2400 Hz (half and one cycle per bit, so the tones are not
// orthogonal over one bit period: a plain tone-energy detector cannot be
// used). The MSK is precoded: a bit equal to the previous one is sent as
// 2400 Hz, a change as 1200 Hz. A block is: carrier pre-key, bit sync "+*",
// SYN SYN, SOH, header, optional STX and text, ETX or ETB, BCS (CRC-16,
// low byte first) and DEL. Characters are 7 bits, least significant bit first,
// followed by an odd parity bit. Public description: ARINC Specification 618.
//
// Receiver structure:
//
//   - the envelope (dsp.Envelope) turns baseband into audio, and a gate on
//     the carrier keeps silent channels almost free;
//   - the audio is mixed to 1800 Hz, low-pass filtered and run through a
//     half-sine matched filter over two bit periods: coherent MSK detection.
//     The data bit is the sign of the rotated, matched output; a
//     decision-directed loop follows the carrier phase and an early/late
//     detector follows the transmitter's clock;
//   - one slicer per sample phase of the bit period reads the bits and runs
//     its own state machine (hunt the 32-bit sync word in either polarity,
//     then assemble the block). Slicers that agree on one transmission are
//     arbitrated, so no clock recovery is needed to acquire;
//   - a block is delivered only when its BCS closes and the parity of every
//     character is right. On a failure, the least confident bits (and the
//     bits of the characters with bad parity) are flipped, within a fixed
//     budget, and the result is accepted only if it is the single solution
//     of its weight.
//
// The audio sample rate must be a multiple of 2400 Hz with at least four
// samples per bit; 12 kHz (five per bit) is the default channel rate and
// 24 kHz gives finer timing. Nothing allocates per sample.
package phy
