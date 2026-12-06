package tests

import (
	"testing"
	"time"

	"yubi-bond/src/date"
	"yubi-bond/src/daycount"
)

func TestDateMatchesStdlibEveryDay(t *testing.T) {
	// Oracle: time.Time, over 1800-01-01 .. 2400-12-31.
	start := time.Date(1800, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2400, 12, 31, 0, 0, 0, 0, time.UTC)
	for tm := start; !tm.After(end); tm = tm.AddDate(0, 0, 1) {
		y, m, dd := tm.Date()
		got := date.MustNew(y, int(m), dd)
		if int(got) != int(tm.Unix()/86400) {
			t.Fatalf("%v: day number %d != %d", tm, got, tm.Unix()/86400)
		}
		gy, gm, gd := got.YMD()
		if gy != y || gm != int(m) || gd != dd {
			t.Fatalf("%v: round trip gave %d-%d-%d", tm, gy, gm, gd)
		}
		if int(got.Weekday()) != int(tm.Weekday()) {
			t.Fatalf("%v: weekday %d != %d", tm, got.Weekday(), tm.Weekday())
		}
	}
}

func TestDateAddMonthsEndOfMonth(t *testing.T) {
	cases := []struct {
		from date.Date
		n    int
		eom  bool
		want date.Date
	}{
		{d(2024, 2, 29), 12, true, d(2025, 2, 28)},
		{d(2024, 1, 31), 1, true, d(2024, 2, 29)},
		{d(2024, 1, 31), 1, false, d(2024, 2, 29)}, // clamped
		{d(2023, 2, 28), 1, true, d(2023, 3, 31)},  // Feb 28 is month end in 2023
		{d(2023, 2, 28), 1, false, d(2023, 3, 28)},
		{d(2024, 8, 31), -6, true, d(2024, 2, 29)},
		{d(2024, 3, 31), -1, false, d(2024, 2, 29)},
		{d(2020, 11, 30), 3, true, d(2021, 2, 28)},
	}
	for _, c := range cases {
		if got := c.from.AddMonths(c.n, c.eom); got != c.want {
			t.Errorf("%s +%dm eom=%v: got %s want %s", c.from, c.n, c.eom, got, c.want)
		}
	}
}

func TestDateParseRejectsInvalid(t *testing.T) {
	for _, s := range []string{"2023-02-29", "2023-13-01", "23-01-01", "2023-1-1", "", "2023/01/01", "2023-00-10", "abcd-ef-gh"} {
		if _, err := date.Parse(s); err == nil {
			t.Errorf("Parse(%q) should fail", s)
		}
	}
	if _, err := date.Parse("2024-02-29"); err != nil {
		t.Errorf("leap day should parse: %v", err)
	}
}

func yf(t *testing.T, c daycount.Convention, a, b date.Date, ref *daycount.RefPeriod) float64 {
	t.Helper()
	v, err := daycount.YearFraction(c, a, b, ref)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestDayCountReferenceExamples(t *testing.T) {
	// 30/360 Bond Basis (ISDA 4.16(f)) vs 30E/360 (4.16(g)) differ when D2=31 and D1<30.
	if got := daycount.Days(daycount.Thirty360US, d(2007, 1, 29), d(2007, 3, 31)); got != 62 {
		t.Errorf("30/360US 29-Jan..31-Mar = %d, want 62", got)
	}
	if got := daycount.Days(daycount.Thirty360E, d(2007, 1, 29), d(2007, 3, 31)); got != 61 {
		t.Errorf("30E/360 29-Jan..31-Mar = %d, want 61", got)
	}
	// D1=31 -> 30, then D2=31 -> 30 under Bond Basis.
	if got := daycount.Days(daycount.Thirty360US, d(2020, 1, 31), d(2020, 3, 31)); got != 60 {
		t.Errorf("30/360US 31-Jan..31-Mar = %d, want 60", got)
	}
	if got := daycount.Days(daycount.Thirty360US, d(2020, 1, 31), d(2020, 2, 28)); got != 28 {
		t.Errorf("30/360US 31-Jan..28-Feb = %d, want 28", got)
	}
	// Classic ISDA ACT/ACT example: 1-Nov-2003 .. 1-May-2004 = 61/365 + 121/366 = 0.497724.
	approx(t, "ACT/ACT-ISDA", yf(t, daycount.ActActISDA, d(2003, 11, 1), d(2004, 5, 1), nil), 61.0/365+121.0/366, 1e-15)
	approx(t, "ACT/ACT-ISDA rounded", yf(t, daycount.ActActISDA, d(2003, 11, 1), d(2004, 5, 1), nil), 0.497724, 5e-7)
	// ICMA: 182 actual days in a semi-annual reference period -> exactly 1/2.
	ref := &daycount.RefPeriod{Start: d(2003, 11, 1), End: d(2004, 5, 1), Freq: 2}
	approx(t, "ACT/ACT-ICMA", yf(t, daycount.ActActICMA, d(2003, 11, 1), d(2004, 5, 1), ref), 0.5, 1e-15)
	// Leap-year handling.
	approx(t, "ISDA 28-Feb..1-Mar-2024", yf(t, daycount.ActActISDA, d(2024, 2, 28), d(2024, 3, 1), nil), 2.0/366, 1e-15)
	approx(t, "ISDA 28-Feb..1-Mar-2023", yf(t, daycount.ActActISDA, d(2023, 2, 28), d(2023, 3, 1), nil), 1.0/365, 1e-15)
	approx(t, "ACT/360 full 2024", yf(t, daycount.Act360, d(2024, 1, 1), d(2025, 1, 1), nil), 366.0/360, 1e-15)
	approx(t, "ACT/365F full 2024", yf(t, daycount.Act365F, d(2024, 1, 1), d(2025, 1, 1), nil), 366.0/365, 1e-15)
	// Multi-year ISDA splits by calendar year: 292 days left in 2019 (of 365),
	// four whole years (2020-2023), 74 days of 2024 (of 366).
	approx(t, "ISDA multi-year", yf(t, daycount.ActActISDA, d(2019, 3, 15), d(2024, 3, 15), nil), 292.0/365+4+74.0/366, 1e-15)
}

func TestDayCountISDAIsAdditive(t *testing.T) {
	r := rng(11)
	for i := 0; i < 5000; i++ {
		a := d(1990+r.Intn(60), 1+r.Intn(12), 1+r.Intn(28))
		b := a.AddDays(r.Intn(4000))
		c := b.AddDays(r.Intn(4000))
		for _, conv := range []daycount.Convention{daycount.ActActISDA, daycount.Act360, daycount.Act365F} {
			whole := yf(t, conv, a, c, nil)
			parts := yf(t, conv, a, b, nil) + yf(t, conv, b, c, nil)
			approx(t, string(conv)+" additivity", parts, whole, 1e-12)
		}
	}
}

func TestDayCountRejectsBadInput(t *testing.T) {
	if _, err := daycount.YearFraction(daycount.Act360, d(2020, 2, 1), d(2020, 1, 1), nil); err == nil {
		t.Error("end before start must error")
	}
	if _, err := daycount.YearFraction(daycount.ActActICMA, d(2020, 1, 1), d(2020, 2, 1), nil); err == nil {
		t.Error("ICMA without reference period must error")
	}
	if _, err := daycount.Parse("ACT/999"); err == nil {
		t.Error("unknown convention must error")
	}
}
