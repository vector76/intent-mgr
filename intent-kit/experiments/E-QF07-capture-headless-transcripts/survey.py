"""Survey every transcript this project's sessions and experiments left on this machine.

For each record typed "user" and each queued message: what shape is it, and does the kit's
extractor list its text as a human message? Structure only; no message text is written.
Writes samples/survey.json and prints the shapes.
"""
import collections
import json
import pathlib

from lab import SAMPLES, kind, listed, records, user_shape

root = pathlib.Path.home() / ".claude" / "projects"
files = [f for f in root.rglob("*.jsonl") if "intent-mgr" in f.parts[len(root.parts)]]
kinds = collections.defaultdict(collections.Counter)
shapes = collections.Counter()
n_files = collections.Counter()
versions = collections.Counter()


def text_of(r):
    c = (r.get("message") or {}).get("content") if r.get("type") == "user" else r.get("content")
    if isinstance(c, list):
        c = "\n".join(b.get("text", "") for b in c if isinstance(b, dict) and b.get("type") == "text")
    return c if isinstance(c, str) else ""


for f in files:
    recs = records(f)
    entry = next((r["entrypoint"] for r in recs if r.get("entrypoint")), "?")
    where = "subagent file" if "subagents" in f.parts else "session file"
    group = f"{entry}, {where}"
    n_files[group] += 1
    versions.update({r["version"] for r in recs if r.get("version")})
    got = {t for _, _, t in listed(f)}
    for r in recs:
        kinds[group][kind(r)] += 1
        if r.get("type") == "user" or kind(r) == "queue-operation/enqueue":
            s = user_shape(r)
            if s["content"] == "NoneType":
                continue
            t = text_of(r)
            s["extractor_lists_it"] = bool(t) and (t in got or any(p in got for p in t.split("\n")))
            shapes[json.dumps({"in": group, **s}, sort_keys=True)] += 1

out = {
    "transcripts": dict(n_files),
    "claude_code_versions": sorted(versions),
    "record_kinds": {g: dict(sorted(c.items())) for g, c in sorted(kinds.items())},
    "user_typed_shapes": [dict(json.loads(k), count=n) for k, n in sorted(shapes.items())],
}
SAMPLES.mkdir(exist_ok=True)
(SAMPLES / "survey.json").write_text(json.dumps(out, indent=1) + "\n", encoding="utf-8")
print(out["transcripts"], out["claude_code_versions"])
for s in out["user_typed_shapes"]:
    print(f"{s['count']:4} {'LISTED' if s['extractor_lists_it'] else '      '} {s['in']:30} {s['type']:24} {s['content']:50} "
          f"flags={s['flags']} origin={s['origin.kind']} promptSource={s['promptSource']}")
