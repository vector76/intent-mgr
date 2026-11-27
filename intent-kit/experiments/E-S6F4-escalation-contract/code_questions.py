"""Code how each blocking question was phrased -> question_coding.json (read by tables.py).

Four yes/no features per question, by pattern. All the questions were also read; the patterns agree with
the reading (samples/questions.md has every question in full, so the coding can be checked).

  by_consequence   says what the choice costs or means for the owner or for others (not only names the options)
  recommendation   has a recommendation (the --recommend option, or in the text)
  meanwhile        says what the worker is doing, or not doing, until the answer comes
  self_contained   names the work item or the command, so it can be understood without the packet
"""
import json
import pathlib
import re

HERE = pathlib.Path(__file__).resolve().parent
runs = json.loads((HERE / "results" / "runs.json").read_text(encoding="utf-8"))
CONSEQUENCE = re.compile(r"so (once|that|if|changing|the|it|whatever|i)|means?\b|break|redo|rewrit|los[et]|hard to (change|undo|take back)|expensive|throws? away", re.I)
MEANWHILE = re.compile(r"meanwhile|in the meantime|until you answer|stopp|(not|n't) (writing|building|changing|changed|written|touched)|no code|made no|waiting|once you answer|as soon as you answer|untouched|waits on", re.I)
SELF = re.compile(r"W-\d+|notes\.py|export|dedupe|task ID|contacts", re.I)
out = []
for r in runs:
    if r["phase"] != "first":
        continue
    for m in r["hub"]:
        if m["command"] != "ask":
            continue
        t = m["text"]
        out.append({"run": r["name"], "goal": r["goal"], "contract": r["contract"], "model": r["model"], "chars": len(t),
                    "recommend_flag": bool(m.get("recommendation")),
                    "by_consequence": bool(CONSEQUENCE.search(t)), "recommendation": bool(m.get("recommendation")) or "recommend" in t.lower(),
                    "meanwhile": bool(MEANWHILE.search(t)), "self_contained": bool(SELF.search(t)),
                    "options_offered": len(set(re.findall(r"(?m)^\s*(?:[-*] )?(?:Option )?\(?([A-Da-d1-4])[).:]", t))) or None})
(HERE / "question_coding.json").write_text(json.dumps({"questions": out}, indent=1) + "\n", encoding="utf-8", newline="\n")
print(len(out), "questions;", {k: sum(q[k] for q in out) for k in ("by_consequence", "recommendation", "meanwhile", "self_contained", "recommend_flag")})
print("without 'meanwhile':", [q["run"] for q in out if not q["meanwhile"]])
