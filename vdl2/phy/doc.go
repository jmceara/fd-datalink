// Package phy is the VDL mode 2 physical layer receiver: D8PSK at 10500
// symbols per second, burst synchronisation on the unique word, the header
// block code, the bit scrambler, the octet interleaver and the Reed-Solomon
// (255,249) code.
//
// Everything follows ICAO Annex 10, Volume III, Part I, 6.4.2 and 6.4.3.
//
// A Demod reads one channel's complex baseband at Rate (channel filter and
// centring are the caller's job) and reports each burst whose header and
// Reed-Solomon blocks decode. It is not safe for concurrent use.
package phy
