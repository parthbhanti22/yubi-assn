# Yubi Challenge: Problem 1, High-Precision Bond Pricing Engine

Deterministic bond pricing in Go (standard library only). Term sheet → cash-flow schedule →
price / yield / accrued / risk, or pricing off a zero curve with z-spread.

## Run it (one command)

```bash
make run        # builds the container, prices sample bonds, benchmarks a seeded workload
```

Outputs land in `./out/`: `results.json` (sample bonds) and `BENCHMARKS.md` (environment + numbers).
Other targets: `make test` (vet + all tests), `make docker-test` (same, inside the pinned Go image),
`make bench`, `make verify` (fresh-clone check of the submission rules), `make xcheck` (optional QuantLib comparison).

## Architecture

```
            JSON requests (term sheet + trade date + yield | price | curve)
                                  │
                       ┌──────────▼──────────┐
                       │   src/engine        │  routing, typed errors, worker pool
                       └──────────┬──────────┘  (results written to their own slot ⇒ deterministic)
                                  │
                       ┌──────────▼──────────┐
                       │   src/bond          │  Compile(term sheet) → immutable Bond
                       │                     │  FromYield / FromClean / FromDirty / OnCurve / ZSpread…
                       └─┬────────┬───────┬──┘
          ┌──────────────┘        │       └───────────────┐
 ┌────────▼───────┐     ┌─────────▼────────┐     ┌────────▼───────┐
 │ src/schedule   │     │ src/daycount     │     │ src/solver     │
 │ stubs, EOM,    │     │ 30/360US, 30E,   │     │ Newton +       │
 │ BDC adjust     │     │ ACT/360, ACT/365F│     │ bisection      │
 └────────┬───────┘     │ ACT/ACT ISDA/ICMA│     │ safeguard      │
 ┌────────▼───────┐     └──────────────────┘     └────────────────┘
 │ src/calendar   │     src/date (integer day numbers)   src/curve (zero curve, interpolation)
 └────────────────┘     src/gen (seeded workload)        src/bench (throughput, percentiles)
```

## Execution flow for one request

1. Parse JSON; dates are validated calendar dates.
2. `bond.Compile`: validate the term sheet, build the schedule (backward from maturity, or forward
   from a first-coupon date), adjust pay dates, compute each coupon with the day-count convention.
3. Settlement = `settlement_date`, or `trade_date` + `settlement_lag` business days.
4. Locate the settlement date in the schedule; accrued = coupon × elapsed fraction.
5. Price from yield, or solve yield from a price (safeguarded Newton), or discount on the curve.
6. Return clean/dirty/accrued, yield, Macaulay & modified duration, convexity, DV01, elasticity.

## Request format

```json
{
  "bond": {"id": "X", "face": 100, "coupon_rate": 0.05, "frequency": 2,
           "issue_date": "2023-01-15", "maturity_date": "2033-01-15",
           "day_count": "30/360US", "business_day_convention": "following",
           "end_of_month": false, "settlement_lag": 1, "holidays": ["2026-12-25"],
           "yield_time": "period", "final_period_yield": "simple"},
  "trade_date": "2026-12-04",
  "yield": 0.041
}
```

Pricing mode, exactly one of: `yield`, `clean_price`, `dirty_price`, `curve` (+ optional `z_spread`),
or `curve` + a price (solves the z-spread). Day counts: `30/360US`, `30E/360`, `ACT/360`, `ACT/365F`,
`ACT/ACT-ISDA`, `ACT/ACT-ICMA`. Frequencies: 0 (zero coupon), 1, 2, 4, 12.
Business-day conventions: `none`, `following`, `modified_following`, `preceding`.
See `examples/sample_requests.json`.

CLI: `bondpricer price -in req.json -out res.json -workers 8`, `bondpricer gen -n 1000 -seed 1`,
`bondpricer bench -n 50000 -workers 1,2,4,8`.

## Conventions and assumptions (details and rationale in DECISIONS.md)

- Yield is periodically compounded at the coupon frequency (street convention); zero-coupon bonds use
  `compounding_frequency` (default 1) and the bond's day count for time.
- **Accrued interest** = face × rate × YearFraction(period start, settlement).
- **`yield_time`**: `"period"` (default; exponent steps by one per coupon period, street/ICMA/Excel style) or
  `"year_fraction"` (QuantLib style: exponent = frequency × Σ day-count year fractions). Identical for
  30/360, 30E/360 and ACT/ACT-ICMA; different for ACT/360, ACT/365F and ACT/ACT-ISDA.
- **`final_period_yield`**: `"simple"` (default; with one cash flow left, simple-interest discounting as in
  Excel PRICE) or `"compound"` (QuantLib style).
- **"Price elasticity" = (dP/P)/(dy/y) = −ModifiedDuration × y** (price sensitivity to yield).
- Yield pricing accrues on unadjusted schedule dates; curve pricing discounts on business-day-adjusted
  pay dates (ACT/365F).
- End-of-month = calendar month end (ISDA/ICMA). A short first stub is kept even if it collapses after
  business-day adjustment; use `first_coupon_date` to control the first coupon.
- ACT/ACT-ICMA with a long stub period is rejected with a typed error rather than priced approximately.
- Money is float64 with a fixed evaluation order; `tests/` compares against a 256-bit reference.

## Independent cross-check against QuantLib (optional, `make xcheck`)

`scripts/xcheck/compare_quantlib.py` compares the engine with QuantLib 1.44 (`pip install QuantLib`):

| Area | Comparison | Result |
|---|---|---|
| Day counts | 5 conventions × 20,000 random date pairs (month ends, leap years) | identical (max diff 1.1e-16) |
| Schedules | 5,000 random term sheets (EOM, stubs, 4 business-day conventions) | 4,968 identical; 32 are QuantLib's last-business-day EOM and stub-merging variants (classified, 0 unexplained) |
| Curves | 500 random curves × 25 times, linear-zero and log-linear-DF | max DF diff 4.4e-16 |
| Pricing | 6 conventions × 1,500 bonds: clean price, accrued, modified duration, convexity | within 6e-11 with `yield_time=year_fraction`, `final_period_yield=compound`; with default options the differences are the documented convention choices above |

The run also found and fixed one genuine bug (ACT/ACT-ISDA accrued interest); see NOTES_AI_BUGS.md.

## Errors

Every failure is a typed error (`invalid_term_sheet`, `invalid_settlement`, `invalid_input`,
`infeasible_price`, `no_convergence`) returned per request. The engine does not panic on bad input.
