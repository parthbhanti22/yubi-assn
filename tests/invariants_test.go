package tests

import (
	"errors"
	"math"
	"math/big"
	"testing"

	"yubi-bond/src/bond"
	"yubi-bond/src/date"
	"yubi-bond/src/engine"
	"yubi-bond/src/gen"
)

// randomPricedBond draws a generated term sheet and a valid settlement date.
func randomBonds(t testing.TB, n int, seed uint64) []struct {
	B      *bond.Bond
	Settle date.Date
	Y      float64
} {
	t.Helper()
	r := gen.New(seed)
	var out []struct {
		B      *bond.Bond
		Settle date.Date
		Y      float64
	}
	for i := 0; len(out) < n; i++ {
		ts := gen.TermSheet(r, i)
		b, err := bond.Compile(ts)
		if err != nil {
			t.Fatalf("generator produced invalid term sheet: %v", err)
		}
		span := ts.Maturity.Sub(ts.Issue) - 20
		if span < 1 {
			continue
		}
		settle := b.SettlementFromTrade(ts.Issue.AddDays(r.Intn(span)))
		if !settle.Before(ts.Maturity) {
			continue
		}
		out = append(out, struct {
			B      *bond.Bond
			Settle date.Date
			Y      float64
		}{b, settle, 0.002 + 0.14*r.Float()})
	}
	return out
}

func TestInvariant_RoundTripYieldPriceYield(t *testing.T) {
	for i, c := range randomBonds(t, 2000, 2024) {
		v, err := c.B.FromYield(c.Settle, c.Y)
		if err != nil {
			t.Fatalf("#%d FromYield: %v", i, err)
		}
		v2, err := c.B.FromDirty(c.Settle, v.Dirty)
		if err != nil {
			t.Fatalf("#%d FromDirty: %v (ts=%+v settle=%s y=%g)", i, err, c.B.TermSheet(), c.Settle, c.Y)
		}
		if math.Abs(v2.Yield-c.Y) > 1e-10 {
			t.Fatalf("#%d round trip: y=%.15g -> price %.12g -> y=%.15g (ts=%+v settle=%s)", i, c.Y, v.Dirty, v2.Yield, c.B.TermSheet(), c.Settle)
		}
		// Clean-price entry point must agree too.
		v3, err := c.B.FromClean(c.Settle, v.Clean)
		if err != nil || math.Abs(v3.Yield-c.Y) > 1e-10 {
			t.Fatalf("#%d clean round trip: %v y=%.15g", i, err, v3.Yield)
		}
	}
}

func TestInvariant_ParWhenCouponEqualsYieldOnCouponDate(t *testing.T) {
	r := gen.New(99)
	convs := []string{"30/360US", "30E/360", "ACT/ACT-ICMA"} // conventions whose regular coupons are exactly rate/f
	for i := 0; i < 600; i++ {
		freq := []int{1, 2, 4, 12}[r.Intn(4)]
		step := 12 / freq
		n := 3 + r.Intn(60)
		issue := d(2000+r.Intn(20), 1+r.Intn(12), 15) // day 15: never clamped, never EOM
		rate := float64(1+r.Intn(1500)) / 10000
		ts := bond.TermSheet{
			ID: "PAR", Face: 100, CouponRate: rate, Frequency: freq, Issue: issue,
			Maturity: issue.AddMonths(n*step, false), DayCount: convs[r.Intn(3)], BusinessDay: "none",
		}
		b := mustCompile(t, ts)
		cfs := b.Cashflows()
		k := r.Intn(len(cfs) - 1) // settle on the end of period k (a coupon date), never the last
		settle := cfs[k].End
		v, err := b.FromYield(settle, rate)
		if err != nil {
			t.Fatal(err)
		}
		approx(t, "par dirty price", v.Dirty, 100, 1e-9)
		approx(t, "accrued on coupon date", v.Accrued, 0, 1e-12)
		approx(t, "clean == dirty on coupon date", v.Clean, v.Dirty, 1e-12)
	}
}

