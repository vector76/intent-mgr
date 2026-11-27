"""Write samples/records.jsonl: one trimmed example of each transcript record that matters here.

Strings are cut short, home paths and account identifiers removed. The texts are this
experiment's own test prompts or text written by Claude Code itself.
"""
import json

from lab import CASES, SAMPLES, WORK, kind, records, transcript_path, trim

cases = json.loads(CASES.read_text(encoding="utf-8"))
DROP = ("cwd", "version", "gitBranch", "userType", "entrypoint", "rendered", "slug", "dataFlowOn")
picks = [  # (case, label, test on a record)
    ("s3_extra_fields", "a turn as the hub would send it: no origin, promptSource sdk",
     lambda r: r.get("type") == "user" and r.get("turnOrigin") == "sdk"),
    ("s3_extra_fields", "a turn whose stdin line carried origin kind human and a chosen uuid",
     lambda r: r.get("type") == "user" and (r.get("origin") or {}).get("kind") == "human"),
    ("s3_extra_fields", "a turn whose stdin line carried isSynthetic true",
     lambda r: r.get("type") == "user" and r.get("isMeta")),
    ("s3_extra_fields", "the queued copy every stdin turn gets (same shape for the synthetic one)",
     lambda r: kind(r) == "queue-operation/enqueue" and "isSynthetic" in str(r.get("content"))),
    ("s4_queued", "a turn sent while the agent was working: no user record, only this and the queue records",
     lambda r: kind(r) == "attachment/queued_command"),
    ("s11_queued_with_origin", "the same, when the stdin line carried origin kind human and a chosen uuid",
     lambda r: kind(r) == "attachment/queued_command"),
    ("s4_queued", "its removal from the queue", lambda r: kind(r) == "queue-operation/remove"),
    ("s6a_interrupt", "the marker Claude Code writes after an interrupt",
     lambda r: r.get("type") == "user" and "interrupted" in json.dumps(r.get("message"))),
    ("s5c_fork", "a fork names its parent", lambda r: kind(r) == "derived-from"),
    ("s9_compact", "compaction boundary", lambda r: kind(r) == "system/compact_boundary"),
    ("s9_compact", "compaction summary, typed user", lambda r: r.get("isCompactSummary")),
    ("s9_compact", "a slash command sent as a turn",
     lambda r: r.get("type") == "user" and "<command-name>" in str((r.get("message") or {}).get("content"))),
    ("r7_fresh_clone", "SessionStart hook output that reached the agent's context",
     lambda r: kind(r) == "attachment/hook_success" and (r["attachment"].get("hookEvent") == "SessionStart")),
    ("r7_fresh_clone", "what ran at the end of a turn", lambda r: kind(r) == "system/stop_hook_summary"),
]
lines = []
for case, label, test in picks:
    c = cases[case]
    cwd = WORK / "clone" if c["where"] == "clone" else WORK
    for r in records(transcript_path(c["session_id"], cwd)):
        if test(r):
            r = {k: v for k, v in trim(r, 110).items() if k not in DROP}
            if "hookInfos" in r:  # other hooks on this machine are the owner's business
                r["hookInfos"] = [h if "intent-kit" in h.get("command", "") else {"command": "<a user-level hook>"}
                                  for h in r["hookInfos"] if isinstance(h, dict)]
            lines.append(json.dumps({"_case": case, "_what": label, "record": r}, ensure_ascii=False))
            break
    else:
        lines.append(json.dumps({"_case": case, "_what": label, "record": None}))
(SAMPLES / "records.jsonl").write_text("\n".join(lines) + "\n", encoding="utf-8")
print(len(lines), "records;", sum('"record": null' in l for l in lines), "not found")
