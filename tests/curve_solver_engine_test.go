package tests

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"testing"

	"yubi-bond/src/bond"
	"yubi-bond/src/curve"
	"yubi-bond/src/engine"
	"yubi-bond/src/gen"
	"yubi-bond/src/solver"
)

func TestCurve_InterpolationAndExtrapolation(t *testing.T) {
	pts := []curve.Point{{Tenor: 3, Rate: 0.04}, {Tenor: 1, Rate: 0.02}} // deliberately unsorted
	lin, err := curve.New(pts, curve.Linear)
	if err != nil {
		t.Fatal(err)
	}
	approx(t, "linear mid", lin.Zero(2), 0.03, 1e-15)
	approx(t, "flat extrap left", lin.Zero(0.1), 0.02, 0)
	approx(t, "flat extrap right", lin.Zero(50), 0.04, 0)
	approx(t, "DF(0)=1", lin.DF(0), 1, 0)
	ll, _ := curve.New(pts, curve.LogLinear)
	// ln DF(1) = -0.02, ln DF(3) = -0.12 -> ln DF(2) = -0.07 -> zero = 0.035
	approx(t, "loglinear DF(2)", ll.DF(2), math.Exp(-0.07), 1e-15)
	approx(t, "loglinear zero(2)", ll.Zero(2), 0.035, 1e-15)
	// Nodes are reproduced exactly by both schemes.
	for _, c := range []*curve.Curve{lin, ll} {
		approx(t, "node 1", c.Zero(1), 0.02, 1e-15)
		approx(t, "node 3", c.Zero(3), 0.04, 1e-15)
	}
	if _, err := curve.New([]curve.Point{{Tenor: 1, Rate: 0.01}, {Tenor: 1, Rate: 0.02}}, curve.Linear); err == nil {
		t.Error("duplicate tenor must fail")
	}
	if _, err := curve.New([]curve.Point{{Tenor: -1, Rate: 0.01}}, curve.Linear); err == nil {
		t.Error("negative tenor must fail")
	}
	if _, err := curve.New(nil, curve.Linear); err == nil {
		t.Error("empty curve must fail")
	}
	if _, err := curve.New([]curve.Point{{Tenor: 1, Rate: math.NaN()}}, curve.Linear); err == nil {
		t.Error("NaN rate must fail")
	}
}

func TestCurve_FlatCurvePricingMatchesManualDiscounting(t *testing.T) {
	ts := vanilla(0.05, 6)
	ts.BusinessDay = "none"
	b := mustCompile(t, ts)
	c, _ := curve.New([]curve.Point{{Tenor: 1, Rate: 0.04}, {Tenor: 30, Rate: 0.04}}, curve.Linear)
	settle := d(2022, 4, 20)
	z := 0.0125
	cv, err := b.OnCurve(settle, c, z)
	if err != nil {
		t.Fatal(err)
	}
	var want float64
	for _, cf := range b.Cashflows() {
		if cf.Pay.After(settle) {
			tt := float64(cf.Pay.Sub(settle)) / 365
			want += cf.Amount * math.Exp(-(0.04+z)*tt)
		}
	}
	approx(t, "flat curve dirty", cv.Dirty, want, 1e-9)
	approx(t, "clean = dirty - accrued", cv.Clean, cv.Dirty-cv.Accrued, 1e-12)
	if cv.SpreadDV01 <= 0 {
		t.Errorf("spread DV01 must be positive, got %g", cv.SpreadDV01)
	}
}

