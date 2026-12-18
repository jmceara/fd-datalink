// Package fec holds the channel-coding blocks of the Aero satcom packet
// channels (IRIG/ARINC 741 style, as used by Inmarsat Aero): the 15-bit
// self-synchronous-free scrambler, the 64-row block interleaver, the
// constraint-length-7 rate-1/2 convolutional code with a soft-decision Viterbi
// decoder, and the CRC-16 that closes a signalling unit.
//
// The structure follows the public Inmarsat Aero system definition and the MIT
// licensed JAERO decoder, which was read as a reference of conventions. The
// conventions (polynomials, scrambler seed, row permutation) are covered by
// round-trip tests; they have not been checked against a live signal.
package fec
