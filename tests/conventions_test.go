package tests

import (
	"errors"
	"math"
	"testing"

	"yubi-bond/src/bond"
	"yubi-bond/src/gen"
)

// Accrued interest = face x rate x yearFraction(start, settle). Hand-derived ISDA case:
// period 2023-07-15..2024-07-15, settle 2024-03-01: 170 days in 2023 (of 365) + 60 days in 2024 (of 366).
// A pro-rata share of the coupon would be off by about 0.006 per 100 here.
func TestAccrued_ActActISDA_StraddlingLeapYear(t *testing.T) {
	ts := bond.TermSheet{ID: "ISDA", Face: 100, CouponRate: 0.12, Frequency: 1, Issue: d(2023, 7, 15),
		Maturity: d(2028, 7, 15), DayCount: "ACT/ACT-ISDA", BusinessDay: "none"}
	b := mustCompile(t, ts)
	got, err := b.AccruedAt(d(2024, 3, 1))
	if err != nil {
		t.Fatal(err)
	}
	approx(t, "ISDA accrued", got, 100*0.12*(170.0/365+60.0/366), 1e-12)
}

func TestAccrued_ICMAUsesReferencePeriodAndEqualsCouponAtPeriodEnd(t *testing.T) {
	ts := bond.TermSheet{ID: "ICMA", Face: 100, CouponRate: 0.06, Frequency: 2, Issue: d(2020, 1, 15),
		Maturity: d(2025, 1, 15), DayCount: "ACT/ACT-ICMA", BusinessDay: "none"}
	b := mustCompile(t, ts)
	// 2020-04-15 is 91 days into the 182-day period 2020-01-15..2020-07-15: exactly half a coupon.
	got, _ := b.AccruedAt(d(2020, 4, 15))
	approx(t, "ICMA half-period accrued", got, 1.5, 1e-12)
	// One day before the coupon date, accrued is 181/182 of the coupon.
	got, _ = b.AccruedAt(d(2020, 7, 14))
	approx(t, "ICMA 181/182", got, 3.0*181/182, 1e-12)
}

func variant(ts bond.TermSheet, yieldTime, final string) bond.TermSheet {
	ts.YieldTime, ts.FinalPeriodYield = yieldTime, final
	return ts
}

// The pricing options must preserve every structural invariant.
func TestInvariants_HoldForAllYieldTimeAndFinalPeriodVariants(t *testing.T) {
	variants := [][2]string{{"period", "simple"}, {"period", "compound"}, {"year_fraction", "simple"}, {"year_fraction", "compound"}}
	const h = 1e-5
	for _, vr := range variants {
		for i, c := range randomBonds(t, 400, 91) {
			b := mustCompile(t, variant(c.B.TermSheet(), vr[0], vr[1]))
			v, err := b.FromYield(c.Settle, c.Y)
			if err != nil {
				t.Fatalf("%v #%d: %v", vr, i, err)
			}
			back, err := b.FromDirty(c.Settle, v.Dirty)
			if err != nil || math.Abs(back.Yield-c.Y) > 1e-10 {
				t.Fatalf("%v #%d round trip: %v y=%g -> %g", vr, i, err, c.Y, back.Yield)
			}
			if math.Abs(v.Clean+v.Accrued-v.Dirty) > 1e-9 || v.Convexity <= 0 || v.Modified <= 0 {
				t.Fatalf("%v #%d: invalid price/risk %+v", vr, i, v)
			}
			up, _ := b.FromYield(c.Settle, c.Y+h)
			dn, _ := b.FromYield(c.Settle, c.Y-h)
			fd := (dn.Dirty - up.Dirty) / (2 * h * v.Dirty)
			if math.Abs(fd-v.Modified) > 1e-6*(1+v.Modified) {
				t.Fatalf("%v #%d modified duration: analytic %g vs finite-diff %g", vr, i, v.Modified, fd)
			}
			if !(up.Dirty < v.Dirty && v.Dirty < dn.Dirty) {
				t.Fatalf("%v #%d price not decreasing in yield", vr, i)
			}
		}
	}
}

