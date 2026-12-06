package tests

import (
	"testing"

	"yubi-bond/src/calendar"
	"yubi-bond/src/date"
	"yubi-bond/src/schedule"
)

func build(t *testing.T, p schedule.Params) []schedule.Period {
	t.Helper()
	if p.BDC == "" {
		p.BDC = calendar.None
	}
	per, err := schedule.Build(p)
	if err != nil {
		t.Fatal(err)
	}
	return per
}

func TestScheduleRegular(t *testing.T) {
	per := build(t, schedule.Params{Issue: d(2020, 1, 15), Maturity: d(2025, 1, 15), Freq: 2})
	if len(per) != 10 {
		t.Fatalf("want 10 periods, got %d", len(per))
	}
	if per[0].End != d(2020, 7, 15) || per[0].Stub {
		t.Errorf("first period wrong: %+v", per[0])
	}
	for i := 1; i < len(per); i++ {
		if per[i].Start != per[i-1].End {
			t.Errorf("gap between period %d and %d", i-1, i)
		}
	}
	if per[9].End != d(2025, 1, 15) {
		t.Errorf("last period must end at maturity")
	}
}

func TestScheduleShortAndLongFirstStub(t *testing.T) {
	p := schedule.Params{Issue: d(2020, 3, 1), Maturity: d(2022, 1, 15), Freq: 2}
	per := build(t, p)
	if len(per) != 4 || !per[0].Stub || per[0].End != d(2020, 7, 15) || per[0].RefStart != d(2020, 1, 15) {
		t.Fatalf("short first stub wrong: %+v", per)
	}
	p.LongFirst = true
	per = build(t, p)
	if len(per) != 3 || per[0].Start != d(2020, 3, 1) || per[0].End != d(2021, 1, 15) {
		t.Fatalf("long first stub wrong: %+v", per)
	}
}

func TestScheduleEndOfMonthRule(t *testing.T) {
	on := build(t, schedule.Params{Issue: d(2023, 1, 1), Maturity: d(2024, 2, 29), Freq: 2, EOM: true})
	off := build(t, schedule.Params{Issue: d(2023, 1, 1), Maturity: d(2024, 2, 29), Freq: 2, EOM: false})
	if on[len(on)-2].End != d(2023, 8, 31) {
		t.Errorf("EOM on: got %s want 2023-08-31", on[len(on)-2].End)
	}
	if off[len(off)-2].End != d(2023, 8, 29) {
		t.Errorf("EOM off: got %s want 2023-08-29", off[len(off)-2].End)
	}
}

func TestScheduleBusinessDayConventions(t *testing.T) {
	// 2020-03-01 and 2020-05-31 are Sundays.
	cal := calendar.New(nil)
	cases := []struct {
		in   date.Date
		bdc  calendar.BDC
		want date.Date
	}{
		{d(2020, 3, 1), calendar.Following, d(2020, 3, 2)},
		{d(2020, 3, 1), calendar.Preceding, d(2020, 2, 28)},
		{d(2020, 5, 31), calendar.ModifiedFollowing, d(2020, 5, 29)}, // following would cross the month
		{d(2020, 5, 31), calendar.Following, d(2020, 6, 1)},
		{d(2020, 3, 1), calendar.None, d(2020, 3, 1)},
	}
	for _, c := range cases {
		if got := cal.Adjust(c.in, c.bdc); got != c.want {
			t.Errorf("%s %s: got %s want %s", c.in, c.bdc, got, c.want)
		}
	}
	// Holiday on a weekday pushes the date.
	hol := calendar.New([]date.Date{d(2020, 3, 2)})
	if got := hol.Adjust(d(2020, 3, 1), calendar.Following); got != d(2020, 3, 3) {
		t.Errorf("holiday following: got %s", got)
	}
	if got := hol.AddBusinessDays(d(2020, 2, 28), 2); got != d(2020, 3, 4) {
		t.Errorf("T+2 over weekend and holiday: got %s want 2020-03-04", got)
	}
}

func TestScheduleForwardFromFirstCoupon(t *testing.T) {
	fc := d(2020, 9, 30)
	per := build(t, schedule.Params{Issue: d(2020, 6, 1), FirstCoupon: &fc, Maturity: d(2022, 1, 15), Freq: 2, EOM: true})
	// ends: 2020-09-30, 2021-03-31, 2021-09-30, 2022-01-15 (short last stub)
	if len(per) != 4 || per[1].End != d(2021, 3, 31) || per[3].End != d(2022, 1, 15) || !per[3].Stub {
		t.Fatalf("forward schedule wrong: %+v", per)
	}
}

func TestScheduleRejectsBadParams(t *testing.T) {
	bad := []schedule.Params{
		{Issue: d(2020, 1, 1), Maturity: d(2020, 1, 1), Freq: 2},
		{Issue: d(2021, 1, 1), Maturity: d(2020, 1, 1), Freq: 2},
		{Issue: d(2020, 1, 1), Maturity: d(2025, 1, 1), Freq: 3},
		{Issue: d(2020, 1, 1), Maturity: d(2025, 1, 1), Freq: 0},
	}
	for i, p := range bad {
		p.BDC = calendar.None
		if _, err := schedule.Build(p); err == nil {
			t.Errorf("case %d should fail", i)
		}
	}
	fc := d(2019, 1, 1)
	if _, err := schedule.Build(schedule.Params{Issue: d(2020, 1, 1), FirstCoupon: &fc, Maturity: d(2025, 1, 1), Freq: 2, BDC: calendar.None}); err == nil {
		t.Error("first coupon before issue must fail")
	}
}
