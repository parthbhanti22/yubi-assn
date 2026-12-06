// Package bond compiles term sheets into cash-flow schedules and prices them
// from yields, prices, or a zero curve, with analytic risk measures.
package bond

import (
	"errors"
	"fmt"
	"math"

	"yubi-bond/src/calendar"
	"yubi-bond/src/date"
	"yubi-bond/src/daycount"
	"yubi-bond/src/schedule"
)

// Typed, wrappable error categories. The engine never panics on bad input;
// it returns an error that matches exactly one of these via errors.Is.
var (
	ErrInvalidTermSheet  = errors.New("invalid_term_sheet")
	ErrInvalidSettlement = errors.New("invalid_settlement")
	ErrInvalidInput      = errors.New("invalid_input")
	ErrInfeasible        = errors.New("infeasible_price")
	ErrNoConvergence     = errors.New("no_convergence")
)

// Code maps an error to a stable machine-readable code.
func Code(err error) string {
	for _, e := range []error{ErrInvalidTermSheet, ErrInvalidSettlement, ErrInvalidInput, ErrInfeasible, ErrNoConvergence} {
		if errors.Is(err, e) {
			return e.Error()
		}
	}
	return "internal"
}

// TermSheet is the JSON-facing bond definition.
type TermSheet struct {
	ID                   string      `json:"id"`
	Face                 float64     `json:"face"`
	CouponRate           float64     `json:"coupon_rate"` // annual, decimal (0.05 = 5%)
	Frequency            int         `json:"frequency"`   // 0 = zero coupon; 1,2,4,12
	Issue                date.Date   `json:"issue_date"`
	FirstCoupon          *date.Date  `json:"first_coupon_date,omitempty"`
	Maturity             date.Date   `json:"maturity_date"`
	DayCount             string      `json:"day_count"`
	BusinessDay          string      `json:"business_day_convention"`
	Holidays             []date.Date `json:"holidays,omitempty"`
	EndOfMonth           bool        `json:"end_of_month"`
	LongFirst            bool        `json:"long_first_coupon"`
	SettlementLag        int         `json:"settlement_lag"`
	Redemption           float64     `json:"redemption"`            // default = face
	CompoundingFrequency int         `json:"compounding_frequency"` // zero-coupon only; default 1
	// FinalPeriodYield selects how the last coupon period is discounted:
	// "simple" (default; money-market street convention, as in Excel PRICE) or
	// "compound" (same periodic compounding as every other period, as QuantLib does).
	FinalPeriodYield string `json:"final_period_yield,omitempty"`
	// YieldTime selects how discount exponents are measured:
	// "period" (default; street/ICMA/Excel style): the exponent steps by one per
	// coupon period and the first period contributes its remaining fraction.
	// "year_fraction" (QuantLib style): exponent = frequency x sum of the day-count
	// year fractions from settlement. The two coincide for 30/360, 30E/360 and
	// ACT/ACT-ICMA; they differ for ACT/360, ACT/365F and ACT/ACT-ISDA.
	YieldTime string `json:"yield_time,omitempty"`
}

func finitePos(x float64) bool { return x > 0 && !math.IsInf(x, 0) && !math.IsNaN(x) }

func invalidTS(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidTermSheet, fmt.Sprintf(format, a...))
}

// Bond is a compiled, immutable instrument. Safe for concurrent use.
type Bond struct {
	ts      TermSheet
	conv    daycount.Convention
	cal     *calendar.Calendar
	periods []schedule.Period
	coupons []float64
	yfs     []float64 // full-period year fractions (coupon = face*rate*yf)
	comp    int       // compounding frequency used for discounting
	zero    bool
}

