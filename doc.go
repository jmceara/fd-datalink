// Package datalink is the root of FD Datalink: a native Go decoder of aeronautical datalink built on
// github.com/jmceara/fd-sdr, with a web interface. It runs on its own and can be embedded in a host
// application. CGO_ENABLED=0 always.
//
// The first target is VHF ACARS; see docs/en/building.md for building and testing.
package datalink
