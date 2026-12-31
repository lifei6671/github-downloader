"""Evaluate an offline, preregistered P0 or P2 experiment. Never contacts a host."""
import json
import math
import statistics
import sys
from collections import Counter
from datetime import date, datetime, timedelta


def require(ok, message):
    if not ok:
        raise ValueError(message)


def percentile(values, q):
    require(values, "no common successful pairs")
    return sorted(values)[math.ceil(q * len(values)) - 1]


def select(window):
    start = date.fromisoformat(window["start"])
    valid, rejected, seen = [], Counter(), set()
    for index, row in enumerate(window["pairs"]):
        require(not row.get("violation") and not row.get("injected"), "policy violation or injected failure")
        if "exclude" in row:
            reason = row["exclude"]
            require(reason in {"network", "asset", "state", "interruption", "missing", "cooldown"}, reason)
            rejected[reason] += 1
            continue
        day = date.fromisoformat(row["day"])
        key = row["network"], row["asset"], day
        require(key not in seen and start <= day < start + timedelta(days=7), "date or duplicate")
        seen.add(key)
        before, after = row["b"], row["c"]
        a, b = datetime.fromisoformat(before["start"]), datetime.fromisoformat(after["start"])
        gap = b - a
        require(min(a, b).date() == day and abs(gap) <= timedelta(minutes=10) and gap.total_seconds() * (-1) ** index > 0,
                "non-alternating or late pair")
        require(row["comparable"] and not row["violation"], "incomparable pair or policy violation")
        for arm in (before, after):
            require(type(arm["ok"]) is bool and all(type(arm[k]) is int and arm[k] >= 0
                    for k in ("requests", "bytes", "fallbacks")), "invalid outcome")
            require(arm["total_ms"] > 0 and math.isfinite(arm["total_ms"]), "invalid duration")
            if arm["ok"]:
                require(arm["requests"] > 0, "success without a request")
                require(arm["verified"] and arm["published"] and 0 < arm["first_ms"] <= arm["total_ms"],
                        "unverified success")
        valid.append(row)
    counts = Counter(r["network"] for r in valid)
    require(len(valid) >= 30 and len(counts) >= 2 and min(counts.values()) >= 10
            and len({r["day"] for r in valid}) >= 3 and len({r["asset"] for r in valid}) >= 5, "coverage")
    return valid, dict(rejected)


def paired(rows):
    return [(r["b"], r["c"]) for r in rows if r["b"]["ok"] and r["c"]["ok"]]


def success_delta(rows):
    return sum(int(r["c"]["ok"]) - int(r["b"]["ok"]) for r in rows)


def summarize(rows):
    common = paired(rows)
    result = {}
    for index, key in enumerate(("b", "c")):
        arms = [r[key] for r in rows]
        result[key] = dict(success=sum(a["ok"] for a in arms) / len(rows),
                           no_response=sum(a.get("first_ms") is None for a in arms),
                           failures=sum(not a["ok"] for a in arms),
                           fallbacks=sum(a["fallbacks"] for a in arms),
                           requests=sum(a["requests"] for a in arms),
                           bytes=sum(a["bytes"] for a in arms))
        for metric in ("first_ms", "total_ms"):
            values = [p[index][metric] for p in common]
            result[key][metric] = dict(p50=statistics.median(values), p95=percentile(values, .95))
    result["unpaired"] = [dict(network=r["network"], asset=r["asset"], day=r["day"],
                                b=r["b"], c=r["c"]) for r in rows if not (r["b"]["ok"] and r["c"]["ok"])]
    return result


def expansion(plan, rows):
    new = set(plan["independent_new"]) - set(plan["baseline_groups"])
    rescued = sum(not r["b"]["ok"] and r["c"]["ok"] and r["c"]["sole_group"] in new for r in rows)
    lost = sum(r["b"]["ok"] and not r["c"]["ok"] for r in rows)
    require(rescued > lost and all(not r["reproduced_failure"] for r in rows), "insufficient independent rescues")
    strata = {}
    for row in rows:
        strata.setdefault(row["network"] + "/" + row["cache"], []).append(row)
    require(strata.keys() == plan["limits"].keys(), "missing or undeclared stratum")
    report = {}
    for key, samples in strata.items():
        limits = plan["limits"][key]
        both = paired(samples)
        require(len(both) >= limits["minimum"] > 0, key + " sample count")
        require(success_delta(samples) >= 0, key + " success regression")
        cost = {
            "first_ms": percentile([c["first_ms"] - b["first_ms"] for b, c in both], .95),
            "total_ratio": percentile([c["total_ms"] / b["total_ms"] - 1 for b, c in both], .95),
            "requests": max(c["requests"] - b["requests"] for b, c in both),
            "bytes": max(c["bytes"] - b["bytes"] for b, c in both),
        }
        require(all(value <= limits[k] and math.isfinite(limits[k]) for k, value in cost.items()), key + " cost")
        report[key] = dict(cost=cost, pairs=len(samples), both=len(both), success_delta=success_delta(samples),
                           **summarize(samples))
    return dict(rescued=rescued, lost=lost, strata=report)


