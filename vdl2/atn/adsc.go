package atn

import "github.com/jmceara/fd-datalink/vdl2/atn/per"

// ADS-C over the ATN is version 2 of the application (ADS-C of ATN Baseline 2: extended projected profile, the
// contracts and their reports). Its ASN.1 module (ICAO Doc 9880 Part I, RTCA DO-350) is not published: no type
// description of it exists here, and none is derived from another decoder. A connection whose association request
// names the ADS application (qualifier 0) is recognised and its units are kept as octets, with this note.
const adscNotRead = "ADS-C version 2 unit kept as octets: the ASN.1 module of the application (ICAO Doc 9880, RTCA DO-350) is not public"

// adscReg holds the ADS-C descriptions; nil while there are none.
var adscReg *per.Registry

func adscRegistries() []*per.Registry { return nil }

func adscInner(*per.Value) (*per.Value, error) { return nil, nil }

func adscPosition(*APDU) *Position { return nil }
