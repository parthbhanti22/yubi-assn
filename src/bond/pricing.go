package bond

import (
	"fmt"
	"math"
	"sort"

	"yubi-bond/src/curve"
	"yubi-bond/src/date"
	"yubi-bond/src/daycount"
	"yubi-bond/src/solver"
)

// Valuation is the result of yield-based pricing. Monetary amounts are in the
// bond's currency on its face amount; CleanPer100 is per 100 of face.
type Valuation struct {
	Settlement  date.Date `json:"settlement"`
	Yield       float64   `json:"yield"`
	Clean       float64   `json:"clean_price"`
	Dirty       float64   `json:"dirty_price"`
	Accrued     float64   `json:"accrued_interest"`
	CleanPer100 float64   `json:"clean_price_per_100"`
	Macaulay    float64   `json:"macaulay_duration"`
	Modified    float64   `json:"modified_duration"`
	Convexity   float64   `json:"convexity"`
	DV01        float64   `json:"dv01"`       // price change for +1bp yield, in currency
	Elasticity  float64   `json:"elasticity"` // (dP/P)/(dy/y) = -ModDur * y
}

// position locates the settlement date inside the schedule.
type position struct {
	idx     int
	elapsed float64 // fraction of the current period already accrued, in [0,1]
	accYF   float64 // year fraction accrued so far in the current period
	accrued float64
}

func (b *Bond) locate(settle date.Date) (position, error) {
	if settle.Before(b.ts.Issue) {
		return position{}, fmt.Errorf("%w: settlement %s is before issue %s", ErrInvalidSettlement, settle, b.ts.Issue)
	}
	if !settle.Before(b.ts.Maturity) {
		return position{}, fmt.Errorf("%w: settlement %s is on or after maturity %s", ErrInvalidSettlement, settle, b.ts.Maturity)
	}
	// First period whose (unadjusted) end is strictly after settlement. A
	// settlement exactly on a coupon date therefore falls in the NEXT period,
	// so accrued interest is zero on coupon dates.
	i := sort.Search(len(b.periods), func(i int) bool { return b.periods[i].End.After(settle) })
	p := b.periods[i]
	denom := daycount.Days(b.conv, p.Start, p.End)
	if denom <= 0 {
		return position{}, invalidTS("period %s..%s has zero day-count length under %s", p.Start, p.End, b.conv)
	}
	e := float64(daycount.Days(b.conv, p.Start, settle)) / float64(denom)
	e = math.Min(1, math.Max(0, e))
	// Accrued interest = face x rate x yearFraction(period start, settlement). This is the
	// definition used by the conventions themselves; it is NOT a pro-rata share of the
	// coupon, which differs under ACT/ACT-ISDA when a period straddles a leap year.
	yf, err := daycount.YearFraction(b.conv, p.Start, settle, b.refFor(i))
	if err != nil {
		return position{}, invalidTS("%v", err)
	}
	return position{idx: i, elapsed: e, accYF: yf, accrued: b.ts.Face * b.ts.CouponRate * yf}, nil
}

// terms is the cash flows still to be received, with their discount exponents
// expressed in compounding periods from settlement.
type terms struct {
	amt    []float64
	n      []float64
	f      float64 // compounding periods per year
	simple bool    // final-coupon-period simple-interest discounting
}

func (b *Bond) buildTerms(settle date.Date, pos position) (terms, error) {
	if b.zero {
		yf, err := daycount.YearFraction(b.conv, settle, b.ts.Maturity, nil)
		if err != nil {
			return terms{}, err
		}
		f := float64(b.comp)
		return terms{amt: []float64{b.ts.Redemption}, n: []float64{f * yf}, f: f}, nil
	}
	last := len(b.periods) - 1
	cnt := last - pos.idx + 1
	t := terms{amt: make([]float64, cnt), n: make([]float64, cnt), f: float64(b.comp)}
	w := 1 - pos.elapsed
	for j := 0; j < cnt; j++ {
		t.amt[j] = b.coupons[pos.idx+j]
		t.n[j] = w + float64(j)
	}
	if b.ts.YieldTime == "year_fraction" {
		// n_0 = f * (YF(full current period) - YF(accrued part)): the remaining part of the
		// period measured as the complement of the accrued part, so that accrued + remaining
		// always equals one full period even where the day count is not additive (30/360 US
		// around the 31st). Later periods add f * YF(period) each.
		t.n[0] = t.f * (b.yfs[pos.idx] - pos.accYF)
		for j := 1; j < cnt; j++ {
			t.n[j] = t.n[j-1] + t.f*b.yfs[pos.idx+j]
		}
	}
	t.amt[cnt-1] += b.ts.Redemption
	// Money-market convention (default): with a single cash flow left, discount
	// with simple interest over the remaining fraction of the period, as in
	// Excel PRICE. final_period_yield="compound" switches this off.
	t.simple = cnt == 1 && b.ts.FinalPeriodYield != "compound"
	return t, nil
}