func TestInvariant_ZeroCouponClosedForm(t *testing.T) {
	ts := bond.TermSheet{
		ID: "ZCB", Face: 100, Frequency: 0, Issue: d(2020, 1, 1), Maturity: d(2030, 1, 1),
		DayCount: "ACT/365F", BusinessDay: "none", CompoundingFrequency: 2,
	}
	b := mustCompile(t, ts)
	settle := d(2022, 1, 1)
	tYears := float64(d(2030, 1, 1).Sub(settle)) / 365.0
	for _, y := range []float64{-0.01, 0, 0.01, 0.0537, 0.12, 0.5} {
		v, err := b.FromYield(settle, y)
		if err != nil {
			t.Fatal(err)
		}
		want := 100 / math.Pow(1+y/2, 2*tYears)
		approx(t, "zero closed form", v.Dirty, want, 1e-10*want)
		approx(t, "zero accrued", v.Accrued, 0, 0)
		// Zero-coupon: Macaulay duration equals time to maturity exactly.
		approx(t, "zero Macaulay", v.Macaulay, tYears, 1e-12)
	}
}

func TestInvariant_CleanPlusAccruedEqualsDirty(t *testing.T) {
	for i, c := range randomBonds(t, 2000, 7) {
		v, err := c.B.FromYield(c.Settle, c.Y)
		if err != nil {
			t.Fatal(err)
		}
		if math.Abs(v.Clean+v.Accrued-v.Dirty) > 1e-9 {
			t.Fatalf("#%d clean+accrued != dirty: %g + %g vs %g", i, v.Clean, v.Accrued, v.Dirty)
		}
		if v.Accrued < 0 {
			t.Fatalf("#%d negative accrued %g", i, v.Accrued)
		}
		cp := c.B.TermSheet().CouponRate * c.B.TermSheet().Face
		if v.Accrued > cp*1.0001+1e-9 && c.B.TermSheet().Frequency > 0 { // never more than a year of coupon
			t.Fatalf("#%d accrued %g exceeds annual coupon %g", i, v.Accrued, cp)
		}
	}
}

func TestInvariant_AccruedIsZeroOnEveryCouponDate(t *testing.T) {
	for i, c := range randomBonds(t, 300, 31) {
		cfs := c.B.Cashflows()
		for k := 0; k < len(cfs)-1; k++ {
			if !cfs[k].End.After(c.B.TermSheet().Issue) {
				continue
			}
			a, err := c.B.AccruedAt(cfs[k].End)
			if err != nil || a != 0 {
				t.Fatalf("#%d period %d: accrued on coupon date %s = %g (%v)", i, k, cfs[k].End, a, err)
			}
		}
	}
}

func TestInvariant_PriceStrictlyDecreasingAndConvex(t *testing.T) {
	for i, c := range randomBonds(t, 500, 5) {
		prev := math.Inf(1)
		for y := -0.03; y <= 0.40; y += 0.01 {
			v, err := c.B.FromYield(c.Settle, y)
			if err != nil {
				t.Fatalf("#%d y=%g: %v", i, y, err)
			}
			if !(v.Dirty < prev) {
				t.Fatalf("#%d price not strictly decreasing at y=%g: %g >= %g", i, y, v.Dirty, prev)
			}
			if v.Convexity <= 0 {
				t.Fatalf("#%d convexity %g <= 0 at y=%g", i, v.Convexity, y)
			}
			if v.Modified <= 0 || v.DV01 <= 0 {
				t.Fatalf("#%d modified duration/DV01 must be positive, got %g / %g", i, v.Modified, v.DV01)
			}
			prev = v.Dirty
		}
	}
}

func TestInvariant_AnalyticRiskMatchesFiniteDifference(t *testing.T) {
	const h = 1e-5
	for i, c := range randomBonds(t, 500, 77) {
		y := c.Y
		v, _ := c.B.FromYield(c.Settle, y)
		up, _ := c.B.FromYield(c.Settle, y+h)
		dn, _ := c.B.FromYield(c.Settle, y-h)
		fdMod := (dn.Dirty - up.Dirty) / (2 * h * v.Dirty)
		if math.Abs(fdMod-v.Modified) > 1e-6*(1+v.Modified) {
			t.Fatalf("#%d modified duration: analytic %.10g vs finite-diff %.10g", i, v.Modified, fdMod)
		}
		fdConv := (up.Dirty + dn.Dirty - 2*v.Dirty) / (h * h * v.Dirty)
		if math.Abs(fdConv-v.Convexity) > 2e-3*(1+v.Convexity) { // second difference is noise-limited
			t.Fatalf("#%d convexity: analytic %.8g vs finite-diff %.8g", i, v.Convexity, fdConv)
		}
		fdDV01 := (dn.Dirty - up.Dirty) / (2 * h) * 1e-4
		if math.Abs(fdDV01-v.DV01) > 1e-6*(1+v.DV01) {
			t.Fatalf("#%d DV01: analytic %.10g vs finite-diff %.10g", i, v.DV01, fdDV01)
		}
		approx(t, "elasticity = -ModDur*y", v.Elasticity, -v.Modified*y, 1e-12*(1+math.Abs(v.Elasticity)))
	}
}

