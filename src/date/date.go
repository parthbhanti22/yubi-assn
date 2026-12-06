// Package date provides a timezone-free calendar date type.
//
// A Date is the number of days since 1970-01-01 in the proleptic Gregorian
// calendar. Using integer day numbers (instead of time.Time) removes timezone
// and DST hazards and makes day-count arithmetic exact and allocation-free.
// Conversions use Howard Hinnant's civil-date algorithms.
package date

import (
	"fmt"
	"strconv"
	"strings"
)

// Date is days since 1970-01-01.
type Date int32

// Weekday numbering: 0 = Sunday ... 6 = Saturday.
type Weekday int

const (
	Sunday Weekday = iota
	Monday
	Tuesday
	Wednesday
	Thursday
	Friday
	Saturday
)

const (
	minYear = 1
	maxYear = 9999
)

// IsLeap reports whether y is a Gregorian leap year.
func IsLeap(y int) bool { return y%4 == 0 && (y%100 != 0 || y%400 == 0) }

// DaysInMonth returns the number of days in month m (1-12) of year y.
func DaysInMonth(y, m int) int {
	switch m {
	case 1, 3, 5, 7, 8, 10, 12:
		return 31
	case 4, 6, 9, 11:
		return 30
	default:
		if IsLeap(y) {
			return 29
		}
		return 28
	}
}

// DaysInYear returns 365 or 366.
func DaysInYear(y int) int {
	if IsLeap(y) {
		return 366
	}
	return 365
}

func floorDiv(a, b int) int {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

// New builds a validated Date.
func New(y, m, d int) (Date, error) {
	if y < minYear || y > maxYear {
		return 0, fmt.Errorf("date: year %d out of range [%d,%d]", y, minYear, maxYear)
	}
	if m < 1 || m > 12 {
		return 0, fmt.Errorf("date: month %d out of range", m)
	}
	if d < 1 || d > DaysInMonth(y, m) {
		return 0, fmt.Errorf("date: day %d invalid for %04d-%02d", d, y, m)
	}
	return fromCivil(y, m, d), nil
}

// MustNew is New that panics; intended for tests and constants only.
func MustNew(y, m, d int) Date {
	dt, err := New(y, m, d)
	if err != nil {
		panic(err)
	}
	return dt
}

// days_from_civil (Hinnant).
func fromCivil(y, m, d int) Date {
	if m <= 2 {
		y--
	}
	era := floorDiv(y, 400)
	yoe := y - era*400
	mp := m + 9
	if m > 2 {
		mp = m - 3
	}
	doy := (153*mp+2)/5 + d - 1
	doe := yoe*365 + yoe/4 - yoe/100 + doy
	return Date(era*146097 + doe - 719468)
}

// YMD returns the civil year, month and day.
func (d Date) YMD() (y, m, day int) {
	z := int(d) + 719468
	era := floorDiv(z, 146097)
	doe := z - era*146097
	yoe := (doe - doe/1460 + doe/36524 - doe/146096) / 365
	y = yoe + era*400
	doy := doe - (365*yoe + yoe/4 - yoe/100)
	mp := (5*doy + 2) / 153
	day = doy - (153*mp+2)/5 + 1
	if mp < 10 {
		m = mp + 3
	} else {
		m = mp - 9
	}
	if m <= 2 {
		y++
	}
	return
}

// Year returns the civil year.
func (d Date) Year() int { y, _, _ := d.YMD(); return y }

// Weekday returns the day of week. 1970-01-01 was a Thursday.
func (d Date) Weekday() Weekday {
	w := (int(d) + 4) % 7
	if w < 0 {
		w += 7
	}
	return Weekday(w)
}

// AddDays returns d shifted by n calendar days.
func (d Date) AddDays(n int) Date { return d + Date(n) }

// Sub returns the number of calendar days d - o.
func (d Date) Sub(o Date) int { return int(d) - int(o) }

// Before / After comparisons.
func (d Date) Before(o Date) bool { return d < o }
func (d Date) After(o Date) bool  { return d > o }

// IsEndOfMonth reports whether d is the last day of its month.
func (d Date) IsEndOfMonth() bool {
	y, m, day := d.YMD()
	return day == DaysInMonth(y, m)
}

// AddMonths shifts d by n months. The day-of-month is clamped to the length of
// the target month. If eom is true and d is the last day of its month, the
// result is the last day of the target month (the "end-of-month rule").
func (d Date) AddMonths(n int, eom bool) Date {
	y, m, day := d.YMD()
	total := y*12 + (m - 1) + n
	ny := floorDiv(total, 12)
	nm := total - ny*12 + 1
	dim := DaysInMonth(ny, nm)
	nd := day
	if eom && day == DaysInMonth(y, m) {
		nd = dim
	} else if nd > dim {
		nd = dim
	}
	return fromCivil(ny, nm, nd)
}

// String formats as YYYY-MM-DD.
func (d Date) String() string {
	y, m, day := d.YMD()
	return fmt.Sprintf("%04d-%02d-%02d", y, m, day)
}

// Parse reads YYYY-MM-DD.
func Parse(s string) (Date, error) {
	parts := strings.Split(s, "-")
	if len(parts) != 3 || len(parts[0]) != 4 || len(parts[1]) != 2 || len(parts[2]) != 2 {
		return 0, fmt.Errorf("date: %q is not YYYY-MM-DD", s)
	}
	y, e1 := strconv.Atoi(parts[0])
	m, e2 := strconv.Atoi(parts[1])
	d, e3 := strconv.Atoi(parts[2])
	if e1 != nil || e2 != nil || e3 != nil {
		return 0, fmt.Errorf("date: %q is not YYYY-MM-DD", s)
	}
	return New(y, m, d)
}

// MarshalJSON encodes as "YYYY-MM-DD".
func (d Date) MarshalJSON() ([]byte, error) { return []byte(`"` + d.String() + `"`), nil }

// UnmarshalJSON decodes "YYYY-MM-DD".
func (d *Date) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	v, err := Parse(s)
	if err != nil {
		return err
	}
	*d = v
	return nil
}