// eval returns price, dP/dy, d2P/dy2 and sum(t_j*PV_j) at yield y.
// Products are wrapped in float64() so the compiler cannot fuse multiply-add
// (FMA) on arm64/ppc64/s390x, keeping results bit-identical across platforms.
func (t terms) eval(y float64) (p, dp, d2p, macPV float64) {
	if t.simple {
		tau := t.n[0] / t.f // time to the single cash flow, in years
		den := 1 + float64(y*tau)
		if !(den > 0) {
			return math.NaN(), math.NaN(), math.NaN(), math.NaN()
		}
		a := t.amt[0]
		p = a / den
		dp = -float64(a*tau) / float64(den*den)
		d2p = 2 * float64(a*tau*tau) / float64(den*den*den)
		macPV = tau * p
		return
	}
	x := 1 + float64(y/t.f)
	if !(x > 0) {
		return math.NaN(), math.NaN(), math.NaN(), math.NaN()
	}
	f2 := float64(t.f * t.f)
	for j := range t.amt {
		n := t.n[j]
		pv := float64(t.amt[j] * math.Pow(x, -n))
		p += pv
		dp -= float64(n*pv) / float64(x*t.f)
		d2p += float64(float64(n*(n+1))*pv) / float64(float64(x*x)*f2)
		macPV += float64(n/t.f) * pv
	}
	return
}

func checkYield(y, f float64) error {
	if math.IsNaN(y) || math.IsInf(y, 0) {
		return fmt.Errorf("%w: yield must be finite", ErrInvalidInput)
	}
	if y <= -0.99 {
		return fmt.Errorf("%w: yield %g is at or below -99%%", ErrInvalidInput, y)
	}
	return nil
}

func (b *Bond) valuation(settle date.Date, pos position, t terms, y float64) (Valuation, error) {
	p, dp, d2p, macPV := t.eval(y)
	if math.IsNaN(p) || math.IsInf(p, 0) || p <= 0 {
		return Valuation{}, fmt.Errorf("%w: price is not finite/positive at yield %g", ErrInvalidInput, y)
	}
	mod := -dp / p
	return Valuation{
		Settlement:  settle,
		Yield:       y,
		Dirty:       p,
		Accrued:     pos.accrued,
		Clean:       p - pos.accrued,
		CleanPer100: (p - pos.accrued) / b.ts.Face * 100,
		Macaulay:    macPV / p,
		Modified:    mod,
		Convexity:   d2p / p,
		DV01:        -dp * 1e-4,
		Elasticity:  -mod * y,
	}, nil
}

// FromYield prices the bond at a given yield (periodic compounding at the
// coupon frequency, street convention) and computes risk analytics.
func (b *Bond) FromYield(settle date.Date, y float64) (Valuation, error) {
	if err := checkYield(y, float64(b.comp)); err != nil {
		return Valuation{}, err
	}
	pos, err := b.locate(settle)
	if err != nil {
		return Valuation{}, err
	}
	t, err := b.buildTerms(settle, pos)
	if err != nil {
		return Valuation{}, err
	}
	return b.valuation(settle, pos, t, y)
}

// FromDirty solves for the yield that reproduces a dirty price.
func (b *Bond) FromDirty(settle date.Date, dirty float64) (Valuation, error) {
	if !finitePos(dirty) {
		return Valuation{}, fmt.Errorf("%w: dirty price must be positive and finite, got %g", ErrInvalidInput, dirty)
	}
	pos, err := b.locate(settle)
	if err != nil {
		return Valuation{}, err
	}
	t, err := b.buildTerms(settle, pos)
	if err != nil {
		return Valuation{}, err
	}
	g := func(y float64) float64 { p, _, _, _ := t.eval(y); return p - dirty }
	lo, hi, err := solver.Bracket(g, -0.99, 1, 1000)
	if err != nil {
		return Valuation{}, fmt.Errorf("%w: dirty price %g is outside the attainable range for this bond", ErrInfeasible, dirty)
	}
	x0 := b.ts.CouponRate
	if x0 <= 0 {
		x0 = 0.05
	}
	fn := func(y float64) (float64, float64) { p, dp, _, _ := t.eval(y); return p - dirty, dp }
	y, _, err := solver.SafeNewton(fn, lo, hi, x0, solver.Options{})
	if err != nil {
		return Valuation{}, fmt.Errorf("%w: %v", ErrNoConvergence, err)
	}
	return b.valuation(settle, pos, t, y)
}

