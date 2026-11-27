"""T1: headless sessions in a scratch directory (no hooks, no CLAUDE.md). What reaches the transcript?

Each case notes exactly what was written to stdin, so check_cases.py can compare it with
what the kit's extractor lists. Run: python t1_shapes.py [case ...]
"""
import subprocess
import sys
import time
import uuid

from lab import Claude, WORK, save_case, transcript_path

NO_TOOLS = ["--tools", ""]
PING = ["--allowedTools", "Bash(ping:*)"]


def msg(text, **extra):
    return {"type": "user", "message": {"role": "user", "content": text}, **extra}


def run(name, args, lines, stream=True, cwd=None, note=None, wait_each=True):
    """Send each line as one turn and wait for its result. `lines`: stdin objects, or one text."""
    c = Claude(name, args, cwd=cwd, stream_input=stream)
    results = []
    if stream:
        for obj in lines:
            c.send(obj)
            if wait_each:
                r = c.read_result(180)
                results.append(r and {k: r.get(k) for k in ("subtype", "is_error", "num_turns")})
    else:
        c.send_raw(lines)
    c.close_stdin()
    if not stream:
        r = c.read_result(180)
        results.append(r and {k: r.get(k) for k in ("subtype", "is_error", "num_turns")})
    code = c.wait(90)
    return finish(name, c, args, lines if stream else [lines], results, code, stream, cwd, note)


def finish(name, c, args, sent, results, code, stream=True, cwd=None, note=None, sid=None):
    ids = c.session_ids()
    sid = sid or (ids[0] if ids else None)
    case = {
        "name": name, "where": "repo" if cwd else "scratch", "args": args,
        "input": "stream-json" if stream else "text", "session_id": sid, "session_ids_seen": ids,
        "sent": sent, "results": results, "exit_code": code, "stderr": c.stderr[-3:],
        "transcript_exists": bool(sid) and transcript_path(sid, cwd or WORK).is_file(),
        "hooks": [{k: e.get(k) for k in ("subtype", "hook_event", "hook_name", "exit_code", "outcome", "stdout", "stderr")}
                  | {"t": t} for t, e in c.events if str(e.get("subtype", "")).startswith("hook_")],
        "note": note,
    }
    save_case(case)
    print(name, sid, "exit", code, results, "transcript:", case["transcript_exists"])
    return case


def wait_tool_use(c):
    return c.read_until(lambda e: e.get("type") == "assistant" and any(
        b.get("type") == "tool_use" for b in e["message"].get("content", [])), 90)


def s1_text():
    run("s1_text", NO_TOOLS, "Case s1. The code word is plum. Reply with just: ok", stream=False)


def s2_multiturn():
    run("s2_multiturn", NO_TOOLS, [
        msg("Case s2, turn 1. The code word is pear. Reply with just: ok"),
        msg([{"type": "text", "text": "Turn 2, sent as a list of text blocks. Reply with just: ok"}]),
        msg("<b>Turn 3</b> starts with an angle bracket, as pasted HTML or XML would. Reply with just: ok"),
        msg("Turn 4 has two parts.\n\n---\n\nThis is after a line of dashes. Reply with just: ok"),
        msg("yes"),
    ])


def s3_extra_fields():
    """Does anything the hub adds to the stdin line survive into the transcript?"""
    u1, u2 = str(uuid.uuid4()), str(uuid.uuid4())
    run("s3_extra_fields", NO_TOOLS + ["--replay-user-messages"], [
        msg("Case s3, turn 1: stdin line carries uuid, origin and a hub field. Reply with just: ok",
            uuid=u1, origin={"kind": "human"}, hub={"source": "owner", "inbox_item": "Q-1"}),
        msg("Turn 2: stdin line carries uuid and isMeta true. Reply with just: ok", uuid=u2, isMeta=True),
        msg("Turn 3: stdin line carries isSynthetic true and origin kind hub. Reply with just: ok",
            isSynthetic=True, origin={"kind": "hub"}),
        msg("Turn 4: stdin line carries promptSource hub and priority. Reply with just: ok",
            promptSource="hub", priority="next"),
    ], note={"uuids_sent": [u1, u2]})


def s4_queued():
    """Turns written to stdin while the agent is inside a tool call."""
    name = "s4_queued"
    c = Claude(name, PING)
    sent = [msg("Case s4. Use the Bash tool to run exactly `ping -n 8 127.0.0.1` in the foreground, "
                "then reply with just: done"),
            msg("Sent while you were working: the code word is fig. Do not reply to this yet."),
            msg("Also sent while you were working: what is the code word? One word.")]
    c.user(sent[0]["message"]["content"])
    wait_tool_use(c)
    time.sleep(1)
    c.send(sent[1])
    time.sleep(1)
    c.send(sent[2])
    results = []
    while True:  # collect every result until the stream goes quiet
        r = c.read_result(40)
        if not r:
            break
        results.append({k: r.get(k) for k in ("subtype", "is_error", "num_turns", "result")})
    c.close_stdin()
    finish(name, c, PING, sent, results, c.wait(60))


