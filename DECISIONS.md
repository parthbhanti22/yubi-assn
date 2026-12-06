# Design decisions

1. **Standard library only.** No third-party modules, so there is no dependency to pin or drift;
   `go.mod` pins the language version and the Dockerfile pins the Go toolchain image.
2. **float64 for pricing, integers for dates.** Dates are day numbers (no time zones). Prices use
   float64 in a fixed evaluation order with explicit `float64()` casts to prevent fused multiply-add on
   some architectures. A test compares prices against a 256-bit `math/big` reference (tolerance 5e-14
   relative). Trade-off: decimal arithmetic would be exact for cash amounts but slower and unnecessary for
   discounting, which is irrational-valued anyway.
3. **Solver: safeguarded Newton, not Brent.** Price is monotone and convex in yield, so Newton with a
   bisection fallback inside a verified bracket is fast and guaranteed to converge. Analytic derivatives
   are available, which is why Brent's derivative-free machinery was not needed.
4. **Accrued interest = face × rate × YearFraction(period start, settlement)**, the definition used by
   the conventions themselves. It is not a pro-rata share of the coupon: the two differ under ACT/ACT-ISDA
   when a period straddles a leap year (found by the QuantLib cross-check; see NOTES_AI_BUGS.md).
5. **Discount exponents (`yield_time`).** Default `period` (street / ICMA / Excel style): the exponent steps
   by one per coupon period and the current period contributes w = 1 − Days(S,settle)/Days(S,E), the
   complement of the accrued fraction. `year_fraction` (QuantLib style) uses f × Σ day-count year fractions.
   They are identical for 30/360, 30E/360 and ACT/ACT-ICMA; they differ for ACT/360, ACT/365F and
   ACT/ACT-ISDA (for annual ACT/360 each period is 365/360 under year_fraction: up to ~2 per 100 on a
   30-year bond). In the first period, `year_fraction` also uses the complement of the accrued part, which
   matters for 30/360 US around the 31st where day counts are not additive.
   **Final coupon period (`final_period_yield`):** default `simple` (money-market convention, as Excel PRICE
   and common street practice); `compound` matches QuantLib. Differences up to ~0.2 per 100 at high yields
   on annual bonds, tiny otherwise.
6. **Curve pricing** uses continuously compounded zero rates, ACT/365F year fractions from settlement to
   business-day-adjusted pay dates, flat extrapolation, and cash flows with pay date ≤ settlement skipped.
7. **Long stubs + ACT/ACT-ICMA rejected** (needs quasi-coupon splitting). Other conventions support them.
8. **Generated workload only emits valid requests**, so any error in a benchmark run is a real bug and
   fails the run.
9. **Determinism by construction:** each request is priced start-to-finish by one goroutine and written to
   its own output slot; there is no shared mutable state and no floating-point reduction across workers.
10. **Schedule conventions that differ from QuantLib (deliberate).** End-of-month means the calendar month
    end (ISDA/ICMA), not QuantLib's "last business day of the month". A short first stub is kept even if it
    collapses onto the issue date after business-day adjustment; supply `first_coupon_date` to control the
    first coupon explicitly.
