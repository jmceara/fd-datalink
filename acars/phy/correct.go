package phy

import "sort"

// maxCand bounds the bit positions tried by the soft correction.
const maxCand = 20

// gateRatio: only tones whose confidence is below this share of the block's
// median confidence may be declared wrong.
const gateRatio = 0.7

// corrector flips the least reliable bits of a block until its BCS closes
// and every parity is right. The CRC is linear (initial value 0), so the
// effect of flipping one bit on the final register is a constant, the
// syndrome of that bit; a set of flips closes the block when the XOR of
// their syndromes equals the register of the received block.
type corrector struct {
	buf    []byte // bytes covered by the CRC, BCS included
	nPar   int    // bytes 0..nPar-1 carry an odd parity requirement
	r0     uint16 // register of the received block
	cand   [maxCand]int
	syn    [maxCand]uint16
	nc     int
	need   [MaxBlockChars + 4]uint8 // 1 = the byte has bad parity (needs an odd number of flips)
	flipP  [MaxBlockChars + 4]uint8
	mism   int
	trials int
	budget int
	// search state
	maxW    int
	found   int
	sol     [8]int // candidate indices of the first solution found at this weight
	pickIdx [8]int
	zero    [MaxBlockChars + 4]byte
}

// run searches for the cheapest unique correction. It returns the positions
// (byte*8+bit) of the bits to flip, or ok=false when no unique solution
// exists; an intact block returns 0, true. conf holds one confidence per bit
// of buf (higher = more reliable).
func (c *corrector) run(buf []byte, nPar int, conf []float32, maxFlips, budget int, out []int) (n int, ok bool) {
	c.buf, c.nPar, c.budget, c.trials = buf, nPar, budget, 0
	c.r0 = CRC16(0, buf)
	c.mism = 0
	for i := range c.need[:len(buf)] {
		c.need[i], c.flipP[i] = 0, 0
		if i < nPar && !parityOK(buf[i]) {
			c.need[i] = 1
			c.mism++
		}
	}
	if c.r0 == 0 && c.mism == 0 {
		return 0, true
	}
	if maxFlips <= 0 {
		return 0, false
	}
	var sorted [8 * (MaxBlockChars + 4)]float32
	copy(sorted[:], conf)
	sort.Slice(sorted[:len(conf)], func(a, b int) bool { return sorted[a] < sorted[b] })
	c.pickCandidates(conf, gateRatio*sorted[len(conf)/2])
	if c.nc == 0 {
		return 0, false
	}
	for w := 1; w <= maxFlips && w <= len(c.sol) && w <= c.nc; w++ {
		c.maxW, c.found = w, 0
		c.search(0, 0, c.r0)
		if c.trials > c.budget {
			return 0, false // incomplete weight: uniqueness cannot be shown
		}
		switch c.found {
		case 0:
			continue
		case 1:
			for i := 0; i < w; i++ {
				out[i] = c.cand[c.sol[i]]
			}
			return w, true
		default:
			return 0, false // ambiguous
		}
	}
	return 0, false
}

// pickCandidates fills cand with the bits of the characters whose parity is
// wrong (the four least reliable of each) and the least reliable bits
// elsewhere, ordered by confidence.
func (c *corrector) pickCandidates(conf []float32, gate float32) {
	type pc struct {
		pos int
		cf  float32
	}
	var all [8 * (MaxBlockChars + 4)]pc
	m := 0
	for i := range c.buf {
		for b := 0; b < 8; b++ {
			if cf := conf[i*8+b]; cf <= gate {
				all[m] = pc{i*8 + b, cf}
				m++
			}
		}
	}
	list := all[:m]
	sort.Slice(list, func(a, b int) bool { return list[a].cf < list[b].cf })
	c.nc = 0
	var perByte [MaxBlockChars + 4]uint8
	add := func(pos int) {
		for i := 0; i < c.nc; i++ {
			if c.cand[i] == pos {
				return
			}
		}
		c.cand[c.nc] = pos
		c.nc++
	}
	// Bad-parity characters first: the four least reliable bits of each.
	for _, p := range list {
		by := p.pos / 8
		if by < c.nPar && c.need[by] == 1 && perByte[by] < 4 && c.nc < maxCand {
			perByte[by]++
			add(p.pos)
		}
	}
	// Then the least reliable positions overall, up to 12 more.
	extra := 0
	for _, p := range list {
		if c.nc >= maxCand || extra >= 12 {
			break
		}
		before := c.nc
		add(p.pos)
		if c.nc > before {
			extra++
		}
	}
	// order by confidence so the cheapest sets come first
	sort.Slice(c.cand[:c.nc], func(a, b int) bool { return conf[c.cand[a]] < conf[c.cand[b]] })
	for i := 0; i < c.nc; i++ {
		c.syn[i] = c.syndrome(c.cand[i])
	}
}

// syndrome is the CRC register left by a single one bit at pos in an
// otherwise zero buffer of the same length.
func (c *corrector) syndrome(pos int) uint16 {
	z := c.zero[:len(c.buf)]
	for i := range z {
		z[i] = 0
	}
	z[pos/8] = 1 << uint(pos%8)
	return CRC16(0, z)
}

// search enumerates the sets of exactly maxW candidates in index order.
func (c *corrector) search(start, depth int, reg uint16) {
	if c.trials > c.budget {
		return
	}
	if depth == c.maxW {
		c.trials++
		if reg == 0 && c.mism == 0 {
			if c.found == 0 {
				copy(c.sol[:c.maxW], c.pickIdx[:c.maxW])
			}
			c.found++
		}
		return
	}
	for i := start; i < c.nc; i++ {
		by := c.cand[i] / 8
		c.pickIdx[depth] = i
		c.toggle(by)
		c.search(i+1, depth+1, reg^c.syn[i])
		c.toggle(by)
		if c.found > 1 || c.trials > c.budget {
			return
		}
	}
}

// toggle flips the parity bookkeeping of byte by.
func (c *corrector) toggle(by int) {
	if by >= c.nPar {
		return
	}
	c.flipP[by] ^= 1
	if c.flipP[by] == c.need[by] {
		c.mism--
	} else {
		c.mism++
	}
}