def s5_ids():
    """A hub-chosen session ID, then resume, fork, and fork with a chosen ID."""
    a, f2 = str(uuid.uuid4()), str(uuid.uuid4())
    run("s5a_chosen_id", NO_TOOLS + ["--session-id", a], "Case s5a. The code word is lime. Reply with just: ok",
        stream=False, note={"chosen": a})
    run("s5b_resume", NO_TOOLS + ["--resume", a], [msg("Case s5b, after a resume. What is the code word? One word.")])
    run("s5c_fork", NO_TOOLS + ["--resume", a, "--fork-session"],
        [msg("Case s5c, in a fork. Reply with just: ok")], note={"forked_from": a})
    run("s5d_fork_chosen_id", NO_TOOLS + ["--resume", a, "--fork-session", "--session-id", f2],
        [msg("Case s5d, in a fork with a chosen ID. Reply with just: ok")], note={"forked_from": a, "chosen": f2})
    run("s5e_resume_again", NO_TOOLS + ["--resume", a], "Case s5e, a second resume with text input. Reply with just: ok",
        stream=False)


def s6_interrupt():
    """Interrupt by control request, then another turn; and a killed process, then a resume."""
    ask = "Use the Bash tool to run exactly `ping -n 40 127.0.0.1` in the foreground, then reply with just: done"
    name = "s6a_interrupt"
    c = Claude(name, PING)
    sent = [msg("Case s6a. " + ask), msg("After the interrupt. Reply with just: ok")]
    c.send(sent[0])
    wait_tool_use(c)
    time.sleep(2)
    c.interrupt()
    r1 = c.read_result(30)
    c.send(sent[1])
    r2 = c.read_result(120)
    c.close_stdin()
    finish(name, c, PING, sent, [r and {k: r.get(k) for k in ("subtype", "is_error")} for r in (r1, r2)], c.wait(60))

    name = "s6b_killed"
    c = Claude(name, PING)
    sent = [msg("Case s6b. " + ask)]
    c.send(sent[0])
    wait_tool_use(c)
    time.sleep(2)
    subprocess.run(["taskkill", "/T", "/F", "/PID", str(c.proc.pid)], capture_output=True)
    case = finish(name, c, PING, sent, [], c.wait(30))
    run("s6c_resume_killed", NO_TOOLS + ["--resume", case["session_id"]],
        [msg("Case s6c, resuming the killed session. Reply with just: ok")])


def s7_no_persistence():
    run("s7_no_persistence", NO_TOOLS + ["--no-session-persistence"],
        [msg("Case s7. Reply with just: ok"), msg("Case s7, turn 2. Reply with just: ok")])


def s8_bare():
    run("s8_bare", NO_TOOLS + ["--bare"], "Case s8. Reply with just: ok", stream=False)


def s9_compact():
    run("s9_compact", NO_TOOLS, [
        msg("Case s9. The code word is quince. Reply with just: ok"),
        msg("/compact"),
        msg("After compaction. What is the code word? One word."),
    ])


def s10_same_words_twice():
    """The same short answer once as its own turn and once while the agent is working."""
    name = "s10_same_words_twice"
    c = Claude(name, PING)
    sent = [msg("Case s10. Reply with just: ok"), msg("yes"),
            msg("Use the Bash tool to run exactly `ping -n 8 127.0.0.1` in the foreground, then reply with just: done"),
            msg("yes")]
    results = []
    for m in sent[:2]:
        c.send(m)
        r = c.read_result(120)
        results.append(r and {k: r.get(k) for k in ("subtype", "is_error")})
    c.send(sent[2])
    wait_tool_use(c)
    time.sleep(1)
    c.send(sent[3])
    while True:
        r = c.read_result(40)
        if not r:
            break
        results.append({k: r.get(k) for k in ("subtype", "is_error")})
    c.close_stdin()
    finish(name, c, PING, sent, results, c.wait(60))


def s11_queued_with_origin():
    """Does origin kind human survive on a turn that is absorbed while the agent is working?"""
    name = "s11_queued_with_origin"
    u = str(uuid.uuid4())
    c = Claude(name, PING)
    sent = [msg("Case s11. Use the Bash tool to run exactly `ping -n 8 127.0.0.1` in the foreground, "
                "then reply with just: done"),
            msg("Sent while you were working, marked as the owner's. Do not reply to this.",
                uuid=u, origin={"kind": "human"})]
    c.send(sent[0])
    wait_tool_use(c)
    time.sleep(1)
    c.send(sent[1])
    results = []
    while True:
        r = c.read_result(40)
        if not r:
            break
        results.append({k: r.get(k) for k in ("subtype", "is_error")})
    c.close_stdin()
    finish(name, c, PING, sent, results, c.wait(60), note={"uuids_sent": [u]})


CASES = {f.__name__.split("_")[0]: f for f in
         (s1_text, s2_multiturn, s3_extra_fields, s4_queued, s5_ids, s6_interrupt, s7_no_persistence, s8_bare, s9_compact, s10_same_words_twice, s11_queued_with_origin)}

if __name__ == "__main__":
    for key in sys.argv[1:] or CASES:
        CASES[key]()
