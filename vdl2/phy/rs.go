package phy

// Reed-Solomon (255,249) over GF(256), p(x) = x^8+x^7+x^2+x+1, generator roots
// alpha^120 .. alpha^125 (Annex 10 Vol III 6.4.3.1.2.1). Errors-and-erasures
// decoding by Berlekamp-Massey, Chien search and Forney's formula.

const (
	rsRoots = 6
	rsFirst = 120
)

var gfExp [510]byte
var gfLog [256]int

func init() {
	x := 1
	for i := 0; i < 255; i++ {
		gfExp[i], gfExp[i+255] = byte(x), byte(x)
		gfLog[x] = i
		x <<= 1
		if x&0x100 != 0 {
			x ^= 0x187
		}
	}
}

func mul(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return gfExp[gfLog[a]+gfLog[b]]
}

func alpha(e int) byte { return gfExp[((e%255)+255)%255] }

// eval evaluates a polynomial given lowest degree first.
func eval(p []byte, x byte) (y byte) {
	for i := len(p) - 1; i >= 0; i-- {
		y = mul(y, x) ^ p[i]
	}
	return y
}

// syndromes of a codeword whose first octet is the highest degree.
func syndromes(cw *[255]byte) (s [rsRoots]byte, clean bool) {
	clean = true
	for j := range s {
		a := alpha(rsFirst + j)
		var y byte
		for _, c := range cw {
			y = mul(y, a) ^ c
		}
		s[j] = y
		clean = clean && y == 0
	}
	return s, clean
}

// rsDecode corrects cw in place; erased lists the positions that were not
// received. It returns the number of wrong octets fixed outside the erasures.
func rsDecode(cw *[255]byte, erased []int) (fixed int, ok bool) {
	s, clean := syndromes(cw)
	if clean {
		return 0, true
	}
	var lambda, prev [rsRoots + 1]byte
	lambda[0] = 1
	for _, pos := range erased {
		x := alpha(254 - pos)
		for i := rsRoots; i > 0; i-- {
			lambda[i] ^= mul(x, lambda[i-1])
		}
	}
	prev = lambda
	n := len(erased)
	degree := n
	for r := n + 1; r <= rsRoots; r++ {
		var d byte
		for i := 0; i < r; i++ {
			d ^= mul(lambda[i], s[r-1-i])
		}
		var shifted [rsRoots + 1]byte
		copy(shifted[1:], prev[:rsRoots])
		if d == 0 {
			prev = shifted
			continue
		}
		next := lambda
		for i := range next {
			next[i] ^= mul(d, shifted[i])
		}
		if 2*degree <= r+n-1 {
			inv := gfExp[255-gfLog[d]]
			for i := range prev {
				prev[i] = mul(lambda[i], inv)
			}
			degree = r + n - degree
		} else {
			prev = shifted
		}
		lambda = next
	}
	var omega [rsRoots]byte
	for i := range omega {
		for j := 0; j <= i; j++ {
			omega[i] ^= mul(s[j], lambda[i-j])
		}
	}
	var deriv [rsRoots]byte
	for i := 1; i <= rsRoots; i += 2 {
		deriv[i-1] = lambda[i]
	}
	found := 0
	for pos := 0; pos < 255; pos++ {
		deg := 254 - pos
		xi := alpha(-deg)
		if eval(lambda[:], xi) != 0 {
			continue
		}
		found++
		den := eval(deriv[:], xi)
		if den == 0 {
			return 0, false
		}
		num := mul(eval(omega[:], xi), alpha(deg*(1-rsFirst)))
		if num != 0 {
			cw[pos] ^= gfExp[gfLog[num]+255-gfLog[den]]
			if !contains(erased, pos) {
				fixed++
			}
		}
	}
	if found != degree {
		return 0, false
	}
	_, clean = syndromes(cw)
	return fixed, clean
}

func contains(l []int, v int) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}
