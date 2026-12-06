// Package apps is the application layer of the datalink stack: it turns the
// text of a message into data. It is shared by every mode (ACARS, VDL2, HFDL,
// satellite) and holds the label table with its categories, the country of a
// registration, position reports, weather found in messages, ARINC 622
// (CPDLC and ADS-C) and MIAM.
//
// Everything here is written from public specifications (ARINC 618, 620, 622,
// 745, ICAO Annex 7 and Annex 10, DO-258A, WMO-No. 306); no code of any other
// decoder was read or ported. Every input is hostile: no function panics on
// any input and sizes are bounded.
package apps
