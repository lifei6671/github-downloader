"""Rebuild a preview from public v1 bytes. No network, credentials, or writes by default."""
import argparse
from datetime import date
import hashlib
import json
from pathlib import Path
from statistics import median

HERE = Path(__file__).resolve().parent


def load(name):
    return json.loads((HERE / name).read_bytes())


def preview():
    raw = (HERE / "catalog-v9.json").read_bytes()
    assert hashlib.sha256(raw).hexdigest() == load("baseline.json")["catalog"]["sha256"]
    result = json.loads(raw)
    rows = load("migration.json")
    dictionary = load("../../internal/app/market_dictionary.json")
    cats = dictionary["categories"]
    assert result["revision"] == 9 and len(result["categories"]) == 6
    assert len(rows) == len(result["packages"]) == 34
    assert sum(x["previous"] != x["category_id"] for x in rows.values()) == 27
    assert set(load("topics.json").values()) == set(cats)
    display = {x["package_id"]: x["status"] for x in result["display"]}
    for package in result["packages"]:
        change = rows.pop(package["repository"]["id"])
        assert package["name"] == change["name"] and change["previous"] == package["category_id"]
        assert change["browse_only"] == (not package.get("profiles"))
        assert display[package["id"]] == change["display"]
        assert not package.get("tags") and change["tags"][0] in dictionary["purposes"]
        assert set(change["tags"]) <= dictionary["purposes"].keys() | dictionary["forms"].keys()
        package.update(category_id=change["category_id"], tags=change["tags"])
    assert not rows and len(cats) == 19
    used = {p["category_id"] for p in result["packages"]}
    assert used == set(cats) - {"games", "productivity", "education", "design"}
    result["categories"] = [{"id": key, "name": c["zh"]} for key, c in cats.items()]
    return result


def tier(value, bands):
    return next((score for threshold, score in bands if value >= threshold), 0)


def check_samples(catalog):
    samples = load("replay.json")
    cases = samples["edge_cases"]
    packages = {p["name"]: p for p in catalog["packages"]}
    assert cases["unknown_category"]["id"] not in {c["id"] for c in catalog["categories"]}
    assert not cases["description"][0] and len(cases["description"][-1]) > 120
    conflict = cases["identity_conflict"]
    repo = packages[conflict["name"]]["repository"]
    assert repo["id"] == conflict["id"] and repo["owner"] != conflict["owner"]
    assert cases["history_pages"] != list(range(1, max(cases["history_pages"]) + 1))
    assert len(packages[cases["multi_product"]]["profiles"]) > 1
    assets = cases["duplicate_assets"]
    assert len({a["id"] for a in assets}) == 2 and len({a["name"] for a in assets}) == 1
    assert samples["latest_within_days"] == 30 and samples["all_matches_have_digest"]
    when = date.fromisoformat(samples["observed_at"][:10])
    for case in samples["pre_admission"]:
        age = (when - date.fromisoformat(case["created"])).days
        downloads = median(case["history"])
        # Independent oracle for the three historical examples only.
        parts = [
            25,
            tier(age, [(365, 20), (180, 16), (90, 12), (30, 8), (14, 5)]),
            tier(downloads, [(1000, 25), (100, 20), (30, 15), (10, 10), (1, 5)]),
            {1: 4, 2: 8, 3: 12, 4: 15}[case["days"]],
            15,
        ]
        assert parts == case["expected"] and sum(parts) == case["total"]
        print(case["name"], sum(parts), "pre-admission only" if case["name"] in packages else "observe")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--preview", type=Path, help="write a new offline test file")
    args = parser.parse_args()
    catalog = preview()
    check_samples(catalog)
    if args.preview:
        with args.preview.open("x", encoding="utf-8") as out:
            json.dump(catalog, out, ensure_ascii=False, separators=(",", ":"))
