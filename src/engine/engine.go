// Package engine is the request/response layer: it routes a pricing Request to
// the right bond routine and prices batches on a deterministic worker pool.
package engine

import (
	"fmt"
	"sync"
	"time"

	"yubi-bond/src/bond"
	"yubi-bond/src/curve"
	"yubi-bond/src/date"
)

// CurveSpec is a zero curve supplied with a request.
type CurveSpec struct {
	Interpolation string        `json:"interpolation"` // "linear" (default) | "loglinear"
	Points        []curve.Point `json:"points"`
}

// Request prices one bond. Exactly one pricing mode must be selected:
//
//	yield                          -> prices + risk
//	clean_price | dirty_price      -> solves yield, prices + risk
//	curve [+ z_spread]             -> prices on curve (z_spread defaults to 0)
//	curve + clean_price|dirty_price-> solves the z-spread
type Request struct {
	Bond           bond.TermSheet `json:"bond"`
	TradeDate      *date.Date     `json:"trade_date,omitempty"`
	SettlementDate *date.Date     `json:"settlement_date,omitempty"`
	Yield          *float64       `json:"yield,omitempty"`
	CleanPrice     *float64       `json:"clean_price,omitempty"`
	DirtyPrice     *float64       `json:"dirty_price,omitempty"`
	Curve          *CurveSpec     `json:"curve,omitempty"`
	ZSpread        *float64       `json:"z_spread,omitempty"`
}

// Result is the output for one Request, in input order.
type Result struct {
	Index     int                  `json:"index"`
	ID        string               `json:"id"`
	Mode      string               `json:"mode,omitempty"`
	Error     string               `json:"error,omitempty"`
	ErrorCode string               `json:"error_code,omitempty"`
	Valuation *bond.Valuation      `json:"valuation,omitempty"`
	Curve     *bond.CurveValuation `json:"curve_valuation,omitempty"`
}

func fail(idx int, id string, err error) Result {
	return Result{Index: idx, ID: id, Error: err.Error(), ErrorCode: bond.Code(err)}
}

// PriceOne prices a single request. It never panics: any internal panic is
// converted to an "internal" error result.
func PriceOne(idx int, r Request) (res Result) {
	defer func() {
		if rec := recover(); rec != nil {
			res = Result{Index: idx, ID: r.Bond.ID, Error: fmt.Sprintf("internal error: %v", rec), ErrorCode: "internal"}
		}
	}()
	b, err := bond.Compile(r.Bond)
	if err != nil {
		return fail(idx, r.Bond.ID, err)
	}
	var settle date.Date
	switch {
	case r.SettlementDate != nil:
		settle = *r.SettlementDate
	case r.TradeDate != nil:
		settle = b.SettlementFromTrade(*r.TradeDate)
	default:
		return fail(idx, r.Bond.ID, fmt.Errorf("%w: one of settlement_date or trade_date is required", bond.ErrInvalidInput))
	}

	prices := 0
	if r.CleanPrice != nil {
		prices++
	}
	if r.DirtyPrice != nil {
		prices++
	}
	if prices > 1 {
		return fail(idx, r.Bond.ID, fmt.Errorf("%w: give at most one of clean_price, dirty_price", bond.ErrInvalidInput))
	}

	out := Result{Index: idx, ID: r.Bond.ID}
	if r.Curve != nil {
		if r.Yield != nil {
			return fail(idx, r.Bond.ID, fmt.Errorf("%w: yield cannot be combined with a curve", bond.ErrInvalidInput))
		}
		if prices > 0 && r.ZSpread != nil {
			return fail(idx, r.Bond.ID, fmt.Errorf("%w: z_spread cannot be combined with a price (it is solved)", bond.ErrInvalidInput))
		}
		c, err := curve.New(r.Curve.Points, curve.Interp(r.Curve.Interpolation))
		if err != nil {
			return fail(idx, r.Bond.ID, fmt.Errorf("%w: %v", bond.ErrInvalidInput, err))
		}
		var cv bond.CurveValuation
		switch {
		case r.CleanPrice != nil:
			out.Mode = "curve_zspread_from_clean"
			acc, e2 := b.AccruedAt(settle)
			if e2 != nil {
				return fail(idx, r.Bond.ID, e2)
			}
			cv, err = b.ZSpreadFromDirty(settle, c, *r.CleanPrice+acc)
		case r.DirtyPrice != nil:
			out.Mode = "curve_zspread_from_dirty"
			cv, err = b.ZSpreadFromDirty(settle, c, *r.DirtyPrice)
		default:
			out.Mode = "curve_price"
			z := 0.0
			if r.ZSpread != nil {
				z = *r.ZSpread
			}
			cv, err = b.OnCurve(settle, c, z)
		}
		if err != nil {
			return fail(idx, r.Bond.ID, err)
		}
		out.Curve = &cv
		return out
	}

	if r.ZSpread != nil {
		return fail(idx, r.Bond.ID, fmt.Errorf("%w: z_spread requires a curve", bond.ErrInvalidInput))
	}
	var v bond.Valuation
	switch {
	case r.Yield != nil && prices == 0:
		out.Mode = "yield_to_price"
		v, err = b.FromYield(settle, *r.Yield)
	case r.Yield == nil && r.CleanPrice != nil:
		out.Mode = "clean_price_to_yield"
		v, err = b.FromClean(settle, *r.CleanPrice)
	case r.Yield == nil && r.DirtyPrice != nil:
		out.Mode = "dirty_price_to_yield"
		v, err = b.FromDirty(settle, *r.DirtyPrice)
	default:
		return fail(idx, r.Bond.ID, fmt.Errorf("%w: select exactly one of yield, clean_price, dirty_price, or a curve", bond.ErrInvalidInput))
	}
	if err != nil {
		return fail(idx, r.Bond.ID, err)
	}
	out.Valuation = &v
	return out
}

// PriceBatch prices all requests using `workers` goroutines. Each request is
// priced entirely by one goroutine in a fixed order of operations, and results
// are written to their own slot, so the output is byte-identical for any
// worker count or scheduling.
func PriceBatch(reqs []Request, workers int) []Result {
	res, _ := PriceBatchTimed(reqs, workers, false)
	return res
}

// PriceBatchTimed also returns per-request latencies when timing is true.
func PriceBatchTimed(reqs []Request, workers int, timing bool) ([]Result, []time.Duration) {
	if workers < 1 {
		workers = 1
	}
	out := make([]Result, len(reqs))
	var lat []time.Duration
	if timing {
		lat = make([]time.Duration, len(reqs))
	}
	idx := make(chan int, 1024)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range idx {
				if timing {
					t0 := time.Now()
					out[i] = PriceOne(i, reqs[i])
					lat[i] = time.Since(t0)
				} else {
					out[i] = PriceOne(i, reqs[i])
				}
			}
		}()
	}
	for i := range reqs {
		idx <- i
	}
	close(idx)
	wg.Wait()
	return out, lat
}
