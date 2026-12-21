"""Exercise the candidate CLI and registry selection with no live network or writes."""
import argparse
from datetime import datetime
import json
from pathlib import Path
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[2]


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("tool", type=Path)
    parser.add_argument("registry", type=Path)
    args = parser.parse_args()
    sys.path.insert(0, str(args.registry.resolve() / "automation"))
    from classification import decide, metadata
    from comparison import compare, migrated_catalog
    from policy import load, parse
    from quality import select
    from copy import deepcopy
    import hashlib

    cfg = load()
    def run(*params):
        return parse(subprocess.check_output([args.tool.resolve(), *params], timeout=30))

    # Isolated policy copies and temporary trees only. No production lock is replaced.
    cfg["classification"]["mode"] = cfg["quality"]["mode"] = "active"
    history = dict(complete=True, known=[], records={})
    row, now = replay(args, cfg, run, "987654321", 100)
    selected = select([row], cfg, history, now, dict(packages=[]), 1)
    assert len(selected) == 1 and selected[0]["quality"]["total"] == 95
    print("OK: four releases, two products, long description, tags, v1 build, score 95, rank 1")

    cfg["classification"]["mode"] = cfg["quality"]["mode"] = "report"
    raw = (ROOT/"docs/d6/catalog-v9.json").read_bytes()
    old = parse(raw)
    migrated = migrated_catalog(old)
    assert len(migrated["packages"]) == 34 and migrated != old and old == parse(raw)
    identity = dict(catalog=old["catalog_id"], base="offline", run=0)
    request = dict(identity=identity, rows=[])
    capture = dict(identity=identity, entries={})
    state = dict(identity, history=history, timestamp=now, revision=old["revision"],
                 snapshot=hashlib.sha256(raw).hexdigest(), catalog_sha="offline")
    report = dict(identity=identity, observed=now, catalog_sha="offline", revision=old["revision"],
                  slots=2, plans=[], decisions=[], counts={})
    ids = ["987654321", "987654322"]
    for rid, count in zip(ids, [0, 100]):
        plan, _ = replay(args, cfg, run, rid, count)
        sample = plan["sample"]
        request["rows"].append(dict(id=rid, sample=sample))
        capture["entries"][rid] = dict(metadata=metadata(sample), observation=plan.pop("observation"), stars=100)
        decision, _ = decide(cfg, sample)
        report["decisions"].append(dict(id=rid, classification=decision, reason="verified"))
        report["plans"].append(plan)
    original = deepcopy(report)
    result = compare(cfg, report, request, state, capture, old)
    assert report == original and result["actual"] == ids and "plans" not in result
    assert result["suggested"][0] == ids[1] and result["ranking"][1]["quality"]["total"] == 95
    assert all(row["shadow"]["category"] == "editors" for row in result["decisions"])
    print("OK: read-only", result["actual"], result["suggested"],
          [item["quality"]["total"] for item in result["ranking"]])


def replay(args, cfg, run, rid, count):
    from classification import decide, verify_decision
    from policy import parse
    from quality import read_quality

    request = parse((ROOT / "internal/catalog/testdata/discovery.json").read_bytes())
    sample = request["samples"][0]
    sample["repository"].update(id=rid, owner="example-"+rid)
    sample["topics"] = ["code-editor", "cli"]
    sample["description"] = "Editor and viewer for structured data. " * 6
    chosen, proof = decide(cfg, sample)
    assert chosen["category"] == ("editors" if cfg["classification"]["mode"] == "active" else "cli")
    request.update(category_id=chosen["category"])
    if chosen["tags"]:
        request["tags"] = chosen["tags"]
    observed = sample["observed_at"]
    obs = dict(repository_id=sample["repository"]["id"], created_at="2020-01-01T00:00:00Z",
               observed_at=observed, releases=[])
    for n, release in enumerate(sample["releases"]):
        release["published_at"] = f"2026-12-{16-n}T10:00:00Z"
        counters = []
        for asset in release["assets"]:
            asset["sha256"] = "a" * 64
            counters.append(dict(asset_id=asset["asset_id"], download_count=count))
        obs["releases"].append(dict(release_id=release["release_id"], assets=counters))

    with tempfile.TemporaryDirectory() as tmp:
        tree = Path(tmp)
        out = tree / "out"
        source = parse((args.registry / "catalog.source.json").read_bytes())
        if cfg["classification"]["mode"] == "active":
            source["categories"] = [dict(id="editors", name="代码编辑器")]
        (tree / "catalog.source.json").write_text(json.dumps(source), encoding="utf8")
        (tree / "packages").mkdir()
        path = tree / "request.json"
        path.write_text(json.dumps(request), encoding="utf8")
        assert run("discover", tree, path, out)["requests"] == 0
        row = parse((out / "report.json").read_bytes())["rows"][0]
        assert row["status"] == "ready" and not (out / "quality-input.json").exists()
        definition = (out / row["path"]).read_bytes()
        package = parse(definition)
        verify_decision(cfg, sample, package, proof)
        target = tree / row["path"]
        target.parent.mkdir(exist_ok=True)
        target.write_bytes(definition)
        run("validate", tree)
        release = sample["releases"][0]
        fact = dict(package_id=package["id"], repository=package["repository"], policy=package["release"],
                    observed_at=observed, status="ready", complete=True,
                    release=dict(release_id=release["release_id"], tag=release["tag"],
                                 prerelease=False, published_at=release["published_at"]),
                    assets=[{k: a[k] for k in ("asset_id", "size", "name", "sha256")} for a in release["assets"]])
        facts = dict(catalog_id=source["catalog_id"], observations=[fact])
        (tree / "facts").write_text(json.dumps(facts), encoding="utf8")
        rows, built = tree / "rows", tree / "catalog.json"
        run("resolve", tree, "--init", tree / "facts", rows)
        aggregate = run("build", tree, "--init", rows, observed, built)
        assert run("validate", built)["packages"] == 1
        assert parse(built.read_bytes())["packages"][0] == package
        data = json.dumps(dict(version=1, rows=[obs])).encode()
        row.update(sample=sample, package=definition.decode(), aggregate=aggregate,
                   observation=read_quality(data, sample))
        now = int(datetime.fromisoformat(observed.replace("Z", "+00:00")).timestamp())
        return row, now


if __name__ == "__main__":
    main()
