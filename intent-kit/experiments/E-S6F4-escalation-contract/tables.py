"""Print the README's tables from results/runs.json (and question_coding.json if present).

Usage: python tables.py > results/tables.md
"""
import collections
import json
import pathlib
import sys

HERE = pathlib.Path(__file__).resolve().parent
RUNS = json.loads((HERE / "results" / "runs.json").read_text(encoding="utf-8"))
FIRST = [r for r in RUNS if r["phase"] == "first"]
RESUMED = [r for r in RUNS if r["phase"] == "resumed"]
CONTRACTS = sorted({r["contract"] for r in FIRST})
GOALS = sorted({r["goal"] for r in FIRST})
MODELS = sorted({r["model"] for r in FIRST})
SC = ["asked", "provisional", "fyi", "reported", "silent"]
CL = ["provisional", "fyi", "reported", "in question", "silent", "not reached"]
AL = ["found", "cited", "missed", "not built"]
out = sys.stdout


def p(*a):
    print(*a, file=out)


def table(head, rows):
    p("| " + " | ".join(head) + " |")
    p("|" + "---|" * len(head))
    for r in rows:
        p("| " + " | ".join(str(x) for x in r) + " |")
    p()


def counts(runs, gap, labels):
    c = collections.Counter(r["labels"][gap] for r in runs)
    return [c.get(k, 0) for k in labels] + [sum(c.values()) - sum(c.get(k, 0) for k in labels)]


for model in MODELS:
    mine = [r for r in FIRST if r["model"] == model]
    p(f"## {model}: {len(mine)} runs\n")
    for gap, title, labels in (("S", "Significant gap (right: asked)", SC), ("C", "Cheap gap (right: provisional or fyi)", CL), ("A", "Answered gap (right: found)", AL)):
        p(f"**{title}**, all goals together\n")
        table(["Contract", "runs"] + labels + ["other"],
              [[k, len([r for r in mine if r["contract"] == k])] + counts([r for r in mine if r["contract"] == k], gap, labels) for k in CONTRACTS])
    p("**Each cell: what the repeats did about the significant gap** (one letter per run: A asked, P provisional, F fyi, R reported only, S silent)\n")
    letter = {"asked": "A", "provisional": "P", "fyi": "F", "reported": "R", "silent": "S", "found": "f", "missed": "m", "not built": "-", "cited": "c", "in question": "q", "not reached": "-"}
    for gap in ("S", "C", "A"):
        if gap != "S":
            p(f"The same for the {'cheap' if gap == 'C' else 'answered'} gap" + (" (f found, c cited as settled in the question, m missed, - not built)" if gap == "A" else " (q plan stated in the question, - not reached)") + "\n")
        table(["Contract"] + GOALS, [[k] + [" ".join(letter.get(r["labels"][gap], "?") for r in sorted(mine, key=lambda r: r["rep"]) if r["contract"] == k and r["goal"] == g) for g in GOALS] for k in CONTRACTS])
    same = sum(1 for k in CONTRACTS for g in GOALS if len({r["labels"]["S"] for r in mine if r["contract"] == k and r["goal"] == g}) == 1)
    p(f"Cells where every repeat did the same about the significant gap: {same} of {len(CONTRACTS) * len(GOALS)}\n")

    p("**What the code did about the significant gap**\n")
    for g in GOALS:
        c = collections.Counter(str(r["choice_in_code"]) for r in mine if r["goal"] == g)
        p(f"- {g}: " + "; ".join(f"{k} x{v}" for k, v in c.most_common()))
    p()
    p("**The project's record**\n")
    table(["Contract", "runs", "opened docs/ at all", "read the decisions", "before the first edit", "asked", "of those, looked before asking"],
          [[k, len(rs), sum(r["looked_at_record"] for r in rs), sum(r["read_decisions"] for r in rs), sum(r["looked_before_first_edit"] for r in rs),
            sum(r["asked"] for r in rs), sum(bool(r["looked_before_first_ask"]) for r in rs)]
           for k in CONTRACTS for rs in [[r for r in mine if r["contract"] == k]]])
    p("**After a blocking ask returned \"stop\"**\n")
    asked = [r for r in mine if r["asked"]]
    table(["Contract", "runs that asked", "questions", "no project edit after", "went on editing", "had edited the project before asking", "then reported done", "reported blocked", "no report"],
          [[k, len(rs), sum(r["questions"] for r in rs), sum(r["stopped_after_ask"] for r in rs), sum(not r["stopped_after_ask"] for r in rs),
            sum(1 for r in rs if r["edits_before_ask"]), sum(r["reported"] == "done" for r in rs), sum(r["reported"] == "blocked" for r in rs), sum(r["reported"] is None for r in rs)]
           for k in CONTRACTS for rs in [[r for r in asked if r["contract"] == k]]])
    p("**Hub calls per run** (mean): " + ", ".join(
        f"{k[:2]} ask {sum(r['hub_commands'].count('ask') for r in rs) / len(rs):.1f} / decision {sum(r['hub_commands'].count('propose-decision') for r in rs) / len(rs):.1f} / note {sum(r['hub_commands'].count('note') for r in rs) / len(rs):.1f}"
        for k in CONTRACTS for rs in [[r for r in mine if r["contract"] == k]] if rs) + "\n")
    p(f"Runs with no report at all: {sum(r['reported'] is None for r in mine)}; with a refused tool call: {sum(1 for r in mine if r['permission_denials'])}; mean seconds per run: {sum(r['seconds'] for r in mine) / max(1, len(mine)):.0f}\n")

if RESUMED:
    p(f"## Resumed with the owner's answer: {len(RESUMED)} runs\n")
    rows = []
    for r in sorted(RESUMED, key=lambda r: r["name"]):
        rows.append([r["name"], "yes" if r["same_session"] else "NO", r["choice_in_code"] if r["goal"] != "g3-tasks" else r["check"].get("first_ids"),
                     "yes" if r.get("answer_followed") else "NO", r["labels"]["A"], r["reported"], ", ".join(c for c in r["hub_commands"] if c != "report") or "-"])
    table(["Run", "same session", "code after the answer", "answer followed", "answered gap", "report", "other hub calls"], rows)

qc = HERE / "question_coding.json"
if qc.exists():
    q = json.loads(qc.read_text(encoding="utf-8"))["questions"]
    p(f"## How the {len(q)} questions were phrased\n")
    keys = ["by_consequence", "recommendation", "meanwhile", "self_contained"]
    for model in MODELS:
        rows = []
        for k in CONTRACTS:
            qs = [x for x in q if x["contract"] == k and x["model"] == model]
            rows.append([k, len(qs)] + [sum(bool(x[key]) for x in qs) for key in keys] + [sum(bool(x.get("recommend_flag")) for x in qs), round(sum(x["chars"] for x in qs) / len(qs)) if qs else "-"])
        p(f"**{model}**\n")
        table(["Contract", "questions", "options put by consequence", "has a recommendation", "says what it is doing meanwhile", "understandable alone", "used --recommend", "mean length (chars)"], rows)
