// Package schedule generates coupon schedules (unadjusted accrual periods plus
// business-day-adjusted payment dates), including short/long stubs and the
// end-of-month rule.
package schedule

import (
	"fmt"

	"yubi-bond/src/calendar"
	"yubi-bond/src/date"
)

// Period is one accrual period. Start/End are unadjusted (used for accrual);
// Pay is End adjusted by the business-day convention (used for cash timing).
// RefStart/RefEnd is the notional regular period containing [Start, End]; it
// equals [Start, End] for regular periods and is only used by ACT/ACT-ICMA.
type Period struct {
	Start, End       date.Date
	Pay              date.Date
	RefStart, RefEnd date.Date
	Stub             bool
}

// Params defines a schedule.
type Params struct {
	Issue       date.Date
	Maturity    date.Date
	FirstCoupon *date.Date // optional; switches to forward generation
	Freq        int        // coupons per year: 1, 2, 4 or 12
	EOM         bool
	BDC         calendar.BDC
	Cal         *calendar.Calendar
	LongFirst   bool // merge a short first stub into the next period
}

// ValidFreq reports whether f is a supported coupon frequency.
func ValidFreq(f int) bool { return f == 1 || f == 2 || f == 4 || f == 12 }

// Build returns the ordered accrual periods from Issue to Maturity.
func Build(p Params) ([]Period, error) {
	if !ValidFreq(p.Freq) {
		return nil, fmt.Errorf("schedule: unsupported frequency %d", p.Freq)
	}
	if !p.Issue.Before(p.Maturity) {
		return nil, fmt.Errorf("schedule: issue %s must be before maturity %s", p.Issue, p.Maturity)
	}
	step := 12 / p.Freq
	var periods []Period
	var err error
	if p.FirstCoupon != nil {
		periods, err = forward(p, step)
	} else {
		periods, err = backward(p, step)
	}
	if err != nil {
		return nil, err
	}
	for i := range periods {
		periods[i].Pay = p.Cal.Adjust(periods[i].End, p.BDC)
	}
	return periods, nil
}

// backward rolls dates back from maturity (the standard convention).
func backward(p Params, step int) ([]Period, error) {
	// ends is built in descending order; ends[0] == maturity.
	ends := []date.Date{p.Maturity}
	var boundary date.Date
	for k := 1; ; k++ {
		d := p.Maturity.AddMonths(-k*step, p.EOM)
		if d.After(p.Issue) {
			ends = append(ends, d)
			continue
		}
		boundary = d // first rolled date on or before issue
		break
	}
	n := len(ends)
	periods := make([]Period, 0, n)
	// Reverse into ascending order.
	for i := n - 1; i >= 0; i-- {
		end := ends[i]
		var start date.Date
		if i == n-1 {
			start = p.Issue
		} else {
			start = ends[i+1]
		}
		per := Period{Start: start, End: end, RefStart: start, RefEnd: end}
		if i == n-1 && boundary != p.Issue {
			per.Stub = true
			per.RefStart = boundary
		}
		periods = append(periods, per)
	}
	if p.LongFirst && periods[0].Stub && len(periods) > 1 {
		// The merged period spans two notional periods. Keep the first one as
		// the reference so End > RefEnd flags it as a long stub (the bond
		// layer rejects that combination for ACT/ACT-ICMA, which would need
		// quasi-coupon splitting).
		merged := Period{
			Start: periods[0].Start, End: periods[1].End,
			RefStart: periods[0].RefStart, RefEnd: periods[0].RefEnd, Stub: true,
		}
		periods = append([]Period{merged}, periods[2:]...)
	}
	return periods, nil
}

// forward rolls dates forward from a user-supplied first coupon date.
func forward(p Params, step int) ([]Period, error) {
	fc := *p.FirstCoupon
	if !fc.After(p.Issue) || fc.After(p.Maturity) {
		return nil, fmt.Errorf("schedule: first coupon %s must be in (issue %s, maturity %s]", fc, p.Issue, p.Maturity)
	}
	var ends []date.Date
	for k := 0; ; k++ {
		d := fc.AddMonths(k*step, p.EOM)
		if !d.Before(p.Maturity) {
			break
		}
		ends = append(ends, d)
	}
	ends = append(ends, p.Maturity) // final period always ends on maturity
	periods := make([]Period, 0, len(ends))
	prev := p.Issue
	for i, e := range ends {
		per := Period{Start: prev, End: e, RefStart: prev, RefEnd: e}
		if i == 0 {
			regStart := fc.AddMonths(-step, p.EOM)
			if regStart != p.Issue {
				// Short first stub (regStart < issue) or long first stub
				// (regStart > issue). Either way the notional regular period
				// is [regStart, firstCoupon].
				per.Stub = true
				per.RefStart = regStart
			}
		} else if i == len(ends)-1 {
			regEnd := prev.AddMonths(step, p.EOM)
			if regEnd != e {
				per.Stub = true
				per.RefEnd = regEnd
			}
		}
		periods = append(periods, per)
		prev = e
	}
	return periods, nil
}