func TestInvariant_ModifiedEqualsMacaulayOverOnePlusYOverF(t *testing.T) {
	b := mustCompile(t, vanilla(0.06, 10))
	for _, y := range []float64{0.01, 0.06, 0.2} {
		v, _ := b.FromYield(d(2022, 5, 3), y)
		approx(t, "Mod = Mac/(1+y/f)", v.Modified, v.Macaulay/(1+y/2), 1e-12)
	}
}

// Reference pricer in 256-bit arithmetic (independent of the engine's float64
// path): par-date settlement so every exponent is an integer.
func bigPrice(amounts []float64, y float64, f int) float64 {
	const prec = 256
	x := new(big.Float).SetPrec(prec).SetFloat64(y)
	x.Quo(x, new(big.Float).SetPrec(prec).SetInt64(int64(f)))
	x.Add(x, new(big.Float).SetPrec(prec).SetInt64(1))
	disc := new(big.Float).SetPrec(prec).SetInt64(1)
	sum := new(big.Float).SetPrec(prec)
	for _, a := range amounts {
		disc.Mul(disc, x)
		term := new(big.Float).SetPrec(prec).SetFloat64(a)
		term.Quo(term, disc)
		sum.Add(sum, term)
	}
	out, _ := sum.Float64()
	return out
}

func TestInvariant_NumericalParityWithHighPrecisionReference(t *testing.T) {
	r := gen.New(123)
	for i := 0; i < 300; i++ {
		freq := []int{1, 2, 4, 12}[r.Intn(4)]
		n := 4 + r.Intn(100)
		issue := d(2005+r.Intn(10), 1+r.Intn(12), 15)
		rate := float64(r.Intn(1200)) / 10000
		ts := bond.TermSheet{ID: "BIG", Face: 100, CouponRate: rate, Frequency: freq, Issue: issue,
			Maturity: issue.AddMonths(n*(12/freq), false), DayCount: "30/360US", BusinessDay: "none"}
		b := mustCompile(t, ts)
		cfs := b.Cashflows()
		k := r.Intn(len(cfs) - 3)
		settle := cfs[k].End
		var amounts []float64
		for _, c := range cfs[k+1:] {
			amounts = append(amounts, c.Amount)
		}
		y := 0.001 + 0.15*r.Float()
		v, err := b.FromYield(settle, y)
		if err != nil {
			t.Fatal(err)
		}
		ref := bigPrice(amounts, y, freq)
		if rel := math.Abs(v.Dirty-ref) / ref; rel > 5e-14 {
			t.Fatalf("#%d float64 vs 256-bit reference: %.17g vs %.17g (rel %.3g)", i, v.Dirty, ref, rel)
		}
	}
}

func TestEdge_SettlementBoundaries(t *testing.T) {
	ts := vanilla(0.05, 5)
	b := mustCompile(t, ts)
	if _, err := b.FromYield(ts.Maturity, 0.05); !errors.Is(err, bond.ErrInvalidSettlement) {
		t.Errorf("settlement on maturity: want ErrInvalidSettlement, got %v", err)
	}
	if _, err := b.FromYield(ts.Maturity.AddDays(10), 0.05); !errors.Is(err, bond.ErrInvalidSettlement) {
		t.Errorf("settlement after maturity: got %v", err)
	}
	if _, err := b.FromYield(ts.Issue.AddDays(-1), 0.05); !errors.Is(err, bond.ErrInvalidSettlement) {
		t.Errorf("settlement before issue: got %v", err)
	}
	// One day before maturity: final-period simple-yield branch, must be finite and near par+coupon.
	v, err := b.FromYield(ts.Maturity.AddDays(-1), 0.05)
	if err != nil {
		t.Fatal(err)
	}
	if v.Dirty < 100 || v.Dirty > 103 {
		t.Errorf("dirty one day before maturity = %g, want about 102.5", v.Dirty)
	}
	// On the issue date itself: nothing accrued.
	v, err = b.FromYield(ts.Issue, 0.05)
	if err != nil || v.Accrued != 0 {
		t.Errorf("settlement at issue: accrued=%g err=%v", v.Accrued, err)
	}
}