func TestCurve_ZSpreadRoundTrip(t *testing.T) {
	r := gen.New(4242)
	for i, c := range randomBonds(t, 400, 4242) {
		spec := gen.Curve(r)
		cu, err := curve.New(spec.Points, curve.Interp(spec.Interpolation))
		if err != nil {
			t.Fatal(err)
		}
		z := (r.Float() - 0.3) * 0.04
		cv, err := c.B.OnCurve(c.Settle, cu, z)
		if err != nil {
			t.Fatalf("#%d: %v", i, err)
		}
		back, err := c.B.ZSpreadFromDirty(c.Settle, cu, cv.Dirty)
		if err != nil {
			t.Fatalf("#%d: %v", i, err)
		}
		if math.Abs(back.ZSpread-z) > 1e-10 {
			t.Fatalf("#%d z-spread round trip: %g -> %g", i, z, back.ZSpread)
		}
	}
}

func TestSolver_SafeNewton(t *testing.T) {
	// Smooth case.
	root, it, err := solver.SafeNewton(func(x float64) (float64, float64) { return x*x*x - 2, 3 * x * x }, 0, 5, 1, solver.Options{})
	if err != nil || math.Abs(root-math.Cbrt(2)) > 1e-12 || it > 30 {
		t.Errorf("cube root: %v %v iters=%d", root, err, it)
	}
	// Derivative that lies (zero) forces the bisection safeguard; still converges.
	root, _, err = solver.SafeNewton(func(x float64) (float64, float64) { return math.Atan(x - 3), 0 }, -100, 100, 0, solver.Options{})
	if err != nil || math.Abs(root-3) > 1e-10 {
		t.Errorf("bisection fallback: %v %v", root, err)
	}
	// Newton would overshoot wildly on atan from far away; safeguard keeps it bracketed.
	root, _, err = solver.SafeNewton(func(x float64) (float64, float64) { return math.Atan(x), 1 / (1 + x*x) }, -1e6, 1e6, 1e5, solver.Options{})
	if err != nil || math.Abs(root) > 1e-9 {
		t.Errorf("atan from far start: %v %v", root, err)
	}
	// No sign change -> ErrNoBracket.
	_, _, err = solver.SafeNewton(func(x float64) (float64, float64) { return x*x + 1, 2 * x }, -1, 1, 0, solver.Options{})
	if !errors.Is(err, solver.ErrNoBracket) {
		t.Errorf("want ErrNoBracket, got %v", err)
	}
	if _, _, err := solver.Bracket(func(x float64) float64 { return 1 }, 0, 1, 100); !errors.Is(err, solver.ErrNoBracket) {
		t.Errorf("Bracket on constant: %v", err)
	}
}

func marshal(t *testing.T, v any) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(v); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestInvariant_DeterminismAcrossWorkersAndRuns(t *testing.T) {
	reqs := gen.Requests(4000, 7)
	ref := marshal(t, engine.PriceBatch(reqs, 1))
	for _, w := range []int{2, 3, 7, 16, 64} {
		if got := marshal(t, engine.PriceBatch(reqs, w)); !bytes.Equal(ref, got) {
			t.Fatalf("output with %d workers differs from 1 worker", w)
		}
	}
	for i := 0; i < 100; i++ { // same input, repeated: byte-identical
		small := reqs[:200]
		a := marshal(t, engine.PriceBatch(small, 8))
		b := marshal(t, engine.PriceBatch(small, 8))
		if !bytes.Equal(a, b) {
			t.Fatalf("run %d differs from previous run", i)
		}
	}
	// The generated workload must contain zero errors (generator emits only valid requests).
	for _, r := range engine.PriceBatch(reqs, 4) {
		if r.Error != "" {
			t.Fatalf("generated request %d failed: %s", r.Index, r.Error)
		}
	}
}

