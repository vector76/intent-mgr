"""Turn the extraction of DCG (extract_packs.py, extract_tests.py) into the guard's data.

Usage: python -I scripts/dcg/build_data.py <packs.json> <tests.json>

Writes internal/guard/dcg/packs.json (the rules, in DCG's evaluation order) and
internal/guard/dcg/testdata/cases.json (DCG's own test commands and expected outcomes).
Both are derived from DCG and carry its license (internal/guard/dcg/LICENSE).

To refresh from a newer DCG:
  python -I scripts/dcg/extract_packs.py <dcg-clone> <tmp>/packs.json
  python -I scripts/dcg/extract_tests.py <dcg-clone> <tmp>/packs.json <tmp>/tests.json
  python -I scripts/dcg/build_data.py <tmp>/packs.json <tmp>/tests.json
"""
import json
import pathlib
import re
import sys

HERE = pathlib.Path(__file__).resolve().parent
OUT = HERE.parent.parent / "internal" / "guard" / "dcg"

# DCG's pack order: tier, then id (src/packs/mod.rs, expand_enabled_ordered).
TIERS = {"safe": 0, "core": 1, "storage": 1, "remote": 1, "system": 2, "infrastructure": 3,
         "apigateway": 4, "cdn": 4, "cloud": 4, "dns": 4, "loadbalancer": 4, "platform": 4,
         "kubernetes": 5, "containers": 6, "backup": 7, "database": 7, "messaging": 7, "search": 7,
         "package_managers": 8, "strict_git": 9, "cicd": 10, "email": 10, "featureflags": 10,
         "secrets": 10, "secret_disclosure": 10, "monitoring": 10, "payment": 10, "windows": 11,
         "careful_company_running_windows": 12}


def main():
    packs_in, tests_in = sys.argv[1], sys.argv[2]
    src = json.load(open(packs_in, encoding="utf-8"))
    m = re.search(r"v(\d+\.\d+\.\d+), commit `?([0-9a-f]{7,})", src.get("source", ""))
    packs = []
    for p in src["packs"]:
        kw = list(dict.fromkeys(p.get("keywords", []) + (p.get("pack_struct_keywords") or [])))
        pack = {
            "id": p["id"], "category": p["category"], "name": p["name"],
            "description": p["description"], "keywords": kw,
            "default": bool(p.get("enabled_by_default")),
            "windows": "Windows" in (p.get("enabled_by_default_condition") or ""),
            "safe": [{"name": r["name"], "re": r["regex"]} for r in p["safe_patterns"]],
            "destructive": [],
        }
        for r in p["destructive_patterns"]:
            d = {"name": r["name"], "re": r["regex"], "severity": r.get("severity", "high"),
                 "reason": r.get("reason", "")}
            if r.get("explanation"):
                d["explanation"] = r["explanation"]
            if r.get("executables"):
                d["executables"] = r["executables"]
            if r.get("semantic_only"):
                d["semantic"] = True
            if r.get("suggestions"):
                d["instead"] = [s["command"] for s in r["suggestions"] if s.get("command")][:3]
            pack["destructive"].append(d)
        packs.append(pack)
    packs.sort(key=lambda p: (TIERS.get(p["category"], 13), p["id"]))
    out = {"source": "Destructive Command Guard (DCG) by Jeffrey Emanuel, "
                     "https://github.com/Dicklesworthstone/destructive_command_guard"
                     + (f", v{m.group(1)} commit {m.group(2)}" if m else ""),
           "presets": src.get("presets", {}), "packs": packs}
    OUT.mkdir(parents=True, exist_ok=True)
    (OUT / "packs.json").write_text(json.dumps(out, ensure_ascii=False, indent=0) + "\n", encoding="utf-8")

    cases = []
    for t in json.load(open(tests_in, encoding="utf-8")):
        c = {"cmd": t["command"], "expect": t["expect"], "level": t["level"], "src": t["source"], "helper": t["helper"]}
        for k in ("pack", "rule", "severity", "reason_contains"):
            if t.get(k):
                c[k] = t[k]
        cases.append(c)
    (OUT / "testdata").mkdir(exist_ok=True)
    (OUT / "testdata" / "cases.json").write_text(json.dumps(cases, ensure_ascii=False, indent=0) + "\n", encoding="utf-8")
    print(f"{len(packs)} packs, {sum(len(p['safe']) + len(p['destructive']) for p in packs)} rules, {len(cases)} cases")


if __name__ == "__main__":
    main()