func TestEdge_ZeroAndNegativeYields(t *testing.T) {
	b := mustCompile(t, vanilla(0.04, 8))
	settle := d(2023, 7, 15)
	v0, err := b.FromYield(settle, 0)
	if err != nil {
		t.Fatal(err)
	}
	var sum float64
	for _, c := range b.Cashflows() {
		if c.End.After(settle) {
			sum += c.Amount
		}
	}
	approx(t, "zero yield = undiscounted sum", v0.Dirty, sum, 1e-9)
	vn, _ := b.FromYield(settle, -0.02)
	if !(vn.Dirty > v0.Dirty) {
		t.Errorf("negative yield must price above zero yield")
	}
	back, err := b.FromDirty(settle, vn.Dirty)
	if err != nil || math.Abs(back.Yield+0.02) > 1e-10 {
		t.Errorf("negative-yield round trip: %v %g", err, back.Yield)
	}
}

func TestEdge_HundredYearBond(t *testing.T) {
	ts := vanilla(0.045, 100)
	b := mustCompile(t, ts)
	for _, y := range []float64{0.001, 0.03, 0.045, 0.2} {
		v, err := b.FromYield(d(2030, 3, 3), y)
		if err != nil || math.IsNaN(v.Dirty) || v.Dirty <= 0 {
			t.Fatalf("100y at y=%g: %v %+v", y, err, v)
		}
		back, err := b.FromDirty(d(2030, 3, 3), v.Dirty)
		if err != nil || math.Abs(back.Yield-y) > 1e-10 {
			t.Fatalf("100y round trip at y=%g: %v got %g", y, err, back.Yield)
		}
	}
}

func TestEdge_PaymentDatesFallOnBusinessDays(t *testing.T) {
	ts := vanilla(0.05, 6)
	ts.BusinessDay = "following"
	ts.Holidays = []date.Date{d(2021, 7, 15), d(2022, 1, 17)}
	b := mustCompile(t, ts)
	for _, c := range b.Cashflows() {
		w := c.Pay.Weekday()
		if w == date.Saturday || w == date.Sunday {
			t.Errorf("pay date %s falls on a weekend", c.Pay)
		}
		if c.Pay == d(2021, 7, 15) || c.Pay == d(2022, 1, 17) {
			t.Errorf("pay date %s falls on a holiday", c.Pay)
		}
		if c.Pay.Before(c.End) {
			t.Errorf("following convention moved pay date %s before end %s", c.Pay, c.End)
		}
	}
}

func TestEdge_InfeasiblePricesReturnTypedErrors(t *testing.T) {
	b := mustCompile(t, vanilla(0.05, 5))
	settle := d(2021, 3, 3)
	if _, err := b.FromDirty(settle, 1e12); !errors.Is(err, bond.ErrInfeasible) {
		t.Errorf("huge price: got %v", err)
	}
	for _, p := range []float64{-5, 0, math.NaN(), math.Inf(1)} {
		if _, err := b.FromDirty(settle, p); !errors.Is(err, bond.ErrInvalidInput) {
			t.Errorf("dirty=%v: want ErrInvalidInput, got %v", p, err)
		}
	}
	for _, y := range []float64{math.NaN(), math.Inf(-1), -1.5} {
		if _, err := b.FromYield(settle, y); !errors.Is(err, bond.ErrInvalidInput) {
			t.Errorf("yield=%v: want ErrInvalidInput, got %v", y, err)
		}
	}
}