func TestEngine_ModesAndCurveRouting(t *testing.T) {
	ts := vanilla(0.05, 7)
	settle := d(2023, 2, 10)
	b := mustCompile(t, ts)
	v, _ := b.FromYield(settle, 0.061)
	spec := &engine.CurveSpec{Interpolation: "loglinear", Points: []curve.Point{{Tenor: 1, Rate: 0.03}, {Tenor: 10, Rate: 0.05}}}

	res := engine.PriceBatch([]engine.Request{
		{Bond: ts, SettlementDate: &settle, Yield: fptr(0.061)},
		{Bond: ts, SettlementDate: &settle, CleanPrice: fptr(v.Clean)},
		{Bond: ts, SettlementDate: &settle, DirtyPrice: fptr(v.Dirty)},
		{Bond: ts, SettlementDate: &settle, Curve: spec},
		{Bond: ts, SettlementDate: &settle, Curve: spec, ZSpread: fptr(0.01)},
		{Bond: ts, SettlementDate: &settle, Curve: spec, CleanPrice: fptr(v.Clean)},
		{Bond: ts, SettlementDate: &settle, Curve: spec, Yield: fptr(0.05)},
	}, 2)
	modes := []string{"yield_to_price", "clean_price_to_yield", "dirty_price_to_yield", "curve_price", "curve_price", "curve_zspread_from_clean"}
	for i, m := range modes {
		if res[i].Error != "" || res[i].Mode != m {
			t.Fatalf("request %d: mode %q err %q, want mode %q", i, res[i].Mode, res[i].Error, m)
		}
	}
	approx(t, "clean-price mode recovers yield", res[1].Valuation.Yield, 0.061, 1e-10)
	approx(t, "dirty-price mode recovers yield", res[2].Valuation.Yield, 0.061, 1e-10)
	// Spread solved from the price must reprice to that price on the curve.
	cu, _ := curve.New(spec.Points, curve.LogLinear)
	re, _ := b.OnCurve(settle, cu, res[5].Curve.ZSpread)
	approx(t, "z-spread reprices", re.Clean, v.Clean, 1e-8)
	if !errors.Is(errFrom(res[6]), bond.ErrInvalidInput) {
		t.Errorf("yield+curve must be rejected, got %+v", res[6])
	}
}

func errFrom(r engine.Result) error {
	if r.Error == "" {
		return nil
	}
	switch r.ErrorCode {
	case "invalid_input":
		return bond.ErrInvalidInput
	case "invalid_term_sheet":
		return bond.ErrInvalidTermSheet
	}
	return errors.New(r.Error)
}

func TestEngine_TradeDateAppliesSettlementLag(t *testing.T) {
	ts := vanilla(0.05, 5)
	ts.SettlementLag = 2
	ts.Holidays = nil
	trade := d(2022, 3, 4) // Friday -> T+2 = Tuesday 2022-03-08
	res := engine.PriceOne(0, engine.Request{Bond: ts, TradeDate: &trade, Yield: fptr(0.05)})
	if res.Error != "" || res.Valuation.Settlement != d(2022, 3, 8) {
		t.Fatalf("settlement: %+v", res)
	}
}

func TestEngine_JSONRoundTripOfTermSheet(t *testing.T) {
	raw := `{"bond":{"id":"X","face":1000,"coupon_rate":0.0625,"frequency":2,"issue_date":"2021-05-31","maturity_date":"2031-05-31",
	"day_count":"ACT/ACT-ICMA","business_day_convention":"modified_following","end_of_month":true,"settlement_lag":1,
	"holidays":["2024-05-27"]},"trade_date":"2024-05-24","yield":0.058}`
	var req engine.Request
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		t.Fatal(err)
	}
	res := engine.PriceOne(0, req)
	if res.Error != "" || res.Valuation == nil {
		t.Fatalf("%+v", res)
	}
	// Friday trade + T+1 skipping Monday holiday (Memorial Day listed) -> Tuesday 2024-05-28? weekend+holiday:
	// 05-25 Sat, 05-26 Sun, 05-27 holiday, 05-28 Tue.
	if res.Valuation.Settlement != d(2024, 5, 28) {
		t.Errorf("settlement %s, want 2024-05-28", res.Valuation.Settlement)
	}
	if err := json.Unmarshal([]byte(`{"bond":{"issue_date":"2021-02-30"}}`), &req); err == nil {
		t.Error("invalid calendar date in JSON must be rejected")
	}
}
