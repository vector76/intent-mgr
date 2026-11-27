"""T3: does the kit's "already captured" mark (*) survive a resume and a fork?

Works in a throwaway clone of this repository so no intent entry is made here: captures
messages from the s5 base session (t1_shapes.py) with the kit's own tool, then lists the
base session (which was resumed twice) and its two forks.
"""
import json
import pathlib
import shutil
import subprocess
import sys

from lab import CASES, REPO, SAMPLES, WORK, transcript_path

clone = WORK / "marks-clone"
if clone.exists():
    shutil.rmtree(clone, onerror=lambda f, p, e: (pathlib.Path(p).chmod(0o700), f(p)))
subprocess.run(["git", "clone", "-q", str(REPO), str(clone)], check=True)
for k, v in (("user.name", "E-QF07 test"), ("user.email", "test@example.invalid")):
    subprocess.run(["git", "config", k, v], cwd=clone, check=True)
tool = clone / "intent-kit" / "tools" / "extract_human_messages.py"
cases = json.loads(CASES.read_text(encoding="utf-8"))
base = transcript_path(cases["s5a_chosen_id"]["session_id"], WORK)
forks = {n: transcript_path(cases[n]["session_id"], WORK) for n in ("s5c_fork", "s5d_fork_chosen_id")}


def kit(*args):
    r = subprocess.run([sys.executable, str(tool), *args], cwd=clone, capture_output=True, text=True, encoding="utf-8")
    return (r.stdout + r.stderr).rstrip()


def marks(path):
    """[(number, mark, start of text)] from --list."""
    rows = []
    for line in kit(str(path), "--list").splitlines():
        if len(line) > 4 and line[:3].strip().isdigit():
            rows.append([int(line[:3]), line[3], line[26:66]])
    return rows


out = {"before": {"base": marks(base)}}
# message 1 as typed; message 2 with a light edit (as a redaction or a dictation cleanup would be)
out["capture_1_verbatim"] = kit(str(base), "--slug", "qf07-test-verbatim", "--msg", "1", "--author", "Test")[-200:]
edited = WORK / "edited.txt"
edited.write_text("Case s5b, after a resume. What is the [redacted] word? One word.\n", encoding="utf-8")
out["capture_2_edited"] = kit(str(base), "--slug", "qf07-test-edited", "--msg", "2", "--author", "Test",
                              "--edited-file", str(edited), "--edit-note", "one word redacted")[-200:]
out["after"] = {"base (resumed twice)": marks(base), **{n: marks(p) for n, p in forks.items()}}
(SAMPLES / "marks.json").write_text(json.dumps(out, indent=1) + "\n", encoding="utf-8")
print(json.dumps(out, indent=1))
