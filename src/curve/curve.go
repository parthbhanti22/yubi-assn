// Package curve implements a zero-rate yield curve with linear and log-linear
// interpolation. Rates are continuously compounded, annualised, quoted against
// time in years (ACT/365F from the valuation date).
package curve

import (
	"fmt"
	"math"
	"sort"
)

// Interp selects the interpolation scheme.
type Interp string

const (
	Linear    Interp = "linear"    // linear in zero rate
	LogLinear Interp = "loglinear" // linear in ln(discount factor)
)

// Point is one curve node.
type Point struct {
	Tenor float64 `json:"tenor"` // years, > 0
	Rate  float64 `json:"rate"`  // continuously compounded zero rate
}

// Curve is immutable after construction and safe for concurrent use.
type Curve struct {
	t      []float64
	z      []float64
	lnDF   []float64
	interp Interp
}

// New validates and builds a curve. Points may be unsorted; duplicates and
// non-positive or non-finite values are rejected. Empty interp = linear.
func New(points []Point, interp Interp) (*Curve, error) {
	if interp == "" {
		interp = Linear
	}
	if interp != Linear && interp != LogLinear {
		return nil, fmt.Errorf("curve: unknown interpolation %q", interp)
	}
	if len(points) == 0 {
		return nil, fmt.Errorf("curve: no points")
	}
	pts := append([]Point(nil), points...)
	sort.Slice(pts, func(i, j int) bool { return pts[i].Tenor < pts[j].Tenor })
	c := &Curve{interp: interp}
	for i, p := range pts {
		if !(p.Tenor > 0) || math.IsInf(p.Tenor, 0) || math.IsNaN(p.Rate) || math.IsInf(p.Rate, 0) {
			return nil, fmt.Errorf("curve: invalid point %+v", p)
		}
		if i > 0 && p.Tenor == pts[i-1].Tenor {
			return nil, fmt.Errorf("curve: duplicate tenor %g", p.Tenor)
		}
		c.t = append(c.t, p.Tenor)
		c.z = append(c.z, p.Rate)
		c.lnDF = append(c.lnDF, -p.Rate*p.Tenor)
	}
	return c, nil
}

// Zero returns the zero rate at time t (years). Flat extrapolation outside the
// node range.
func (c *Curve) Zero(t float64) float64 {
	n := len(c.t)
	if t <= c.t[0] {
		return c.z[0]
	}
	if t >= c.t[n-1] {
		return c.z[n-1]
	}
	i := sort.SearchFloat64s(c.t, t) // c.t[i-1] < t <= c.t[i]
	t0, t1 := c.t[i-1], c.t[i]
	w := (t - t0) / (t1 - t0)
	switch c.interp {
	case LogLinear:
		l := c.lnDF[i-1] + w*(c.lnDF[i]-c.lnDF[i-1])
		return -l / t
	default:
		return c.z[i-1] + w*(c.z[i]-c.z[i-1])
	}
}

// DF returns the discount factor for time t (years). DF(t<=0) = 1.
func (c *Curve) DF(t float64) float64 {
	if t <= 0 {
		return 1
	}
	return math.Exp(-c.Zero(t) * t)
}
