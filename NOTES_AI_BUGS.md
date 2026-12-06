# AI bug log (not part of the submission; raw material for SUBMISSION.md section 8)

Tool: Claude (Anthropic) in claude.ai wrote this codebase in a single chat session. Antigravity was NOT used
for the code in this repo. If you use any other tool later, add it to the audit log.

## Real defects and wrong assumptions found while building

1. **Long first stub + ACT/ACT-ICMA slipped through validation (real bug, caught by a test).**
   `schedule.backward` merged a short first stub into the next period and set the merged period's ICMA
   reference period to the merged span itself. The bond layer's guard ("reject long stubs under ICMA")
   checks `End > RefEnd`, which was therefore never true, so an unsupported case compiled and would have
   produced coupons of the wrong size (days / (freq × the long period's days) ≈ 0.5 instead of ≈ 0.86).
   Diagnosis: `TestEdge_MalformedTermSheetsReturnTypedErrors` expected a typed error and got nil.
   Fix: keep the *first stub's* notional regular period as the reference so `End > RefEnd` flags it.

2. **Wrong test expectation about ACT/ACT-ISDA (assumption error).**
   I asserted that 2019-03-15 → 2024-03-15 equals exactly 5.0. ISDA splits by calendar year, not
   anniversaries, so the correct value is 292/365 + 4 + 74/366 ≈ 5.00219. The code was right; the test was
   wrong. Fixed the test with a hand-derived value.

3. **Design smell removed before it shipped.** A first draft of `engine.PriceOne` called
   `FromClean(settle, 0)` just to reach accrued interest, discarding the result. Replaced with a proper
   `Bond.AccruedAt`.

4. **Cosmetic:** demo output printed the error code twice (`invalid_term_sheet: invalid_term_sheet: ...`).

5. **ACT/ACT-ISDA accrued interest was wrong (real bug, missed by my own tests, caught by QuantLib).**
   I computed accrued as `coupon × (days elapsed / days in period)`. Under ACT/ACT-ISDA a period that
   straddles a leap-year boundary has a year fraction that is not proportional to days (e.g. an annual
   period 2023-07-15..2024-07-15 has YF = 170/365 + 196/366 ≈ 1.0013), so accrued was off by up to 0.0065
   per 100. My tests had only checked internal consistency (clean + accrued = dirty), which a wrong accrued
   still satisfies. Diagnosis: `scripts/xcheck/compare_quantlib.py` showed accrued matching to 1e-14 for every
   convention except ACT/ACT-ISDA. Fix: accrued = face × rate × YearFraction(period start, settlement);
   added a hand-derived regression test and mutation-checked it.

6. **Hidden convention difference vs the reference (design finding, not a crash).** The first pricing
   cross-check disagreed with QuantLib by up to 2 per 100 for ACT/360 and ACT/365F, and by up to 0.2 in the
   final coupon period. Diagnosis: (a) QuantLib's yield pricing compounds over f × year-fraction time, I step
   whole coupon periods; (b) I discount the last period with simple interest, QuantLib compounds. Both are
   legitimate conventions, so I added explicit options (`yield_time`, `final_period_yield`) and documented them
   instead of silently picking one. A third finding came from the same run: my first attempt at the
   `year_fraction` first-period exponent (YF from settlement to the next coupon) was off by up to 0.03 for
   30/360 US because that day count is not additive around the 31st; using the complement of the accrued
   part fixed it.

7. **My own cross-check classifier mis-bucketed mismatches** (an off-by-one on QuantLib cash-flow indices
   put every settlement in the wrong "final period" bucket, which first made the final-period difference
   look like a general pricing bug). Found by inspecting the worst cases instead of trusting the summary.

## Cross-check of the test suite itself

Seven deliberate bugs were injected into a scratch copy and all were caught: settlement-on-coupon-date period
selection, dropped 30/360US D2 rule, wrong convexity formula, modified-following ignoring the month
boundary, ACT/ACT-ISDA using 365 for every year, a disabled end-of-month rule, and pro-rata accrued interest.
