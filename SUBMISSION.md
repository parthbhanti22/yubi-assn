# Problem 1 – High-Precision Bond Pricing Engine

**Candidate Name:** Parth Bhanti
**Institution & Roll Identifier:** VIT Bhopal | TODO-ROLL-NUMBER
**GitHub Repository Link:** TODO-REPO-URL
**Target Commit Hash:** TODO-COMMIT-SHA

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
TODO: paste from `out/BENCHMARKS.md` (environment, bonds/sec, p50/p95/p99, scaling by workers). Data: 50,000 seeded synthetic bonds, schedule generation included.

## 7. Trade-Off Analysis & Scalability Limits
CPU profile (1 core, 10k bonds): `math.Pow` ≈30%, schedule regeneration ≈24%, allocation ≈17%. At 10× scale: (a) cache compiled Bonds by term-sheet hash, since many requests share terms; (b) replace per-term `Pow` with one log and cumulative multiplication; (c) pool slices to cut allocation; (d) shard batches across processes, which is safe because requests are independent and results are indexed. Trade-off accepted: no caching today keeps the engine stateless and trivially deterministic.

## 8. AI Assistance Audit Log
TODO: write in my own words from `NOTES_AI_BUGS.md`. List every tool used (Claude in claude.ai wrote the first version of this code; add Antigravity or others only if actually used).