// 30/360, 30E/360 and ACT/ACT-ICMA have year fraction exactly 1/f per regular period,
// so both yield-time conventions must agree (on coupon dates, where there is no 31st-of-month effect).
func TestYieldTime_ConventionsAgreeWhenPeriodsAreExactlyOneOverF(t *testing.T) {
	r := gen.New(8)
	for i := 0; i < 300; i++ {
		freq := []int{1, 2, 4, 12}[r.Intn(4)]
		issue := d(2000+r.Intn(20), 1+r.Intn(12), 15)
		ts := bond.TermSheet{ID: "AGR", Face: 100, CouponRate: float64(1+r.Intn(1200)) / 10000, Frequency: freq, Issue: issue,
			Maturity: issue.AddMonths((3+r.Intn(40))*(12/freq), false), BusinessDay: "none",
			DayCount: []string{"30/360US", "30E/360", "ACT/ACT-ICMA"}[r.Intn(3)]}
		a := mustCompile(t, variant(ts, "period", "compound"))
		b := mustCompile(t, variant(ts, "year_fraction", "compound"))
		cfs := a.Cashflows()
		settle := cfs[r.Intn(len(cfs)-1)].End
		y := 0.005 + 0.1*r.Float()
		va, _ := a.FromYield(settle, y)
		vb, _ := b.FromYield(settle, y)
		approx(t, "period vs year_fraction", va.Dirty, vb.Dirty, 1e-9)
	}
}

// ...and they genuinely differ where the year fraction of a period is not 1/f.
func TestYieldTime_DiffersForActActISDAActual360(t *testing.T) {
	ts := bond.TermSheet{ID: "D", Face: 100, CouponRate: 0.05, Frequency: 1, Issue: d(2000, 1, 15), Maturity: d(2030, 1, 15),
		DayCount: "ACT/360", BusinessDay: "none"}
	a := mustCompile(t, variant(ts, "period", "compound"))
	b := mustCompile(t, variant(ts, "year_fraction", "compound"))
	va, _ := a.FromYield(d(2010, 1, 15), 0.08)
	vb, _ := b.FromYield(d(2010, 1, 15), 0.08)
	if math.Abs(va.Dirty-vb.Dirty) < 0.1 {
		t.Errorf("expected a material difference for annual ACT/360, got %g vs %g", va.Dirty, vb.Dirty)
	}
}

func TestFinalPeriodYield_SimpleVersusCompound(t *testing.T) {
	ts := vanilla(0.06, 5)
	ts.BusinessDay = "none"
	settle := d(2024, 11, 15) // 4 months into the final period 2024-07-15..2025-01-15
	simple := mustCompile(t, variant(ts, "", "simple"))
	comp := mustCompile(t, variant(ts, "", "compound"))
	y := 0.10
	vs, _ := simple.FromYield(settle, y)
	vc, _ := comp.FromYield(settle, y)
	// 30/360: Jul-15 -> Nov-15 is 120 of 180 days elapsed; w = 60/180 = 1/3. Cash flow = 103 (face 100, coupon 3).
	w := 1.0 / 3.0
	approx(t, "simple", vs.Dirty, 103/(1+w*y/2), 1e-10)
	approx(t, "compound", vc.Dirty, 103*math.Pow(1+y/2, -w), 1e-10)
	if vs.Dirty == vc.Dirty {
		t.Error("variants should differ in the final period")
	}
	// Away from the final period the option has no effect.
	vs2, _ := simple.FromYield(d(2022, 3, 3), y)
	vc2, _ := comp.FromYield(d(2022, 3, 3), y)
	approx(t, "no effect before final period", vs2.Dirty, vc2.Dirty, 0)
}

func TestNewOptions_RejectInvalidValues(t *testing.T) {
	ts := vanilla(0.05, 5)
	ts.YieldTime = "weekly"
	if _, err := bond.Compile(ts); !errors.Is(err, bond.ErrInvalidTermSheet) {
		t.Errorf("bad yield_time: %v", err)
	}
	ts = vanilla(0.05, 5)
	ts.FinalPeriodYield = "exotic"
	if _, err := bond.Compile(ts); !errors.Is(err, bond.ErrInvalidTermSheet) {
		t.Errorf("bad final_period_yield: %v", err)
	}
}
