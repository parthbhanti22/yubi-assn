# Problem 1 – High-Precision Bond Pricing Engine

**Candidate Name:** Parth Bhanti
**Institution & Roll Identifier:** VIT Bhopal | 23BCE11758
**GitHub Repository Link:** https://github.com/parthbhanti22/yubi-assn
**Target Commit Hash:** 8783bf2d617fcf020ab3bcc5c79056828a7ee057

## 1. Problem Definition
A deterministic, high-throughput engine that turns a term sheet (coupon, frequency, day-count, business-day rules, calendar, stubs) into a cash-flow schedule and prices it from a yield, a quoted price, or a zero curve, with risk measures. The brief's "price elasticity of demand" is ambiguous; I implement price elasticity with respect to yield, (dP/P)/(dy/y) = −ModifiedDuration·y, and state that assumption here.

## 2. Solution Approach
1. User submits JSON: term sheet, trade date, and exactly one of yield, clean price, dirty price, or curve (+ optional z-spread).
2. Engine compiles the schedule, applies T+n settlement, locates the settlement date inside a coupon period.
3. Returns clean/dirty/accrued, yield, Macaulay/modified duration, convexity, DV01, elasticity (or z-spread and spread DV01).
4. Batches run on a worker pool; a bad request yields a typed error result, never a failed batch.

Trade-offs: float64 with fixed evaluation order plus a 256-bit reference test (vs. decimal arithmetic: faster, simpler, parity proven in tests); standard library only (no dependency drift); yield pricing uses unadjusted scheduled dates (street convention) while curve pricing uses adjusted pay dates; ACT/ACT-ICMA long stubs are rejected rather than priced approximately; discounting offers two documented conventions (`yield_time`: street period-stepping by default, or QuantLib-style year fractions) and the final coupon period is simple-interest by default (`final_period_yield`).

## 3. User Interface Design
CLI with JSON in/out: `bondpricer price|gen|bench|demo`. `make run` prices the sample file and benchmarks a seeded workload.

## 4. System Architecture & Technical Approach
Dirty price P(y) = Σ CFⱼ·(1+y/f)^−(w+j), where w = 1 − Days(S,settle)/Days(S,E) in the bond's day-count; accrued = face·rate·YearFraction(S,settle). With one cash flow left, simple-interest discounting P = CF/(1+w·y/f) (as in Excel PRICE). Duration, convexity and DV01 are analytic derivatives of P. Yield solve: Newton with bisection safeguard inside an expanding bracket, so convergence is guaranteed for continuous monotone P. Curves: zero rates (continuous), linear or log-linear interpolation, flat extrapolation; z-spread solved the same way.
Dates are integer day numbers (no time zones); the compiled Bond is immutable, so workers share nothing mutable.

