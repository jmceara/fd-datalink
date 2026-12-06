// Package arinc622 reads ARINC 622 messages: the envelope (ground address,
// message identifier, aircraft registration, hexadecimal payload and CRC), the
// FANS-1/A CPDLC messages and the ADS-C reports and contracts carried in it, and
// the text of the ATS facility notification (AFN) logon.
//
// CPDLC is ASN.1 in unaligned PER (RTCA DO-258A), read with the small bit
// reader in per.go, only with the constructs these messages use. ADS-C is a
// sequence of tagged groups of bit fields. The CRC of the envelope is checked
// and a message whose CRC fails is reported with CRCOK false, never silently
// accepted as good.
package arinc622
