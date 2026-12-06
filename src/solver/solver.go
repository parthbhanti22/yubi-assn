// Package solver provides a bracketed, safeguarded Newton root finder.
package solver

import (
	"errors"
	"fmt"
	"math"
)

// Sentinel errors (use errors.Is).
var (
	ErrNoBracket     = errors.New("solver: root is not bracketed (target infeasible)")
	ErrNoConvergence = errors.New("solver: failed to converge")
)

// Options controls termination.
type Options struct {
	XTol    float64 // relative tolerance on x (default 1e-14)
	MaxIter int     // default 200
}

func (o Options) withDefaults() Options {
	if o.XTol <= 0 {
		o.XTol = 1e-14
	}
	if o.MaxIter <= 0 {
		o.MaxIter = 200
	}
	return o
}

// Func returns f(x) and f'(x).
type Func func(x float64) (fx, dfx float64)

// SafeNewton finds a root of f in [lo, hi]. The caller guarantees that f(lo)
// and f(hi) have opposite signs (use Bracket). Each iteration takes a Newton
// step; if the step leaves the current bracket, or the derivative is zero/NaN,
// it falls back to bisection. The bracket shrinks on every iteration, so the
// method converges whenever f is continuous.
func SafeNewton(f Func, lo, hi, x0 float64, opt Options) (root float64, iters int, err error) {
	opt = opt.withDefaults()
	flo, _ := f(lo)
	fhi, _ := f(hi)
	if math.IsNaN(flo) || math.IsNaN(fhi) || (flo > 0) == (fhi > 0) && flo != 0 && fhi != 0 {
		return 0, 0, ErrNoBracket
	}
	if flo == 0 {
		return lo, 0, nil
	}
	if fhi == 0 {
		return hi, 0, nil
	}
	loPositive := flo > 0
	x := x0
	if !(x > lo && x < hi) {
		x = 0.5 * (lo + hi)
	}
	for i := 1; i <= opt.MaxIter; i++ {
		fx, dfx := f(x)
		if math.IsNaN(fx) {
			return 0, i, fmt.Errorf("%w: NaN at x=%g", ErrNoConvergence, x)
		}
		if fx == 0 {
			return x, i, nil
		}
		if (fx > 0) == loPositive {
			lo = x
		} else {
			hi = x
		}
		xn := math.NaN()
		if dfx != 0 && !math.IsNaN(dfx) && !math.IsInf(dfx, 0) {
			xn = x - fx/dfx
		}
		if !(xn > lo && xn < hi) {
			xn = 0.5 * (lo + hi)
		}
		if math.Abs(xn-x) <= opt.XTol*(1+math.Abs(x)) || hi-lo <= opt.XTol*(1+math.Abs(x)) {
			return xn, i, nil
		}
		x = xn
	}
	return x, opt.MaxIter, ErrNoConvergence
}

// Bracket expands [lo, hi] upward from hi (doubling the span) until f changes
// sign, up to hiMax. f must be monotone for this to be meaningful.
func Bracket(f func(x float64) float64, lo, hi, hiMax float64) (float64, float64, error) {
	flo := f(lo)
	if math.IsNaN(flo) {
		return 0, 0, ErrNoBracket
	}
	for {
		fhi := f(hi)
		if math.IsNaN(fhi) {
			return 0, 0, ErrNoBracket
		}
		if (flo > 0) != (fhi > 0) || flo == 0 || fhi == 0 {
			return lo, hi, nil
		}
		if hi >= hiMax {
			return 0, 0, ErrNoBracket
		}
		hi = lo + 2*(hi-lo)
		if hi > hiMax {
			hi = hiMax
		}
	}
}