func TestEdge_MalformedTermSheetsReturnTypedErrors(t *testing.T) {
	base := vanilla(0.05, 5)
	mut := func(f func(*bond.TermSheet)) bond.TermSheet { ts := base; f(&ts); return ts }
	cases := map[string]bond.TermSheet{
		"zero face":        mut(func(t *bond.TermSheet) { t.Face = 0 }),
		"negative face":    mut(func(t *bond.TermSheet) { t.Face = -100 }),
		"NaN face":         mut(func(t *bond.TermSheet) { t.Face = math.NaN() }),
		"Inf face":         mut(func(t *bond.TermSheet) { t.Face = math.Inf(1) }),
		"negative coupon":  mut(func(t *bond.TermSheet) { t.CouponRate = -0.01 }),
		"coupon > 100%":    mut(func(t *bond.TermSheet) { t.CouponRate = 1.5 }),
		"bad frequency":    mut(func(t *bond.TermSheet) { t.Frequency = 3 }),
		"zero freq+coupon": mut(func(t *bond.TermSheet) { t.Frequency = 0 }),
		"bad day count":    mut(func(t *bond.TermSheet) { t.DayCount = "ACT/777" }),
		"bad bdc":          mut(func(t *bond.TermSheet) { t.BusinessDay = "sometime" }),
		"issue>=maturity":  mut(func(t *bond.TermSheet) { t.Maturity = t.Issue }),
		"huge lag":         mut(func(t *bond.TermSheet) { t.SettlementLag = 99 }),
		"negative redemp.": mut(func(t *bond.TermSheet) { t.Redemption = -1 }),
		"ICMA zero coupon": mut(func(t *bond.TermSheet) { t.Frequency = 0; t.CouponRate = 0; t.DayCount = "ACT/ACT-ICMA" }),
		"ICMA long stub": mut(func(t *bond.TermSheet) {
			t.DayCount = "ACT/ACT-ICMA"
			t.Issue = d(2020, 3, 1)
			t.LongFirst = true
		}),
		"first coupon before issue": mut(func(t *bond.TermSheet) { t.FirstCoupon = dptr(d(2019, 1, 1)) }),
	}
	for name, ts := range cases {
		_, err := bond.Compile(ts)
		if !errors.Is(err, bond.ErrInvalidTermSheet) {
			t.Errorf("%s: want ErrInvalidTermSheet, got %v", name, err)
		}
	}
}

// Never-panic property: random corruption of every numeric/date/string field.
func TestEdge_RandomCorruptionNeverPanics(t *testing.T) {
	r := gen.New(555)
	weird := []float64{0, -1, 1e-300, 1e300, math.NaN(), math.Inf(1), math.Inf(-1), 0.5, 1e-9, -0.99}
	convs := []string{"", "30/360US", "ACT/ACT-ICMA", "garbage", "ACT/360"}
	for i := 0; i < 20000; i++ {
		ts := gen.TermSheet(r, i)
		switch r.Intn(8) {
		case 0:
			ts.Face = weird[r.Intn(len(weird))]
		case 1:
			ts.CouponRate = weird[r.Intn(len(weird))]
		case 2:
			ts.Frequency = r.Intn(40) - 5
		case 3:
			ts.Maturity, ts.Issue = ts.Issue, ts.Maturity
		case 4:
			ts.DayCount = convs[r.Intn(len(convs))]
		case 5:
			ts.SettlementLag = r.Intn(30) - 5
		case 6:
			ts.Redemption = weird[r.Intn(len(weird))]
		case 7:
			ts.CompoundingFrequency = r.Intn(20) - 3
		}
		y := weird[r.Intn(len(weird))]
		settle := ts.Issue.AddDays(r.Intn(20000) - 500)
		b, err := bond.Compile(ts)
		if err != nil {
			continue
		}
		_, _ = b.FromYield(settle, y)
		_, _ = b.FromDirty(settle, weird[r.Intn(len(weird))])
		_, _ = b.FromClean(settle, weird[r.Intn(len(weird))])
		_ = b.Cashflows()
	}
}

func TestEngine_ErrorsAreResultsNotBatchFailures(t *testing.T) {
	good := vanilla(0.05, 5)
	bad := vanilla(0.05, 5)
	bad.Face = -1
	settle := d(2021, 3, 3)
	reqs := []engine.Request{
		{Bond: good, SettlementDate: &settle, Yield: fptr(0.05)},
		{Bond: bad, SettlementDate: &settle, Yield: fptr(0.05)},
		{Bond: good, Yield: fptr(0.05)},                                                // no date
		{Bond: good, SettlementDate: &settle},                                          // no mode
		{Bond: good, SettlementDate: &settle, Yield: fptr(0.05), CleanPrice: fptr(99)}, // two modes
		{Bond: good, SettlementDate: &settle, ZSpread: fptr(0.01)},                     // spread without curve
	}
	res := engine.PriceBatch(reqs, 3)
	if len(res) != len(reqs) {
		t.Fatalf("got %d results", len(res))
	}
	if res[0].Error != "" || res[0].Valuation == nil {
		t.Errorf("good request failed: %+v", res[0])
	}
	want := []string{"", "invalid_term_sheet", "invalid_input", "invalid_input", "invalid_input", "invalid_input"}
	for i, w := range want {
		if res[i].ErrorCode != w || res[i].Index != i {
			t.Errorf("result %d: code %q index %d, want %q", i, res[i].ErrorCode, res[i].Index, w)
		}
	}
}
