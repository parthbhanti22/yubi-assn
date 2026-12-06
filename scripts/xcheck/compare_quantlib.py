#!/usr/bin/env python3
"""Cross-check the Go engine against QuantLib (pip install QuantLib).

  go build -o /tmp/xcheck ./scripts/xcheck && go build -o /tmp/bondpricer ./src/cmd/bondpricer
  python3 scripts/xcheck/compare_quantlib.py

Sections: day-count year fractions, schedules (EOM / stubs / business-day adjustment),
bond pricing + risk (yield -> clean price, accrued, modified duration, convexity).
"""
import json, math, random, subprocess, sys
import QuantLib as ql

XCHECK = "/tmp/xcheck"
PRICER = "/tmp/bondpricer"
rnd = random.Random(20261206)


def qd(d):  # "YYYY-MM-DD" -> ql.Date
    y, m, dd = map(int, d.split("-"))
    return ql.Date(dd, m, y)


def sd(d):  # ql.Date -> str
    return f"{d.year():04d}-{d.month():02d}-{d.dayOfMonth():02d}"


def run(cmd, payload):
    p = subprocess.run(cmd, input=json.dumps(payload), capture_output=True, text=True)
    if p.returncode != 0:
        sys.exit(p.stderr)
    return json.loads(p.stdout)


def rand_date(y0=1995, y1=2045):
    return sd(ql.Date(rnd.randint(1, 28), rnd.randint(1, 12), rnd.randint(y0, y1)))


# ------------------------------------------------------------------ day counts
QL_DC = {
    "30/360US": lambda: ql.Thirty360(ql.Thirty360.BondBasis),
    "30E/360": lambda: ql.Thirty360(ql.Thirty360.European),
    "ACT/360": lambda: ql.Actual360(),
    "ACT/365F": lambda: ql.Actual365Fixed(),
    "ACT/ACT-ISDA": lambda: ql.ActualActual(ql.ActualActual.ISDA),
}


def check_daycount(n=20000):
    pairs = []
    for _ in range(n):
        a = qd(rand_date())
        # include month-end / Feb / 31st stress by occasionally snapping to month end
        if rnd.random() < 0.4:
            a = ql.Date.endOfMonth(a)
        b = a + rnd.randint(0, 6000)
        if rnd.random() < 0.4:
            b = ql.Date.endOfMonth(b)
        for conv in QL_DC:
            pairs.append({"conv": conv, "start": sd(a), "end": sd(b)})
    got = run([XCHECK, "daycount"], pairs)
    worst = {c: 0.0 for c in QL_DC}
    bad = {c: 0 for c in QL_DC}
    for p, g in zip(pairs, got):
        want = QL_DC[p["conv"]]().yearFraction(qd(p["start"]), qd(p["end"]))
        err = abs(g - want)
        worst[p["conv"]] = max(worst[p["conv"]], err)
        if err > 1e-12:
            bad[p["conv"]] += 1
            if bad[p["conv"]] <= 2:
                print("   mismatch", p, "go=", g, "ql=", want)
    print("DAY COUNTS (%d pairs per convention, vs QuantLib)" % n)
    for c in QL_DC:
        print(f"  {c:14s} worst abs diff {worst[c]:.2e}   mismatches {bad[c]}")
    return sum(bad.values()) == 0


# ------------------------------------------------------------------ schedules
BDCS = {
    "following": ql.Following,
    "modified_following": ql.ModifiedFollowing,
    "preceding": ql.Preceding,
    "none": ql.Unadjusted,
}


def rand_termsheet(i):
    f = rnd.choice([1, 2, 4, 12])
    issue = qd(rand_date(2000, 2030))
    if rnd.random() < 0.3:
        issue = ql.Date.endOfMonth(issue)
    mat = ql.Date(issue.serialNumber() + rnd.randint(400, 365 * 20))
    if rnd.random() < 0.4:
        mat = ql.Date.endOfMonth(mat)
    return {
        "id": f"X{i}", "face": 100, "coupon_rate": rnd.randint(100, 1000) / 10000.0, "frequency": f,
        "issue_date": sd(issue), "maturity_date": sd(mat), "day_count": "30/360US",
        "business_day_convention": rnd.choice(list(BDCS)), "end_of_month": rnd.random() < 0.5,
    }