## 5. Invariants, Concurrency & Edge Conditions
Tested in `tests/` (names mirror these):
- yield→price→yield within 1e-10 over 2000 random bonds, all six conventions
- par: coupon = yield on a coupon date gives exactly face
- zero-coupon closed form; clean + accrued = dirty; accrued = 0 on coupon dates
- price strictly decreasing, convexity > 0; analytic risk = finite differences
- float64 price vs 256-bit big.Float reference ≤ 5e-14 relative
- output byte-identical for 1–64 workers and 100 repeated runs
- edges: settlement on/after maturity, one day before maturity, negative/zero yield, 100-year bond, holidays, stubs, EOM, 20,000 randomly corrupted term sheets (no panics, typed errors)
- cross-checked against QuantLib 1.44 (`scripts/xcheck`): day counts identical over 100,000 comparisons; schedules identical on 4,968 of 5,000 random term sheets (the rest are QuantLib's last-business-day EOM and stub-merging variants); price, accrued, duration, convexity within 6e-11 across all six conventions with QuantLib-equivalent options; curve discount factors within 5e-16. This exposed an ACT/ACT-ISDA accrued-interest bug in my first version.
- I mutation-tested the suite: seven injected bugs were all caught.

## 6. Empirical Benchmarks & Performance Metrics
### Environment

- CPU: Intel(R) Core(TM) i3-1005G1 CPU @ 1.20GHz
- Logical CPUs: 4, GOMAXPROCS: 4
- Go: go1.22.10 on linux/amd64

### Workload

- 50000 generated requests, seed 42 (SplitMix64, reproducible), generation took 0.69s (not included below)
- Mix: ~70% yield->price, ~15% clean price->yield, ~15% curve + z-spread; coupon frequencies 0/1/2/4/12; all six day-count conventions; random calendars and business-day conventions; maturities 1-41y
- Timing includes schedule generation, pricing and risk for every bond (nothing is cached between bonds)

### Results

| Workers | Wall time (s) | Bonds/sec | p50 | p95 | p99 | Alloc MB / 1k bonds | Errors |
|---|---|---|---|---|---|---|---|
| 1 | 1.380 | 36240 | 10.9µs | 89.9µs | 231.1µs | 5.20 | 0 |
| 2 | 1.424 | 35119 | 11.3µs | 95.5µs | 397.3µs | 5.20 | 0 |
| 4 | 0.815 | 61374 | 11.3µs | 101.2µs | 512.6µs | 5.20 | 0 |
| 8 | 0.617 | 81015 | 11.8µs | 129.1µs | 701.901µs | 5.20 | 0 |

Latency percentiles are per-bond wall-clock inside the worker (they include scheduling noise at higher worker counts).

### Determinism

Output is byte-identical across all worker counts (SHA-256 `c6c4d05cdf4f9c84576e229f78e250ac11ba94940e4a49ac937acd1624230557`).

## 7. Trade-Off Analysis & Scalability Limits
CPU profile (1 core, 10k bonds): `math.Pow` ≈30%, schedule regeneration ≈24%, allocation ≈17%. At 10× scale: (a) cache compiled Bonds by term-sheet hash, since many requests share terms; (b) replace per-term `Pow` with one log and cumulative multiplication; (c) pool slices to cut allocation; (d) shard batches across processes, which is safe because requests are independent and results are indexed. Trade-off accepted: no caching today keeps the engine stateless and trivially deterministic.

## 8. AI Assistance Audit Log
**Tools used:** Claude (Anthropic) via claude. No other AI coding tools were used for repository code.

**Defects, convention gaps, and assumptions caught during review and testing:**
- **ACT/ACT-ICMA long first stub validation bypass:** `schedule.backward` merged a short first stub into the next period and set the ICMA reference period to the merged span itself. Because the bond-layer guard checked whether `End` exceeded `RefEnd`, long stubs silently passed validation and would have produced mis-scaled coupons (~0.5 instead of ~0.86). Caught when `TestEdge_MalformedTermSheetsReturnTypedErrors` returned `nil` instead of a typed error; fixed by retaining the first stub's notional regular period as the reference.
- **ACT/ACT-ISDA accrued interest bug:** The first draft calculated accrued interest pro-rata (`coupon × days elapsed / days in period`), which breaks across leap-year boundaries where ISDA splits year fractions by calendar year (off by up to 0.0065 per 100). Internal consistency checks (`clean + accrued = dirty`) missed this; cross-checking against QuantLib (`scripts/xcheck/compare_quantlib.py`) exposed it when every other convention matched to `1e-14`. Fixed to `face × rate × YearFraction(period start, settlement)` and covered with a hand-derived regression test.
- **Convention divergences vs. QuantLib and 30/360 US non-additivity:** Cross-checks surfaced pricing differences of up to 2 per 100 on ACT/360 and ACT/365F (QuantLib compounds over `f × year-fraction`, whereas the engine steps whole coupon periods) and up to 0.2 in the final coupon period (simple vs. compound discounting). Rather than silently choosing one, both were exposed as explicit `yield_time` and `final_period_yield` options. The same run caught a 0.03 error in the `year_fraction` first-period exponent for 30/360 US around the 31st due to day-count non-additivity; fixed by computing the complement of the accrued fraction.
- **Test and tooling errors:** A hand-written ACT/ACT-ISDA test wrongly asserted that 2019-03-15 to 2024-03-15 equals `5.0` instead of `292/365 + 4 + 74/366 ≈ 5.00219` (fixed with a hand-derived value). Separately, an off-by-one bug in the cross-check classifier mis-bucketed QuantLib cash-flow indices, initially making final-period convention differences look like general pricing bugs until worst-case outliers were inspected directly.
- **Pre-ship cleanup:** Replaced a throwaway `FromClean(settle, 0)` call in `engine.PriceOne` with a dedicated `Bond.AccruedAt` method, and removed duplicate error code prefixes in demo output (`invalid_term_sheet: invalid_term_sheet: ...`).

**Test-suite verification:** To ensure the suite caught real defects rather than rubber-stamping AI assumptions, I injected seven deliberate bugs into a scratch copy (settlement-on-coupon-date period selection, dropped 30/360 US D2 rule, wrong convexity formula, modified-following ignoring month boundaries, ACT/ACT-ISDA hardcoding 365, disabled EOM rule, and pro-rata accrued interest). All seven were caught.
