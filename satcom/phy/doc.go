// Package phy demodulates the satcom packet channels: BPSK (600/1200 bit/s),
// offset QPSK (the 10.5 kbit/s class) and MSK, from complex baseband. Each
// demodulator tracks the carrier (Doppler of a geostationary link is small but
// the transponder and the SDR clock are not exact), recovers the symbol clock
// where the format needs it, and returns soft bits (0 sure zero, 255 sure one,
// 128 no information). The carrier loop leaves the usual 180 degree
// ambiguity; the caller resolves it with the unique word.
//
// Everything here is verified on synthetic signals (frequency offset, noise);
// no live signal has been decoded with it.
package phy
