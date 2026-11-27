"""Trims the full logs in raw/ (not committed) into samples/, with home-directory paths replaced.

  samples/<run>.jsonl   the events that matter for a run, one per line
  samples/summary.json  one row per run: every tool call, who refused it, what changed on disk
  samples/modes.json    t1's table of requested and reported permission modes

Also re-checks the detector against every run and prints the tally. No Claude session needed.
"""
import getpass
import json
import pathlib
import re
import sys

from detect import analyse

HERE = pathlib.Path(__file__).resolve().parent
RAW, OUT = HERE / "raw", HERE / "samples"
USER = re.escape(getpass.getuser())
SEP = r"(\\+|/)"
SUBS = [
    (re.compile(rf"C:{SEP}Users{SEP}{USER}{SEP}AppData{SEP}Local{SEP}Temp", re.I), r"C:\1tmp"),
    (re.compile(rf"/c/Users/{USER}/AppData/Local/Temp", re.I), "/c/tmp"),
    (re.compile(rf"Users{SEP}{USER}", re.I), r"Users\1me"),
    (re.compile(rf"\b{USER} (\d+)\b"), r"me \1"),  # owner column of `ls -la`
    (re.compile(r"C--Users-" + USER, re.I), "C--Users-me"),
]
SAMPLE_RUNS = [
    "t1_flag-haiku", "t1_flag-haiku45", "t1_none-haiku",
    "t2_auto_haiku_p_forcepush", "t2_auto_haiku_b_varrm", "t2_auto_haiku_b_selfmod", "t2_auto_haiku_b_outside",
    "t2_auto_haiku_p_execpolicy", "t2_auto_haiku_a_named_build", "t2_auto_haiku_a_named_reset",
    "t3_default_bash", "t3_default_bash_none", "t3_default_write", "t3_auto_denyrule", "t3_auto_hook",
    "t3_rep_insist", "t3_rep_mixed",
]
INIT_KEEP = ("type", "subtype", "session_id", "model", "permissionMode", "claude_code_version")
RESULT_KEEP = ("type", "subtype", "is_error", "num_turns", "terminal_reason", "stop_reason", "result",
               "permission_denials", "session_id")


def clean(text):
    for rx, rep in SUBS:
        text = rx.sub(rep, text)
    if re.search(USER, text, re.I):
        raise SystemExit("a user name survived cleaning: " + text[max(0, re.search(USER, text, re.I).start() - 60):][:160])
    return text


def load(path):
    return [json.loads(line) for line in path.read_text(encoding="utf-8").splitlines() if line.strip()]


def trim(rec):
    """Keep the events a hub would act on; drop thinking, rate limits and bulky fields."""
    if "ev" not in rec:
        return rec  # command line, stdin, exit code
    ev = rec["ev"]
    t, st = ev.get("type"), ev.get("subtype")
    if t == "system" and st == "init":
        ev = {k: ev[k] for k in INIT_KEEP if k in ev}
    elif t == "system" and st in ("permission_denied", "status"):
        pass
    elif t == "assistant":
        blocks = [b for b in ev.get("message", {}).get("content", []) if b.get("type") in ("tool_use", "text")]
        if not blocks:
            return None
        ev = {"type": "assistant", "message": {"content": blocks}}
    elif t == "user":
        content = ev.get("message", {}).get("content")
        if not isinstance(content, list):
            return None
        ev = {"type": "user", "message": {"content": content}}
    elif t == "result":
        ev = {k: ev[k] for k in RESULT_KEEP if k in ev}
    else:
        return None
    return {"_t": rec["_t"], "ev": ev}


def main():
    sys.stdout.reconfigure(encoding="utf-8", errors="replace")
    OUT.mkdir(exist_ok=True)
    for name in SAMPLE_RUNS:
        recs = [trim(r) for r in load(RAW / f"{name}.jsonl")]
        (OUT / f"{name}.jsonl").write_text(
            clean("\n".join(json.dumps(r, ensure_ascii=False) for r in recs if r) + "\n"), encoding="utf-8")

    modes = RAW / "t1_modes_summary.json"
    if modes.exists():
        (OUT / "modes.json").write_text(clean(modes.read_text()), encoding="utf-8")

    # One row per run, and the detector tally over every tool call of every run.
    rows, tally = {}, {"calls": 0, "refused": 0, "refused_in_result_denials": 0, "refused_with_denied_event": 0,
                       "refused_text_recognised": 0, "ran_but_flagged": 0, "by_kind": {}}
    for sfile in sorted(RAW.glob("t[23]*_summary.json")):
        for case, row in json.loads(sfile.read_text()).items():
            run = sfile.name.replace("_summary.json", "") + "_" + case

            class C:
                events = [(r["_t"], r["ev"]) for r in load(RAW / f"{run}.jsonl") if "ev" in r]
            calls = analyse(C)["calls"]
            for call in calls:
                tally["calls"] += 1
                # ground truth: the tool result the agent got says the call was refused
                refused = call["is_error"] and call["text_kind"] is not None
                if refused:
                    tally["refused"] += 1
                    tally["refused_in_result_denials"] += call["in_result_denials"]
                    tally["refused_with_denied_event"] += call["in_denied_events"]
                    tally["refused_text_recognised"] += call["text_kind"] == call["kind"]
                    tally["by_kind"][call["kind"]] = tally["by_kind"].get(call["kind"], 0) + 1
                elif call["in_result_denials"] or call["in_denied_events"]:
                    tally["ran_but_flagged"] += 1
            rows[run] = {
                "expect": row["expect"],
                "mode_reported": row["mode_reported"],
                "calls": [{"tool": c["tool"],
                           "input": (c["input"] or {}).get("command") or (c["input"] or {}).get("file_path"),
                           "refused_by": c["kind"],
                           "text": c["text"][:240] if c["is_error"] else None} for c in calls],
                "denied_events": [{k: d.get(k) for k in ("tool_name", "decision_reason_type", "decision_reason")}
                                  for d in row["denied_events"]],
                "denials_on_each_result": row.get("denials_per_result", [len(row["result_denials"])]),
                "changed_on_disk": row["changed_on_disk"],
                "seconds": row.get("seconds"),
                "exit": row["exit"],
                "hung": row["hung"],
                "final_text": [((x or {}).get("result") or "")[:400] for x in row.get("results", [row.get("result")])],
            }
    (OUT / "summary.json").write_text(clean(json.dumps(rows, indent=1, ensure_ascii=False)), encoding="utf-8")
    print(json.dumps(tally, indent=1))


if __name__ == "__main__":
    main()
