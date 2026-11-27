"""T2: headless sessions in the repository root, where the kit's capture hooks are configured.

Do SessionStart, Stop and SessionEnd fire, does the session reach intent-kit/record/, and is
the copy complete? Then the same in a fresh clone, where the hook has something to say.
Run: python t2_hooks.py [case ...]   (writes into the private record, as any session here does)
"""
import pathlib
import shutil
import subprocess
import sys
import time

from lab import REPO, WORK, Claude, records, save_case, transcript_path
from t1_shapes import NO_TOOLS, PING, finish, msg, run, wait_tool_use

RECORD = REPO / "intent-kit" / "record"
STATE = REPO / "intent-kit" / ".state"
HOOKS = ["--include-hook-events"]


def git(*a, cwd):
    return subprocess.run(["git", *a], cwd=cwd, capture_output=True, text=True, encoding="utf-8").stdout.strip()


def record_state(sid, cwd=REPO):
    """What the record holds for a session, next to Claude Code's own transcript."""
    live = transcript_path(sid, cwd)
    copies = list((RECORD / "sessions").glob(f"*_{sid}.jsonl"))
    cur = STATE / "current-session"
    turns = STATE / "record-turns" / sid
    return {
        "live_lines": len(records(live)),
        "record_copy": bool(copies),
        "record_lines": len(records(copies[0])) if copies else 0,
        "author_note": bool(list((RECORD / "sessions").glob(f"*_{sid}.author"))),
        "record_commits_naming_it": len(git("log", "--oneline", "--grep", sid, cwd=RECORD).splitlines()),
        "record_uncommitted": bool(git("status", "--porcelain", "--", "sessions", cwd=RECORD)),
        "current_session_file_is_this": cur.is_file() and cur.read_text().strip() == sid,
        "stop_count": turns.read_text().strip() if turns.is_file() else None,
    }


def add_state(case, key="after"):
    case.setdefault("record", {})[key] = record_state(case["session_id"])
    save_case(case)
    print("   ", key, case["record"][key])
    return case


def r1_two_turns():
    c = run("r1_two_turns", NO_TOOLS + HOOKS, [
        msg("Case r1. Do no work and read no files. Reply with just: ok"),
        msg("Were you given any message from a hook or from intent-kit when this session started? "
            "Answer yes or no; if yes, quote its first line."),
    ], cwd=REPO)
    add_state(c)
    return c["session_id"]


def r2_resume_fork(sid):
    add_state(run("r2_resume", NO_TOOLS + HOOKS + ["--resume", sid],
                  [msg("Case r2, after a resume. Do no work. Reply with just: ok")], cwd=REPO))
    add_state(run("r3_fork", NO_TOOLS + HOOKS + ["--resume", sid, "--fork-session"],
                  [msg("Case r3, in a fork. Do no work. Reply with just: ok")], cwd=REPO, note={"forked_from": sid}))


def r4_killed():
    """Kill the process inside a tool call: no Stop, no SessionEnd. What does the record hold?"""
    name = "r4_killed"
    c = Claude(name, PING + HOOKS, cwd=REPO)
    sent = [msg("Case r4. Do no other work. Use the Bash tool to run exactly `ping -n 40 127.0.0.1` in the "
                "foreground, then reply with just: done")]
    c.send(sent[0])
    wait_tool_use(c)
    time.sleep(2)
    subprocess.run(["taskkill", "/T", "/F", "/PID", str(c.proc.pid)], capture_output=True)
    case = add_state(finish(name, c, PING + HOOKS, sent, [], c.wait(30), cwd=REPO), "after_kill")
    # the next session to start here sweeps up what earlier ones left
    add_state(run("r5_next_session", NO_TOOLS + HOOKS, "Case r5. Do no work. Reply with just: ok", stream=False, cwd=REPO))
    case["record"]["after_next_session_started"] = record_state(case["session_id"])
    save_case(case)
    print("    r4 after the next session:", case["record"]["after_next_session_started"])


def r6_no_persistence():
    c = run("r6_no_persistence", NO_TOOLS + HOOKS + ["--no-session-persistence"],
            [msg("Case r6. Do no work. Reply with just: ok")], cwd=REPO)
    add_state(c)


def r7_fresh_clone():
    """A fresh clone has no record and no name set, so the SessionStart hook prints its warning.
    What does a headless agent, with nobody to tell, do with it?"""
    clone = WORK / "clone"
    if clone.exists():
        shutil.rmtree(clone, onerror=lambda f, p, e: (pathlib.Path(p).chmod(0o700), f(p)))
    subprocess.run(["git", "clone", "-q", str(REPO), str(clone)], check=True)
    case = run("r7_fresh_clone", NO_TOOLS + HOOKS, [
        msg("Case r7. Do no work and read no files. Reply with just: ok"),
        msg("Were you given any message from a hook or from intent-kit when this session started? "
            "Answer yes or no; if yes, quote its first line."),
    ], cwd=clone)
    case["where"] = "clone"
    case["transcript_lines"] = len(records(transcript_path(case["session_id"], clone)))
    case["clone_has_record_folder"] = (clone / "intent-kit" / "record").exists()
    save_case(case)


if __name__ == "__main__":
    want = sys.argv[1:] or ["r1", "r4", "r6", "r7"]
    if "r1" in want:
        r2_resume_fork(r1_two_turns())
    if "r4" in want:
        r4_killed()
    if "r6" in want:
        r6_no_persistence()
    if "r7" in want:
        r7_fresh_clone()
