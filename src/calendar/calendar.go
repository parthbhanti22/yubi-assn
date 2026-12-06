// Package calendar implements holiday calendars and business-day conventions.
package calendar

import (
	"fmt"

	"yubi-bond/src/date"
)

// BDC is a business-day convention.
type BDC string

const (
	None              BDC = "none"
	Following         BDC = "following"
	ModifiedFollowing BDC = "modified_following"
	Preceding         BDC = "preceding"
)

// ParseBDC validates a convention name; empty defaults to Following.
func ParseBDC(s string) (BDC, error) {
	switch BDC(s) {
	case "":
		return Following, nil
	case None, Following, ModifiedFollowing, Preceding:
		return BDC(s), nil
	}
	return "", fmt.Errorf("calendar: unknown business-day convention %q", s)
}

// Calendar treats Saturday and Sunday as non-business days plus an explicit
// holiday set. A nil *Calendar behaves as a weekends-only calendar.
type Calendar struct {
	holidays map[date.Date]struct{}
}

// New builds a calendar from a holiday list.
func New(holidays []date.Date) *Calendar {
	c := &Calendar{holidays: make(map[date.Date]struct{}, len(holidays))}
	for _, h := range holidays {
		c.holidays[h] = struct{}{}
	}
	return c
}

// IsBusinessDay reports whether d is a weekday and not a listed holiday.
func (c *Calendar) IsBusinessDay(d date.Date) bool {
	w := d.Weekday()
	if w == date.Saturday || w == date.Sunday {
		return false
	}
	if c != nil {
		if _, ok := c.holidays[d]; ok {
			return false
		}
	}
	return true
}

func (c *Calendar) roll(d date.Date, step int) date.Date {
	// Bounded loop: a pathological holiday list cannot hang the engine.
	for i := 0; i < 3660 && !c.IsBusinessDay(d); i++ {
		d = d.AddDays(step)
	}
	return d
}

// Adjust moves d to a business day according to the convention.
func (c *Calendar) Adjust(d date.Date, b BDC) date.Date {
	switch b {
	case None:
		return d
	case Following:
		return c.roll(d, 1)
	case Preceding:
		return c.roll(d, -1)
	case ModifiedFollowing:
		f := c.roll(d, 1)
		y1, m1, _ := d.YMD()
		y2, m2, _ := f.YMD()
		if y1 != y2 || m1 != m2 {
			return c.roll(d, -1)
		}
		return f
	}
	return d
}

// AddBusinessDays moves d forward by n business days (n >= 0).
func (c *Calendar) AddBusinessDays(d date.Date, n int) date.Date {
	for n > 0 {
		d = d.AddDays(1)
		if c.IsBusinessDay(d) {
			n--
		}
	}
	return d
}