def ql_schedule(ts):
    return ql.Schedule(
        qd(ts["issue_date"]), qd(ts["maturity_date"]), ql.Period(12 // ts["frequency"], ql.Months),
        ql.WeekendsOnly(), BDCS[ts["business_day_convention"]], BDCS[ts["business_day_convention"]],
        ql.DateGeneration.Backward, ts["end_of_month"],
    )


def explain(ts, mine, want):
    """Classify a mismatch as a documented convention difference, or None if unexplained."""
    mat = qd(ts["maturity_date"])
    # (1) QuantLib's EOM rule keys off the LAST BUSINESS day of the month; ours (ISDA/ICMA)
    #     keys off the calendar month end.
    if ts["end_of_month"] and ql.WeekendsOnly().isEndOfMonth(mat) and mat != ql.Date.endOfMonth(mat):
        return "EOM variant (QuantLib: last business day of month)"
    # (2) QuantLib drops a short first stub whose end date collapses onto the issue date
    #     after business-day adjustment; we keep it (use first_coupon_date to control this).
    if len(mine) == len(want) + 1 and mine[1:] == want:
        return "short first stub collapses after adjustment (QuantLib merges it)"
    return None


def check_schedules(n=5000):
    tss = [rand_termsheet(i) for i in range(n)]
    got = run([XCHECK, "schedule"], tss)
    exact, explained, unexplained = 0, {}, 0
    for ts, g in zip(tss, got):
        qs = ql_schedule(ts)
        want = [sd(d) for d in qs]  # includes issue date at [0]
        mine = [c["pay_date"] for c in g]
        if mine == want[1:]:
            exact += 1
            continue
        why = explain(ts, mine, want[1:])
        if why:
            explained[why] = explained.get(why, 0) + 1
        else:
            unexplained += 1
            if unexplained <= 3:
                print("   UNEXPLAINED", ts, "\n     go:", mine[:4], "\n     ql:", want[1:5])
    print("SCHEDULES (%d random term sheets: EOM, stubs, 4 business-day conventions, weekends-only)" % n)
    print("  identical to QuantLib: %d" % exact)
    for k, v in explained.items():
        print("  documented convention difference: %d x %s" % (v, k))
    print("  unexplained: %d" % unexplained)
    return unexplained == 0



# ------------------------------------------------------------------ pricing
def ql_bond(ts):
    sched = ql.Schedule(qd(ts["issue_date"]), qd(ts["maturity_date"]), ql.Period(12 // ts["frequency"], ql.Months),
                        ql.NullCalendar(), ql.Unadjusted, ql.Unadjusted, ql.DateGeneration.Backward, False)
    c = ts["day_count"]
    dc = ql.ActualActual(ql.ActualActual.ISMA, sched) if c == "ACT/ACT-ICMA" else QL_DC[c]()
    return ql.FixedRateBond(0, 100.0, sched, [ts["coupon_rate"]], dc, ql.Unadjusted, 100.0, qd(ts["issue_date"])), dc


def check_pricing(n_per_conv=1500, final_period="simple", yield_time="period"):
    convs = list(QL_DC) + ["ACT/ACT-ICMA"]
    reqs, meta = [], []
    for conv in convs:
        for i in range(n_per_conv):
            f = rnd.choice([1, 2, 4, 12])
            issue = ql.Date(15, rnd.randint(1, 12), rnd.randint(2000, 2030))
            years = rnd.randint(1, 30)
            mat = issue + ql.Period(12 * years, ql.Months)
            ts = {"id": f"{conv}-{i}", "face": 100, "coupon_rate": rnd.randint(0, 1200) / 10000.0, "frequency": f,
                  "issue_date": sd(issue), "maturity_date": sd(mat), "day_count": conv, "business_day_convention": "none", "final_period_yield": final_period, "yield_time": yield_time}
            settle = issue + rnd.randint(0, (mat - issue) - 1)
            y = rnd.randint(10, 1400) / 10000.0
            reqs.append({"bond": ts, "settlement_date": sd(settle), "yield": y})
            meta.append((conv, ts, settle, y))
    res = run([PRICER, "price", "-workers", "1"], reqs)
    stats = {}
    for (conv, ts, settle, y), r in zip(meta, res):
        if r.get("error"):
            sys.exit("engine error: " + r["error"])
        v = r["valuation"]
        bnd, dc = ql_bond(ts)
        ql.Settings.instance().evaluationDate = settle
        ir = ql.InterestRate(y, dc, ql.Compounded, {1: ql.Annual, 2: ql.Semiannual, 4: ql.Quarterly, 12: ql.Monthly}[ts["frequency"]])
        qclean = ql.BondFunctions.cleanPrice(bnd, ir, settle)
        qacc = bnd.accruedAmount(settle)
        qmod = ql.BondFunctions.duration(bnd, ir, ql.Duration.Modified, settle)
        qcvx = ql.BondFunctions.convexity(bnd, ir, settle)
        # is the settlement in the final coupon period? (we use simple-interest discounting there)
        in_last = settle >= bnd.cashflows()[-3].date() if len(bnd.cashflows()) >= 3 else True  # [-1] redemption, [-2] last coupon, [-3] previous coupon
        key = (conv, "final period" if in_last else "all other periods")
        st = stats.setdefault(key, {"n": 0, "clean": 0.0, "acc": 0.0, "mod": 0.0, "cvx": 0.0})
        st["n"] += 1
        st["clean"] = max(st["clean"], abs(v["clean_price_per_100"] - qclean))
        st["acc"] = max(st["acc"], abs(v["accrued_interest"] - qacc))
        st["mod"] = max(st["mod"], abs(v["modified_duration"] - qmod))
        st["cvx"] = max(st["cvx"], abs(v["convexity"] - qcvx))
    print("PRICING vs QuantLib FixedRateBond, final_period_yield=%s, yield_time=%s\n  (yield -> clean per 100, accrued, mod. duration, convexity)" % (final_period, yield_time))
    print("  %-13s %-18s %6s %12s %12s %12s %12s" % ("convention", "settlement in", "n", "max|clean|", "max|accrued|", "max|modDur|", "max|convex|"))
    for key in sorted(stats):
        st = stats[key]
        print("  %-13s %-18s %6d %12.2e %12.2e %12.2e %12.2e" % (key[0], key[1], st["n"], st["clean"], st["acc"], st["mod"], st["cvx"]))
    return stats


# ------------------------------------------------------------------ curves
def check_curves(n=500):
    """DF(t) inside the node range: log-linear DF and linear zero-rate interpolation."""
    ref = ql.Date(7, 12, 2026)
    ql.Settings.instance().evaluationDate = ref
    cases, meta = [], []
    for i in range(n):
        days = sorted(rnd.sample(range(30, 365 * 30), rnd.randint(3, 10)))
        rates = [rnd.randint(-50, 700) / 10000.0 for _ in days]
        interp = rnd.choice(["linear", "loglinear"])
        times = [rnd.randint(1, days[-1]) / 365.0 for _ in range(25)]
        cases.append({"interp": interp, "points": [{"tenor": d / 365.0, "rate": r} for d, r in zip(days, rates)], "times": times})
        meta.append((days, rates, interp, times))
    got = run([XCHECK, "curve"], cases)
    worst = 0.0
    for (days, rates, interp, times), g in zip(meta, got):
        dates = [ref] + [ref + d for d in days]
        if interp == "loglinear":
            dfs = [1.0] + [math.exp(-r * d / 365.0) for d, r in zip(days, rates)]
            qc = ql.DiscountCurve(dates, dfs, ql.Actual365Fixed(), ql.NullCalendar())
        else:
            qc = ql.ZeroCurve(dates, [rates[0]] + rates, ql.Actual365Fixed(), ql.NullCalendar())
        for t, v in zip(times, g):
            if t * 365 < days[0] and interp == "linear":
                pass  # before the first node we extrapolate the first rate flat; QuantLib node at t=0 does the same
            want = qc.discount(t)
            worst = max(worst, abs(v - want))
    print("CURVES (%d random curves x 25 times, linear-zero and log-linear-DF) worst abs DF difference vs QuantLib: %.2e" % (n, worst))
    return worst < 1e-12


if __name__ == "__main__":
    ok = check_daycount()
    ok = check_schedules() and ok
    ok = check_curves() and ok
    check_pricing(final_period="simple", yield_time="period")             # engine defaults
    check_pricing(final_period="compound", yield_time="period")
    stats = check_pricing(final_period="compound", yield_time="year_fraction")  # QuantLib-equivalent settings
    worst = max(max(v["clean"], v["acc"], v["mod"], v["cvx"]) for v in stats.values())
    print("\nQuantLib-equivalent settings: worst abs difference across all metrics and conventions = %.2e" % worst)
    ok = ok and worst < 1e-8
    sys.exit(0 if ok else 1)