def scheduling(plan, rows):
    metric = plan["metric"]
    require(metric in {"first_ms", "total_ms"}, "metric")
    eligible, proposed, attempts, sends = [], [], [], []
    exclusions = Counter()
    for row in rows:
        b, c = (row[k]["RelayRound"] for k in ("b", "c"))
        for arm, evidence in ((row["b"], b), (row["c"], c)):
            require(type(evidence["Comparable"]) is bool and isinstance(evidence["Exclusion"], str),
                    "invalid selection evidence")
            for key in ("Static", "Proposed", "FirstAttempt", "FirstSend"):
                site = evidence[key]
                require(site is None or isinstance(site, str) and site == site.strip(), "invalid site")
            if evidence["FirstSend"]:
                require(arm["requests"] > 0 and evidence["FirstAttempt"], "send without attempt or request")
        reason = b["Exclusion"] or c["Exclusion"]
        if reason:
            exclusions[reason] += 1
            continue
        if not (b["Comparable"] and c["Comparable"] and b["Static"] and b["Proposed"]):
            continue
        require(b["Static"] == c["Static"] and b["Proposed"] == c["Proposed"], "different selection history")
        eligible.append(row)
        if c["Static"] == c["Proposed"]:
            continue
        proposed.append(row)
        if b["FirstAttempt"] == b["Static"] and c["FirstAttempt"] == c["Proposed"]:
            attempts.append(row)
            if b["FirstSend"] and c["FirstSend"] and b["FirstSend"] != c["FirstSend"]:
                sends.append(row)
    minimum = plan["minimum"]
    require(len(eligible) >= minimum["scored"] > 0 and len(proposed) >= minimum["proposed"] > 0,
            "insufficient comparable history")
    result = dict(scored=len(eligible), proposed=len(proposed), exclusions=dict(exclusions))
    for kind, group in (("all", rows), ("attempt", attempts), ("send", sends)):
        if kind != "all":
            require(len(group) >= minimum[kind] > 0, kind + " sample count")
        times = paired(group)
        old, new = [b[metric] for b, _ in times], [c[metric] for _, c in times]
        require(success_delta(group) >= 0 and percentile(new, .95) <= percentile(old, .95) * 1.05,
                kind + " regression")
        ratio = statistics.median(new) / statistics.median(old)
        require(ratio <= (.90 if kind == "all" else 1), kind + " median")
        result[kind] = dict(pairs=len(group), both=len(times), ratio=ratio, **summarize(group))
    return result


def evaluate(plan):
    require(plan["frozen"] and plan["registered"] and plan["stage"] in {"P0", "P2"}, "missing registration")
    reports, days = [], set()
    for window in plan["windows"]:
        rows, rejected = select(window)
        dates = {date.fromisoformat(window["start"]) + timedelta(days=d) for d in range(7)}
        require(not days.intersection(dates), "overlapping observations")
        days.update(dates)
        outcome = (expansion if plan["stage"] == "P0" else scheduling)(plan, rows)
        reports.append(dict(outcome=outcome, rejected=rejected, raw=len(window["pairs"]), valid=len(rows)))
    require(reports, "no observation window")
    if plan["stage"] == "P2":
        require(len(reports) >= 2 and all(any(r["outcome"][k]["ratio"] < 1 for r in reports)
                                           for k in ("attempt", "send")), "no independent subset gain")
    return reports


if __name__ == "__main__":
    try:
        with open(sys.argv[1], encoding="utf-8") as stream:
            print(json.dumps(evaluate(json.load(stream)), ensure_ascii=False, indent=2))
    except (ValueError, TypeError, KeyError, IndexError, OSError) as exc:
        sys.exit(f"Rejected: {exc}")
