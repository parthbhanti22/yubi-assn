// Package gen produces seeded, reproducible synthetic bond requests for
// benchmarks and property tests. It uses its own SplitMix64 generator so the
// stream is identical across Go versions and platforms.
package gen

import (
	"yubi-bond/src/bond"
	"yubi-bond/src/curve"
	"yubi-bond/src/date"
	"yubi-bond/src/engine"
)

// RNG is SplitMix64.
type RNG struct{ s uint64 }

func New(seed uint64) *RNG { return &RNG{s: seed} }

func (r *RNG) Uint64() uint64 {
	r.s += 0x9E3779B97F4A7C15
	z := r.s
	z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
	z = (z ^ (z >> 27)) * 0x94D049BB133111EB
	return z ^ (z >> 31)
}

// Float returns a uniform float64 in [0,1).
func (r *RNG) Float() float64 { return float64(r.Uint64()>>11) / float64(1<<53) }

// Intn returns a uniform int in [0,n).
func (r *RNG) Intn(n int) int { return int(r.Uint64() % uint64(n)) }

var dayCounts = []string{"30/360US", "30E/360", "ACT/360", "ACT/365F", "ACT/ACT-ISDA", "ACT/ACT-ICMA"}
var bdcs = []string{"following", "modified_following", "preceding", "none"}
var freqs = []int{0, 1, 2, 2, 2, 4, 12}

// Curve returns a plausible upward-sloping zero curve.
func Curve(r *RNG) *engine.CurveSpec {
	base := 0.02 + 0.03*r.Float()
	slope := 0.002 + 0.004*r.Float()
	tenors := []float64{0.25, 0.5, 1, 2, 3, 5, 7, 10, 20, 30}
	pts := make([]curve.Point, len(tenors))
	for i, t := range tenors {
		pts[i] = curve.Point{Tenor: t, Rate: base + slope*float64(i)}
	}
	interp := "linear"
	if r.Intn(2) == 0 {
		interp = "loglinear"
	}
	return &engine.CurveSpec{Interpolation: interp, Points: pts}
}

// TermSheet draws one random, valid term sheet.
func TermSheet(r *RNG, i int) bond.TermSheet {
	freq := freqs[r.Intn(len(freqs))]
	dc := dayCounts[r.Intn(len(dayCounts))]
	if freq == 0 && dc == "ACT/ACT-ICMA" {
		dc = "ACT/ACT-ISDA"
	}
	issue := date.MustNew(2005+r.Intn(25), 1+r.Intn(12), 1+r.Intn(28))
	if r.Intn(4) == 0 { // some month-end issues to exercise EOM logic
		y, m, _ := issue.YMD()
		issue = date.MustNew(y, m, date.DaysInMonth(y, m))
	}
	years := 1 + r.Intn(40)
	mat := issue.AddMonths(12*years+r.Intn(12), false)
	ts := bond.TermSheet{
		ID:            "GEN-" + itoa(i),
		Face:          100 * float64(1+r.Intn(1000)),
		Frequency:     freq,
		Issue:         issue,
		Maturity:      mat,
		DayCount:      dc,
		BusinessDay:   bdcs[r.Intn(len(bdcs))],
		EndOfMonth:    r.Intn(2) == 0,
		SettlementLag: r.Intn(4),
	}
	if freq > 0 {
		ts.CouponRate = float64(r.Intn(1300)) / 10000.0 // 0% .. 12.99%
	}
	// A handful of fixed holidays so the calendar path is exercised.
	for k := 0; k < r.Intn(6); k++ {
		ts.Holidays = append(ts.Holidays, date.MustNew(2005+r.Intn(70), 1+r.Intn(12), 1+r.Intn(28)))
	}
	return ts
}

// Requests draws n requests: ~70% yield->price, ~15% price->yield, ~15% curve.
// The generator never emits an invalid combination, so any error in a batch
// signals a real engine problem.
func Requests(n int, seed uint64) []engine.Request {
	r := New(seed)
	out := make([]engine.Request, 0, n)
	for i := 0; len(out) < n; i++ {
		ts := TermSheet(r, i)
		b, err := bond.Compile(ts)
		if err != nil {
			continue
		}
		span := int(ts.Maturity.Sub(ts.Issue)) - 20
		if span < 1 {
			continue
		}
		trade := ts.Issue.AddDays(r.Intn(span))
		settle := b.SettlementFromTrade(trade)
		if !settle.Before(ts.Maturity) {
			continue
		}
		req := engine.Request{Bond: ts, TradeDate: &trade}
		y := 0.005 + 0.12*r.Float()
		switch m := r.Intn(100); {
		case m < 70:
			req.Yield = &y
		case m < 85:
			v, err := b.FromYield(settle, y)
			if err != nil {
				continue
			}
			c := v.Clean
			req.CleanPrice = &c
		default:
			req.Curve = Curve(r)
			z := (r.Float() - 0.2) * 0.03
			req.ZSpread = &z
		}
		out = append(out, req)
	}
	return out
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [20]byte
	p := len(b)
	for i > 0 {
		p--
		b[p] = byte('0' + i%10)
		i /= 10
	}
	return string(b[p:])
}
