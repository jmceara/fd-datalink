// Package phy is the HFDL physical layer: it finds the bursts of one channel, synchronises on their preamble,
// equalises the HF channel and decodes the data segment down to the bits of the MPDU or SPDU.
//
// Sources (public): ICAO Annex 10, Volume III, Part I, Chapter 11 (1800 symbols/s, M-PSK carrier 1440 Hz above
// the SSB reference frequency, pulse with roll-off 0.31, 32 s TDMA frame of 13 slots) and its draft appendix
// published as AMCP/5-WP/72, Appendix C (prekey of 448 symbols, preamble of 531, data frames of 30 symbols and
// 15 probes, rate 1/2 code with generators 133 and 171, the 40-row block interleaver, the Gray maps and the
// 120-symbol scrambler). Facts that the text leaves open, or that the air says differently, were measured on
// recordings or on synthetic bursts given to a reference decoder, and are noted where they are used.
//
// New(out) demodulates one channel at InputRate (the channel centred on the PSK carrier); NewReceiver cuts a
// wideband stream into channels and runs one demodulator on each. Symbols builds the transmitted symbols of a
// burst, for tests and signal generators.
package phy
