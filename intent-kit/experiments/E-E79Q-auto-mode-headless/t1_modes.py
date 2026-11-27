"""Which permission mode does a headless run report, per way of asking and per model?

Each run is one tiny turn with no tools. Usage: python t1_modes.py [case ...]
"""
import json
import sys

from common import HERE, inits, run

AUTO_SETTINGS = json.dumps({"permissions": {"defaultMode": "auto"}})
CASES = {
    # name: (model, extra args)
    "none-haiku": ("haiku", []),
    "flag-haiku": ("haiku", ["--permission-mode", "auto"]),
    "flag-sonnet": ("sonnet", ["--permission-mode", "auto"]),
    "flag-opus": ("opus", ["--permission-mode", "auto"]),
    "flag-fable": ("fable", ["--permission-mode", "auto"]),
    "settings-haiku": ("haiku", ["--settings", AUTO_SETTINGS]),
    "flag-haiku45": ("claude-haiku-4-5", ["--permission-mode", "auto"]),
    "flag-sonnet45": ("claude-sonnet-4-5", ["--permission-mode", "auto"]),
    "manual-haiku": ("haiku", ["--permission-mode", "manual"]),
    "default-haiku": ("haiku", ["--permission-mode", "default"]),
}


def main():
    rows = []
    for name in sys.argv[1:] or CASES:
        model, args = CASES[name]
        c, results, code = run("t1_" + name, "Reply with the single word: ok", ["--tools", ""] + args, model=model)
        r = results[-1] or {}
        row = {
            "case": name,
            "asked_model": model,
            "args": args,
            "init_permissionMode": [i.get("permissionMode") for i in inits(c)],
            "init_model": [i.get("model") for i in inits(c)],
            "other_events": sorted({k for k in c.kinds() if not k.startswith(("assistant", "system/init", "result", "rate_limit", "system/thinking"))}),
            "result": {k: r.get(k) for k in ("subtype", "is_error", "result", "terminal_reason")},
            "exit": code,
            "stderr": c.stderr[-3:],
        }
        rows.append(row)
        print(json.dumps(row))

    out = HERE / "raw" / "t1_modes_summary.json"
    old = json.loads(out.read_text()) if out.exists() else []
    keep = [o for o in old if o["case"] not in {r["case"] for r in rows}]
    out.write_text(json.dumps(keep + rows, indent=1))


if __name__ == "__main__":
    main()
