"""T3: interrupting a run in progress on Windows, and resuming afterwards.

Each case starts a run that is busy in a foreground tool call (`ping -n 40` in
the Bash tool; a bare `sleep 40` is refused by the Bash tool itself),
waits until the tool_use event is seen, then interrupts in a different way:
  a. an `interrupt` control request on stdin
  b. closing stdin
  c. killing the process (TerminateProcess)
  d. CTRL_BREAK_EVENT to the process group
  e. `taskkill /T /F` (kills the process tree)
After each, the session is resumed with a one-line question.

Usage: python t3_interrupt.py [a b c d e]
"""
import json
import os
import signal
import subprocess
import sys
import time

from headless import Claude, result_summary, transcript_path, transcript_summary

SLEEP = 40
ARGS = ["--allowedTools", "Bash(ping:*)"]
PROMPT = (
    f"Use the Bash tool to run exactly `ping -n {SLEEP} 127.0.0.1` in the foreground "
    "(not in the background, tool timeout 60000). Then reply: done"
)
out = {}


def start(name, **kw):
    c = Claude(name, ARGS, **kw)
    c.user(PROMPT)
    ev = c.read_until(
        lambda e: e.get("type") == "assistant"
        and any(b.get("type") == "tool_use" for b in e["message"].get("content", [])),
        90,
    )
    if not ev:
        raise SystemExit(f"{name}: never saw a tool_use; kinds={c.kinds()} stderr={c.stderr[-3:]}")
    time.sleep(3)  # let the sleep get going
    return c


def sleepers():
    """Count leftover `ping` processes (orphans of an interrupted run)."""
    r = subprocess.run(["tasklist", "/FI", "IMAGENAME eq PING.EXE", "/FO", "CSV", "/NH"], capture_output=True, text=True)
    return sum(1 for l in r.stdout.splitlines() if l.lower().startswith('"ping.exe"'))


def resume(name, sid):
    c = Claude(name, ["--tools", "", "--resume", sid])
    c.user("In one short sentence: what happened to the ping command?")
    # a resumed session can first emit a result that belongs to a leftover
    # background task (origin.kind == "task-notification"); skip those
    r = c.read_until(lambda e: e.get("type") == "result" and not e.get("origin"), 120)
    c.close_stdin()
    code = c.wait(30)
    return {"result": result_summary(r), "event_kinds": c.kinds(), "exit_code": code, "same_id": c.session_ids() == [sid], "stderr": c.stderr[-3:]}


def tail_types(sid, cwd, n=8):
    t = transcript_summary(transcript_path(sid, cwd))
    return {"lines": t.get("lines"), "last_types": t.get("types", [])[-n:]}


def case_a():
    c = start("t3a_control_interrupt")
    sid = c.session_ids()[0]
    n = len(c.events)
    t = time.time()
    c.interrupt()
    r = c.read_result(60)
    o = {
        "seconds_to_result": round(time.time() - t, 2),
        "events_after_interrupt": c.kinds()[n:],
        "control_response": next((e for _, e in c.events[n:] if e.get("type") == "control_response"), None),
        "result": result_summary(r),
        "alive_after": c.alive(),
        "ping_processes_after": sleepers(),
    }
    # same process, next turn
    c.user("Reply with just: still here")
    o["next_turn_same_process"] = result_summary(c.read_result(60))
    o["ping_processes_after_next_turn"] = sleepers()
    c.close_stdin()
    o["exit_code"] = c.wait(30)
    o["transcript_tail"] = tail_types(sid, c.cwd)
    o["resume"] = resume("t3a_resume", sid)
    return o


def case_b():
    c = start("t3b_close_stdin")
    sid = c.session_ids()[0]
    n = len(c.events)
    t = time.time()
    c.close_stdin()
    code = c.wait(SLEEP + 60)
    o = {
        "exit_code": code,
        "seconds_to_exit": round(time.time() - t, 2),
        "events_after_close": c.kinds()[n:],
        "result": result_summary(next((e for _, e in c.events if e.get("type") == "result"), None)),
        "stderr": c.stderr[-3:],
    }
    if code is None:
        c.proc.kill()
    o["transcript_tail"] = tail_types(sid, c.cwd)
    o["resume"] = resume("t3b_resume", sid)
    return o


def case_c():
    c = start("t3c_kill")
    sid = c.session_ids()[0]
    n = len(c.events)
    c.proc.kill()  # TerminateProcess on Windows
    code = c.wait(30)
    time.sleep(1)
    o = {
        "exit_code": code,
        "events_after_kill": c.kinds()[n:],
        "ping_processes_right_after": sleepers(),
        "transcript_tail": tail_types(sid, c.cwd),
        "stderr": c.stderr[-3:],
    }
    time.sleep(5)
    o["ping_processes_5s_later"] = sleepers()
    o["resume"] = resume("t3c_resume", sid)
    o["transcript_tail_after_resume"] = tail_types(sid, c.cwd, 12)
    return o


def case_d():
    while sleepers():
        time.sleep(2)
    c = start("t3d_ctrl_break", new_group=True)
    sid = c.session_ids()[0]
    n = len(c.events)
    t = time.time()
    os.kill(c.proc.pid, signal.CTRL_BREAK_EVENT)
    code = c.wait(SLEEP + 60)
    time.sleep(1)
    o = {
        "exit_code": code,
        "seconds_to_exit": round(time.time() - t, 2),
        "events_after_break": c.kinds()[n:],
        "result": result_summary(next((e for _, e in c.events[n:] if e.get("type") == "result"), None)),
        "ping_processes_after": sleepers(),
        "stderr": c.stderr[-3:],
    }
    if code is None:
        c.proc.kill()
    o["transcript_tail"] = tail_types(sid, c.cwd)
    o["resume"] = resume("t3d_resume", sid)
    return o


def case_e():
    while sleepers():  # wait out orphans of earlier cases so the count means something
        time.sleep(2)
    c = start("t3e_taskkill_tree")
    sid = c.session_ids()[0]
    before = sleepers()
    tk = subprocess.run(["taskkill", "/T", "/F", "/PID", str(c.proc.pid)], capture_output=True, text=True)
    code = c.wait(30)
    time.sleep(1)
    o = {
        "ping_processes_before": before,
        "taskkill_exit": tk.returncode,
        "exit_code": code,
        "ping_processes_after": sleepers(),
        "transcript_tail": tail_types(sid, c.cwd),
    }
    o["resume"] = resume("t3e_resume", sid)
    return o


cases = {"a": case_a, "b": case_b, "c": case_c, "d": case_d, "e": case_e}
for k in sys.argv[1:] or list(cases):
    out[k] = cases[k]()
    print(json.dumps({k: out[k]}, indent=1), flush=True)
