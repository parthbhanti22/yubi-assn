package tests

import (
	"math"
	"testing"

	"yubi-bond/src/bond"
	"yubi-bond/src/date"
)

func d(y, m, day int) date.Date { return date.MustNew(y, m, day) }

func fptr(x float64) *float64 { return &x }

func dptr(x date.Date) *date.Date { return &x }

func mustCompile(t testing.TB, ts bond.TermSheet) *bond.Bond {
	t.Helper()
	b, err := bond.Compile(ts)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return b
}

func approx(t testing.TB, name string, got, want, tol float64) {
	t.Helper()
	if math.IsNaN(got) || math.Abs(got-want) > tol {
		t.Fatalf("%s: got %.15g want %.15g (tol %g)", name, got, want, tol)
	}
}

// vanilla returns a regular semi-annual 30/360 bond on the 15th.
func vanilla(rate float64, years int) bond.TermSheet {
	return bond.TermSheet{
		ID: "VAN", Face: 100, CouponRate: rate, Frequency: 2,
		Issue: d(2020, 1, 15), Maturity: d(2020+years, 1, 15),
		DayCount: "30/360US", BusinessDay: "following",
	}
}

func rng(seed uint64) *genRNG { return newGenRNG(seed) }
