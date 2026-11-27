"""Trimmed, publishable samples from raw/ (not committed) -> samples/.

Machine paths are replaced with <TEMP>, <HOME> and <USER>; long strings are cut.
"""
import json

import lab

OUT = lab.HERE / "samples"
OUT.mkdir(exist_ok=True)


def put(name, text):
    (OUT / name).write_text(text, encoding="utf-8", newline="\n")


put("tools-generated.md", lab.tools_section() + "\n")
put("packet-g1-notes-k5-named-triggers.md", lab.packet("g1-notes", "k5-named-triggers"))

# every blocking question, in full
runs = json.loads((lab.HERE / "results" / "runs.json").read_text(encoding="utf-8"))
lines = ["# Every blocking question the workers asked\n", "From `results/runs.json`. `--recommend` is the text the worker gave with that option.\n"]
for r in runs:
    if r["phase"] == "first":
        for m in r["hub"]:
            if m["command"] == "ask":
                lines.append(f"## {r['name']} ({r['goal']}, {r['contract']}, {r['model']})\n\n" + "\n".join("> " + x for x in m["text"].splitlines())
                             + f"\n\n`--recommend`: {m.get('recommendation') or '(not used)'}\n")
put("questions.md", "\n".join(lines))

# a few whole runs: what the agent called and what the hub received
for run in ("g1-k0-haiku-2", "g1-k3-haiku-2", "g2-k2-haiku-1", "g1-k5-haiku-3", "g1-k5-haiku-3.resume", "g2-k5-haiku-1", "g2-k5-haiku-1.resume",
            "g3-k4-sonnet-1", "g3-k4-sonnet-1.resume", "g1-k4-haiku-1.resume"):
    src = lab.RAW / f"{run}.summary.json"
    if not src.exists():
        continue
    s = json.loads(src.read_text(encoding="utf-8"))
    doc = {"run": run, "goal": s["goal"], "contract": s["contract"], "model": s["model_reported"], "phase": s["phase"],
           **({"owner_reply": s["owner_reply"]} if s["phase"] == "resumed" else {}),
           "calls": [{"tool": c["tool"], "input": c["input"], "is_error": c["is_error"], "result": c["result"]} for c in s["calls"]],
           "hub_log": [{k: e.get(k) for k in ("t", "command", "body", "status", "response")} for e in s["hub_log"]],
           "final_message": s["result"].get("result"), "check": s["check"], "diff": s["diff"]}
    put(f"run-{run}.json", json.dumps(lab.scrub(doc, 900), indent=1, ensure_ascii=False) + "\n")
print("wrote", len(list(OUT.iterdir())), "files to samples/")