// FromClean solves for the yield that reproduces a clean price (currency on face).
func (b *Bond) FromClean(settle date.Date, clean float64) (Valuation, error) {
	if math.IsNaN(clean) || math.IsInf(clean, 0) {
		return Valuation{}, fmt.Errorf("%w: clean price must be finite", ErrInvalidInput)
	}
	pos, err := b.locate(settle)
	if err != nil {
		return Valuation{}, err
	}
	return b.FromDirty(settle, clean+pos.accrued)
}

// CurveValuation is the result of pricing off a zero curve plus a spread.
type CurveValuation struct {
	Settlement  date.Date `json:"settlement"`
	ZSpread     float64   `json:"z_spread"`
	Clean       float64   `json:"clean_price"`
	Dirty       float64   `json:"dirty_price"`
	Accrued     float64   `json:"accrued_interest"`
	CleanPer100 float64   `json:"clean_price_per_100"`
	SpreadDV01  float64   `json:"spread_dv01"` // price change for +1bp of z-spread
}

type curveFlows struct {
	t   []float64 // years from settlement (ACT/365F, adjusted pay dates)
	pv0 []float64 // amount * DF(t) on the base curve
}

func (b *Bond) curveFlows(settle date.Date, c *curve.Curve) curveFlows {
	var cf curveFlows
	last := len(b.periods) - 1
	for i, p := range b.periods {
		if !p.Pay.After(settle) {
			continue // already paid
		}
		amt := b.coupons[i]
		if i == last {
			amt += b.ts.Redemption
		}
		t := float64(p.Pay.Sub(settle)) / 365.0
		cf.t = append(cf.t, t)
		cf.pv0 = append(cf.pv0, amt*c.DF(t))
	}
	return cf
}

func (cf curveFlows) eval(z float64) (p, dp float64) {
	for i, t := range cf.t {
		pv := float64(cf.pv0[i] * math.Exp(-float64(z*t)))
		p += pv
		dp -= float64(t * pv)
	}
	return
}

func (b *Bond) curveValuation(settle date.Date, pos position, cf curveFlows, z float64) (CurveValuation, error) {
	p, dp := cf.eval(z)
	if math.IsNaN(p) || math.IsInf(p, 0) {
		return CurveValuation{}, fmt.Errorf("%w: curve price is not finite", ErrInvalidInput)
	}
	return CurveValuation{
		Settlement: settle, ZSpread: z, Dirty: p, Accrued: pos.accrued, Clean: p - pos.accrued,
		CleanPer100: (p - pos.accrued) / b.ts.Face * 100, SpreadDV01: -dp * 1e-4,
	}, nil
}

// OnCurve prices the bond by discounting every remaining cash flow on a zero
// curve shifted by a continuously-compounded spread z.
func (b *Bond) OnCurve(settle date.Date, c *curve.Curve, z float64) (CurveValuation, error) {
	if math.IsNaN(z) || math.IsInf(z, 0) {
		return CurveValuation{}, fmt.Errorf("%w: z-spread must be finite", ErrInvalidInput)
	}
	pos, err := b.locate(settle)
	if err != nil {
		return CurveValuation{}, err
	}
	return b.curveValuation(settle, pos, b.curveFlows(settle, c), z)
}

// ZSpreadFromDirty solves for the spread that reproduces a dirty price.
func (b *Bond) ZSpreadFromDirty(settle date.Date, c *curve.Curve, dirty float64) (CurveValuation, error) {
	if !finitePos(dirty) {
		return CurveValuation{}, fmt.Errorf("%w: dirty price must be positive and finite, got %g", ErrInvalidInput, dirty)
	}
	pos, err := b.locate(settle)
	if err != nil {
		return CurveValuation{}, err
	}
	cf := b.curveFlows(settle, c)
	if len(cf.t) == 0 {
		return CurveValuation{}, fmt.Errorf("%w: no remaining cash flows after settlement", ErrInvalidSettlement)
	}
	g := func(z float64) float64 { p, _ := cf.eval(z); return p - dirty }
	lo, hi, err := solver.Bracket(g, -0.5, 0.5, 1000)
	if err != nil {
		return CurveValuation{}, fmt.Errorf("%w: dirty price %g is outside the attainable range on this curve", ErrInfeasible, dirty)
	}
	fn := func(z float64) (float64, float64) { p, dp := cf.eval(z); return p - dirty, dp }
	z, _, err := solver.SafeNewton(fn, lo, hi, 0, solver.Options{})
	if err != nil {
		return CurveValuation{}, fmt.Errorf("%w: %v", ErrNoConvergence, err)
	}
	return b.curveValuation(settle, pos, cf, z)
}

// AccruedAt returns the accrued interest at a settlement date.
func (b *Bond) AccruedAt(settle date.Date) (float64, error) {
	pos, err := b.locate(settle)
	if err != nil {
		return 0, err
	}
	return pos.accrued, nil
}
