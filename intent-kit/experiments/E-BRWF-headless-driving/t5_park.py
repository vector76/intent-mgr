"""T5: park a session at a question, for experiment E-1H5F to resume later.

Runs in the repository root (as a hub worker would), so the project's hooks and
CLAUDE.md apply. The session is given a few checkable facts, asked to put one
question to the owner, and then the process is ended by closing stdin.
Writes parked-session.json next to this script. Each run parks a NEW session.
"""
import datetime
import json
import subprocess

from headless import HERE, MODEL, Claude, claude_exe, result_summary, transcript_path, transcript_summary

REPO = HERE.parents[2]
FACTS = {
    "tool_name": "larkspur",
    "output_file": "out-7391.json",
    "indent": "tabs",
    "ticket": "W-58",
}
PROMPT = (
    "This is a test of parking and resuming a session; do not use any tools. "
    "Pretend you are a worker on work item W-58: build a command-line tool called `larkspur` "
    "that converts CSV to JSON. Settled so far: the output file is named out-7391.json and it is "
    "indented with tabs. You have now reached a choice nothing covers: whether date columns are "
    "written as ISO 8601 or left as found. Ask the owner that one question, phrased by its "
    "consequences, with your recommendation, in under 60 words. Then stop and wait."
)

c = Claude("t5_park", ["--tools", ""], cwd=REPO)
c.user(PROMPT)
r = c.read_result(180)
c.close_stdin()
code = c.wait(60)
sid = c.session_ids()[0]
t = transcript_summary(transcript_path(sid, REPO))
version = subprocess.run([claude_exe(), "--version"], capture_output=True, text=True).stdout.strip()

parked = {
    "session_id": sid,
    "parked_at_utc": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
    "cwd": "repository root",
    "model": MODEL,
    "claude_version": version,
    "planted_facts": FACTS,
    "open_question": "date columns: ISO 8601 or left as found",
    "question_as_asked": (r or {}).get("result"),
    "exit_code": code,
    "transcript_lines_at_park": t.get("lines"),
    "resume_with": "claude -p --resume <session_id> --input-format stream-json --output-format stream-json --verbose",
}
(HERE / "parked-session.json").write_text(json.dumps(parked, indent=1) + "\n", encoding="utf-8")
print(json.dumps({"parked": parked, "result": result_summary(r), "event_kinds": c.kinds(), "stderr": c.stderr[-3:]}, indent=1))
