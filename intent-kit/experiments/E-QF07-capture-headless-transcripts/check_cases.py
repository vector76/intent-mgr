"""Compare what each case sent with what the kit's extractor lists, and tally the records.

Reads raw/cases.json (written by t1_shapes.py and t2_hooks.py) and the transcripts in
Claude Code's own folders. Writes samples/cases.json (structure only) and prints a table.
"""
import collections
import json

from lab import CASES, REPO, SAMPLES, WORK, clean, kind, listed, records, transcript_path, user_shape


def text_of(obj):
    if isinstance(obj, str):
        return obj
    c = obj["message"]["content"]
    return c if isinstance(c, str) else "\n".join(b["text"] for b in c if b.get("type") == "text")


cases = json.loads(CASES.read_text(encoding="utf-8"))  # in the order the cases ran
total = collections.defaultdict(list)  # session id -> every text sent to it, over all its runs
at_fork = {}                           # fork case -> what its parent had been sent when it was forked
for name, c in cases.items():
    parent = (c.get("note") or {}).get("forked_from")
    if parent:
        at_fork[name] = list(total[parent])
    if c["session_id"]:
        total[c["session_id"]] += [text_of(s) for s in c["sent"]]

out = {}
for name, c in cases.items():
    sid = c["session_id"]
    cwd = {"repo": REPO, "clone": WORK / "clone"}.get(c["where"], WORK)
    path = transcript_path(sid, cwd) if sid else None
    recs = records(path) if path else []
    sent = [text_of(s) for s in c["sent"]]
    got = [t for _, _, t in listed(path)] if recs else []
    inherited = at_fork.get(name, [])
    parent = (c.get("note") or {}).get("forked_from")
    # the transcript is read as it is now: it should hold every run of this session (and, for a
    # fork, what the parent held when it was forked)
    expected = inherited + total[sid] if sid else sent
    shapes = collections.Counter()
    for r in recs:
        if r.get("type") == "user" or kind(r) == "queue-operation/enqueue":
            shapes[json.dumps(user_shape(r), sort_keys=True)] += 1
    row = {
        "where": c["where"], "args": [clean(a) for a in c["args"]], "input": c["input"],
        "exit_code": c["exit_code"], "results": c["results"],
        "transcript_exists": bool(recs), "transcript_lines": len(recs),
        "sessionIds_inside": sorted({r["sessionId"] for r in recs if r.get("sessionId")}) == [sid] if recs else None,
        "sent_this_run": len(sent), "expected_in_transcript": len(expected), "extractor_lists": len(got),
        "missing": [clean(t, 70) for t in expected if t not in got]
        + [clean(t, 70) + " (sent %d times, listed %d)" % (expected.count(t), got.count(t))
           for t in dict.fromkeys(expected) if 0 < got.count(t) < expected.count(t)],
        "extra": [clean(t, 70) for t in got if t not in expected],
        "order_ok": [t for t in got if t in expected] == [t for t in expected if t in got],
        "listed_twice": sorted({clean(t, 70) for t in got if got.count(t) > expected.count(t) > 0}),
        "record_kinds": dict(sorted(collections.Counter(kind(r) for r in recs).items())),
        "user_typed_shapes": [dict(json.loads(k), count=n) for k, n in sorted(shapes.items())],
        "hooks": [{k: (clean(v, 200) if isinstance(v, str) else v) for k, v in h.items()} for h in c.get("hooks", [])],
    }
    if c.get("record"):
        row["record"] = c["record"]
    if parent:
        row["forked_from"] = parent
        row["inherited_listed"] = sum(1 for t in got if t in inherited)
    out[name] = row
    flag = "OK " if not row["missing"] and not row["extra"] and row["order_ok"] and not row["listed_twice"] else "BAD"
    print(f"{flag} {name:22} lines={len(recs):3} expected={len(expected)} listed={len(got)}"
          + (f" missing={row['missing']}" if row["missing"] else "") + (f" extra={row['extra']}" if row["extra"] else "")
          + (f" twice={row['listed_twice']}" if row["listed_twice"] else ""))

SAMPLES.mkdir(exist_ok=True)
(SAMPLES / "cases.json").write_text(json.dumps(out, indent=1, ensure_ascii=False) + "\n", encoding="utf-8")