// Compile validates the term sheet and builds the schedule.
func Compile(ts TermSheet) (*Bond, error) {
	if !finitePos(ts.Face) {
		return nil, invalidTS("face must be positive and finite, got %g", ts.Face)
	}
	if ts.Redemption == 0 {
		ts.Redemption = ts.Face
	}
	if !finitePos(ts.Redemption) {
		return nil, invalidTS("redemption must be positive and finite, got %g", ts.Redemption)
	}
	if math.IsNaN(ts.CouponRate) || math.IsInf(ts.CouponRate, 0) || ts.CouponRate < 0 || ts.CouponRate > 1 {
		return nil, invalidTS("coupon_rate must be in [0,1], got %g", ts.CouponRate)
	}
	switch ts.Frequency {
	case 0, 1, 2, 4, 12:
	default:
		return nil, invalidTS("frequency must be one of 0,1,2,4,12, got %d", ts.Frequency)
	}
	switch ts.YieldTime {
	case "", "period", "year_fraction":
	default:
		return nil, invalidTS("yield_time must be \"period\" or \"year_fraction\", got %q", ts.YieldTime)
	}
	switch ts.FinalPeriodYield {
	case "", "simple", "compound":
	default:
		return nil, invalidTS("final_period_yield must be \"simple\" or \"compound\", got %q", ts.FinalPeriodYield)
	}
	if ts.Frequency == 0 && ts.CouponRate != 0 {
		return nil, invalidTS("zero-coupon bond (frequency 0) must have coupon_rate 0")
	}
	if ts.SettlementLag < 0 || ts.SettlementLag > 10 {
		return nil, invalidTS("settlement_lag must be in [0,10], got %d", ts.SettlementLag)
	}
	if !ts.Issue.Before(ts.Maturity) {
		return nil, invalidTS("issue_date %s must be before maturity_date %s", ts.Issue, ts.Maturity)
	}
	conv, err := daycount.Parse(ts.DayCount)
	if err != nil {
		return nil, invalidTS("%v", err)
	}
	bdc, err := calendar.ParseBDC(ts.BusinessDay)
	if err != nil {
		return nil, invalidTS("%v", err)
	}
	if conv == daycount.ActActICMA && ts.Frequency == 0 {
		return nil, invalidTS("ACT/ACT-ICMA requires a coupon frequency")
	}
	b := &Bond{ts: ts, conv: conv, cal: calendar.New(ts.Holidays)}

	if ts.Frequency == 0 {
		b.zero = true
		b.comp = ts.CompoundingFrequency
		if b.comp == 0 {
			b.comp = 1
		}
		if !schedule.ValidFreq(b.comp) {
			return nil, invalidTS("compounding_frequency must be one of 1,2,4,12, got %d", b.comp)
		}
		b.periods = []schedule.Period{{
			Start: ts.Issue, End: ts.Maturity, Pay: b.cal.Adjust(ts.Maturity, bdc),
			RefStart: ts.Issue, RefEnd: ts.Maturity,
		}}
		b.coupons = []float64{0}
		return b, nil
	}

	b.comp = ts.Frequency
	periods, err := schedule.Build(schedule.Params{
		Issue: ts.Issue, Maturity: ts.Maturity, FirstCoupon: ts.FirstCoupon,
		Freq: ts.Frequency, EOM: ts.EndOfMonth, BDC: bdc, Cal: b.cal, LongFirst: ts.LongFirst,
	})
	if err != nil {
		return nil, invalidTS("%v", err)
	}
	b.periods = periods
	b.coupons = make([]float64, len(periods))
	b.yfs = make([]float64, len(periods))
	for i, p := range periods {
		if conv == daycount.ActActICMA && (p.Start.Before(p.RefStart) || p.End.After(p.RefEnd)) {
			return nil, invalidTS("ACT/ACT-ICMA with a long stub period is not supported")
		}
		var ref *daycount.RefPeriod
		if conv == daycount.ActActICMA {
			ref = &daycount.RefPeriod{Start: p.RefStart, End: p.RefEnd, Freq: ts.Frequency}
		}
		yf, err := daycount.YearFraction(conv, p.Start, p.End, ref)
		if err != nil {
			return nil, invalidTS("%v", err)
		}
		b.yfs[i] = yf
		b.coupons[i] = ts.Face * ts.CouponRate * yf
	}
	return b, nil
}

// refFor returns the ACT/ACT-ICMA reference period of period i (nil for other conventions).
func (b *Bond) refFor(i int) *daycount.RefPeriod {
	if b.conv != daycount.ActActICMA {
		return nil
	}
	p := b.periods[i]
	return &daycount.RefPeriod{Start: p.RefStart, End: p.RefEnd, Freq: b.ts.Frequency}
}

// Cashflow is one scheduled payment.
type Cashflow struct {
	Start  date.Date `json:"accrual_start"`
	End    date.Date `json:"accrual_end"`
	Pay    date.Date `json:"pay_date"`
	Amount float64   `json:"amount"` // coupon, plus redemption on the final flow
}

// Cashflows returns the full schedule from issue.
func (b *Bond) Cashflows() []Cashflow {
	out := make([]Cashflow, len(b.periods))
	for i, p := range b.periods {
		amt := b.coupons[i]
		if i == len(b.periods)-1 {
			amt += b.ts.Redemption
		}
		out[i] = Cashflow{Start: p.Start, End: p.End, Pay: p.Pay, Amount: amt}
	}
	return out
}

// TermSheet returns the (defaulted) term sheet.
func (b *Bond) TermSheet() TermSheet { return b.ts }

// SettlementFromTrade applies the settlement lag in business days.
func (b *Bond) SettlementFromTrade(trade date.Date) date.Date {
	return b.cal.AddBusinessDays(trade, b.ts.SettlementLag)
}
