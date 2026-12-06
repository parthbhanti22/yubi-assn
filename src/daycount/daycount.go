// Package daycount implements the standard bond day-count conventions.
//
// References: ISDA 2006 Definitions section 4.16 (30/360 Bond Basis, 30E/360,
// ACT/360, ACT/365 Fixed, ACT/ACT ISDA) and ICMA Rule 251 (ACT/ACT ICMA).
package daycount

import (
	"fmt"

	"yubi-bond/src/date"
)

// Convention identifies a day-count basis.
type Convention string

const (
	Thirty360US Convention = "30/360US"     // ISDA 4.16(f) "30/360" Bond Basis
	Thirty360E  Convention = "30E/360"      // ISDA 4.16(g) Eurobond basis
	Act360      Convention = "ACT/360"      // ISDA 4.16(e)
	Act365F     Convention = "ACT/365F"     // ISDA 4.16(d)
	ActActISDA  Convention = "ACT/ACT-ISDA" // ISDA 4.16(b)
	ActActICMA  Convention = "ACT/ACT-ICMA" // ICMA Rule 251 / ISDA 4.16(c)
)

// Parse validates a convention name. Empty defaults to 30/360US.
func Parse(s string) (Convention, error) {
	switch Convention(s) {
	case "":
		return Thirty360US, nil
	case Thirty360US, Thirty360E, Act360, Act365F, ActActISDA, ActActICMA:
		return Convention(s), nil
	}
	return "", fmt.Errorf("daycount: unknown convention %q", s)
}

// RefPeriod is the regular coupon period that contains the accrual interval.
// It is only used by ACT/ACT-ICMA.
type RefPeriod struct {
	Start, End date.Date
	Freq       int // coupons per year
}

// Days returns the convention's day measure between start and end.
// For 30/360 variants this is the 30/360 day count; otherwise actual days.
// Days is antisymmetric only for the ACT family; callers pass start <= end.
func Days(c Convention, start, end date.Date) int {
	switch c {
	case Thirty360US:
		y1, m1, d1 := start.YMD()
		y2, m2, d2 := end.YMD()
		// ISDA 4.16(f): if D1 is 31 -> 30; if D2 is 31 and D1 (adjusted) is 30 -> 30.
		if d1 == 31 {
			d1 = 30
		}
		if d2 == 31 && d1 == 30 {
			d2 = 30
		}
		return 360*(y2-y1) + 30*(m2-m1) + (d2 - d1)
	case Thirty360E:
		y1, m1, d1 := start.YMD()
		y2, m2, d2 := end.YMD()
		// ISDA 4.16(g): any D = 31 -> 30.
		if d1 == 31 {
			d1 = 30
		}
		if d2 == 31 {
			d2 = 30
		}
		return 360*(y2-y1) + 30*(m2-m1) + (d2 - d1)
	default:
		return end.Sub(start)
	}
}

// YearFraction returns the accrual year fraction between start and end.
// ref is required (and validated) only for ACT/ACT-ICMA.
func YearFraction(c Convention, start, end date.Date, ref *RefPeriod) (float64, error) {
	if end.Before(start) {
		return 0, fmt.Errorf("daycount: end %s before start %s", end, start)
	}
	switch c {
	case Thirty360US, Thirty360E:
		return float64(Days(c, start, end)) / 360.0, nil
	case Act360:
		return float64(end.Sub(start)) / 360.0, nil
	case Act365F:
		return float64(end.Sub(start)) / 365.0, nil
	case ActActISDA:
		return actActISDA(start, end), nil
	case ActActICMA:
		if ref == nil || ref.Freq <= 0 {
			return 0, fmt.Errorf("daycount: ACT/ACT-ICMA requires a reference period and positive frequency")
		}
		refDays := ref.End.Sub(ref.Start)
		if refDays <= 0 {
			return 0, fmt.Errorf("daycount: ACT/ACT-ICMA reference period is empty")
		}
		return float64(end.Sub(start)) / (float64(ref.Freq) * float64(refDays)), nil
	}
	return 0, fmt.Errorf("daycount: unknown convention %q", c)
}

// actActISDA: days falling in each calendar year divided by that year's length.
//
//	yf = (Jan1(y1+1)-start)/D(y1) + (y2-y1-1) + (end-Jan1(y2))/D(y2)
func actActISDA(start, end date.Date) float64 {
	y1, _, _ := start.YMD()
	y2, _, _ := end.YMD()
	if y1 == y2 {
		return float64(end.Sub(start)) / float64(date.DaysInYear(y1))
	}
	jan1Next := date.MustNew(y1+1, 1, 1)
	jan1End := date.MustNew(y2, 1, 1)
	return float64(jan1Next.Sub(start))/float64(date.DaysInYear(y1)) +
		float64(y2-y1-1) +
		float64(end.Sub(jan1End))/float64(date.DaysInYear(y2))
}
