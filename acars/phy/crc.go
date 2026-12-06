package phy

// CRC-16 of the ACARS block check sequence: polynomial x^16+x^12+x^5+1 (0x1021),
// processed least significant bit first (reflected constant 0x8408), initial
// value 0, no final inversion. The register is fed with every character after
// SOH up to and including ETX/ETB, then the two BCS bytes (low byte first)
// bring it to zero when the block is intact.
const crcPoly = 0x8408

var crcTable = func() (t [256]uint16) {
	for i := range t {
		c := uint16(i)
		for range 8 {
			if c&1 != 0 {
				c = c>>1 ^ crcPoly
			} else {
				c >>= 1
			}
		}
		t[i] = c
	}
	return
}()

// CRC16 returns the register after feeding data into crc (use 0 to start).
func CRC16(crc uint16, data []byte) uint16 {
	for _, b := range data {
		crc = crc>>8 ^ crcTable[byte(crc)^b]
	}
	return crc
}
