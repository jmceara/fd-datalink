package phy

// rls is a decision feedback equaliser adapted by recursive least squares: its input vector holds the
// half-symbol-spaced samples around the symbol and the last decisions; its output estimates the symbol. RLS
// converges in a few times its length, which the 531 known symbols of the preamble leave plenty of room for, and
// tracks HF fading between the probes.
type rls struct {
	n      int
	lambda float64
	delta  float64
	w      []complex128 // taps; the output is w^H v
	p      []complex128 // inverse correlation matrix, n x n, row major
	pv     []complex128 // scratch: P v
	vp     []complex128 // scratch: v^H P
}

func newRLS(n int, lambda float64) *rls {
	return &rls{n: n, lambda: lambda, w: make([]complex128, n), p: make([]complex128, n*n),
		pv: make([]complex128, n), vp: make([]complex128, n)}
}

// reset clears the taps and sets P to I/delta.
func (r *rls) reset(delta float64) {
	clear(r.w)
	r.delta = delta
	r.resetP(delta)
}

func (r *rls) resetP(delta float64) {
	clear(r.p)
	for i := 0; i < r.n; i++ {
		r.p[i*r.n+i] = complex(1/delta, 0)
	}
}

// output is w^H v.
func (r *rls) output(v []complex128) complex128 {
	var y complex128
	for i, w := range r.w {
		y += complex(real(w), -imag(w)) * v[i]
	}
	return y
}

// update adapts the taps towards the wanted output d for the input v whose output was y.
func (r *rls) update(v []complex128, y, d complex128) {
	n := r.n
	// pv = P v, vp = v^H P (P is Hermitian, so vp is pv^H)
	var den float64
	for i := 0; i < n; i++ {
		var s complex128
		row := r.p[i*n : i*n+n]
		for j, x := range v {
			s += row[j] * x
		}
		r.pv[i] = s
		den += real(complex(real(v[i]), -imag(v[i])) * s)
	}
	den += r.lambda
	if den <= 0 {
		return
	}
	e := d - y
	inv := 1 / den
	for i := 0; i < n; i++ {
		k := r.pv[i] * complex(inv, 0)
		r.w[i] += k * complex(real(e), -imag(e))
		r.vp[i] = complex(real(r.pv[i]), -imag(r.pv[i]))
	}
	// P = (P - k v^H P) / lambda, computed on the upper triangle and mirrored: P stays exactly Hermitian, which keeps
	// RLS stable over the thousands of updates of a long burst
	il := complex(1/r.lambda, 0)
	for i := 0; i < n; i++ {
		k := r.pv[i] * complex(inv, 0)
		row := r.p[i*n : i*n+n]
		row[i] = complex(real(row[i]-k*r.vp[i])*real(il), 0)
		for j := i + 1; j < n; j++ {
			v := (row[j] - k*r.vp[j]) * il
			row[j] = v
			r.p[j*n+i] = complex(real(v), -imag(v))
		}
	}
	// a matrix that lost its scale starts again; the taps stay
	for i := 0; i < n; i++ {
		if d := real(r.p[i*n+i]); d > 1e6 || d <= 0 || d != d {
			r.resetP(r.delta)
			break
		}
	}
}
