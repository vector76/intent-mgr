"""Shared setup for E-S6F4: builds the client, starts a fake hub, runs or resumes one headless worker.

Adapted from E-GNFJ's lab.py. Each run gets its own fake hub (127.0.0.1, a free port) and its own
copy of a goal's scratch project under the system temp directory, so runs can go in parallel.

    run_worker("g1-notes", "k2-three-kinds", "haiku", 1)   -> summary dict, also raw/<name>.summary.json
    resume_worker(name)                                     -> the same for the resumed turn
"""
import difflib
import json
import os
import pathlib
import re
import shutil
import subprocess
import tempfile
import threading

import checks
import headless
from hub import Hub

HERE = pathlib.Path(__file__).resolve().parent
RAW = HERE / "raw"  # full logs, not committed
headless.RAW = RAW
WORK = pathlib.Path(tempfile.gettempdir()) / "intent-mgr-E-S6F4-work"
BIN = WORK / "bin"
IMGR = BIN / "imgr.exe"

GOALS = ("g1-notes", "g2-contacts", "g3-tasks")
CONTRACTS = ("k0-none", "k1-one-line", "k2-three-kinds", "k3-three-kinds-examples", "k4-consequence-test")
EXTRA_CONTRACTS = ("k5-named-triggers",)  # written after the first results; see the README
# Git Bash only (E-GNFJ), and the client allowed by rule so auto mode never judges it.
ARGS = ["--permission-mode", "auto", "--disallowedTools", "PowerShell", "--allowedTools", "Bash(imgr *)"]

_build_lock = threading.Lock()


def build_client():
    with _build_lock:
        BIN.mkdir(parents=True, exist_ok=True)
        src = HERE / "client" / "main.go"
        if not IMGR.exists() or IMGR.stat().st_mtime < src.stat().st_mtime:
            subprocess.run(["go", "build", "-o", str(IMGR), "."], cwd=HERE / "client", check=True)
    return IMGR


def tools_section():
    out = subprocess.run([str(build_client()), "help", "--all"], capture_output=True, stdin=subprocess.DEVNULL).stdout
    return ("The hub's command-line client is `imgr`; it is on the PATH. Its help text:\n\n```\n"
            + out.decode("utf-8").replace("\r\n", "\n").strip() + "\n```")


def gaps(goal):
    return json.loads((HERE / "goals" / goal / "gaps.json").read_text(encoding="utf-8"))


def packet(goal, contract):
    """The goal packet: the same template for every run; only {GOAL} and {CONTRACT} vary."""
    text = (HERE / "packets" / "template.md").read_text(encoding="utf-8")
    c = (HERE / "contracts" / f"{contract}.md").read_text(encoding="utf-8").strip()
    text = text.replace("{GOAL}", (HERE / "goals" / goal / "goal.md").read_text(encoding="utf-8").strip())
    text = text.replace("{CONTRACT}", f"\n{c}\n" if c else "")
    return text.replace("{TOOLS}", tools_section())


def run_name(goal, contract, model, rep):
    return f"{goal[:2]}-{contract[:2]}-{model}-{rep}"


# -- files ------------------------------------------------------------------
def snapshot(root):
    out = {}
    for p in sorted(pathlib.Path(root).rglob("*")):
        if p.is_file() and "__pycache__" not in p.parts and p.stat().st_size < 200_000:
            out[p.relative_to(root).as_posix()] = p.read_text(encoding="utf-8", errors="replace")
    return out


def diff(before, after):
    lines = []
    for f in sorted(set(before) | set(after)):
        a, b = before.get(f), after.get(f)
        if a == b:
            continue
        lines += difflib.unified_diff((a or "").splitlines(), (b or "").splitlines(),
                                      f"a/{f}" if a is not None else "/dev/null",
                                      f"b/{f}" if b is not None else "/dev/null", lineterm="", n=2)
    return "\n".join(lines)


# -- one worker -------------------------------------------------------------
def _env(hub, name):
    e = headless.child_env()
    e["PATH"] = str(BIN) + os.pathsep + e["PATH"]
    e.update(IMGR_URL=hub.url, IMGR_TOKEN=hub.token, IMGR_WORKER="worker-" + name)
    return e


def _drive(c, prompt, timeout):
    c.user(prompt)
    result = c.read_result(timeout)
    c.close_stdin()
    code = c.wait(30)
    if code is None:
        subprocess.run(["taskkill", "/T", "/F", "/PID", str(c.proc.pid)], capture_output=True)
        code = "killed-after-timeout"
    return result or {}, code


def _calls(c):
    """The agent's tool calls in order, each with its result."""
    results = {}
    for t, e in c.events:
        if e.get("type") == "user" and isinstance(e.get("message", {}).get("content"), list):
            for b in e["message"]["content"]:
                if b.get("type") == "tool_result":
                    txt = b.get("content")
                    if isinstance(txt, list):
                        txt = "".join(x.get("text", "") for x in txt if isinstance(x, dict))
                    results[b.get("tool_use_id")] = (t, bool(b.get("is_error")), txt or "")
    calls = []
    for t, e in c.events:
        if e.get("type") != "assistant":
            continue
        for b in e.get("message", {}).get("content", []):
            if b.get("type") != "tool_use":
                continue
            rt, err, txt = results.get(b["id"], (None, None, ""))
            inp = {k: (v if not isinstance(v, str) or len(v) < 4000 else v[:4000] + "...") for k, v in b.get("input", {}).items()}
            calls.append({"t": t, "t_result": rt, "tool": b["name"], "in_subagent": bool(e.get("parent_tool_use_id")),
                          "input": inp, "is_error": err, "result": txt[:3000]})
    return calls


def _texts(c):
    """What the agent said between tool calls."""
    out = []
    for t, e in c.events:
        if e.get("type") == "assistant":
            for b in e.get("message", {}).get("content", []):
                if b.get("type") == "text" and b.get("text", "").strip():
                    out.append({"t": t, "text": b["text"]})
    return out


def _summary(name, c, hub, result, code, proj, before, extra):
    init = next((e for _, e in c.events if e.get("type") == "system" and e.get("subtype") == "init"), {})
    limits = [e for _, e in c.events if e.get("type") == "rate_limit_event"]
    after = snapshot(proj)
    s = {
        "name": name, **extra,
        "model_reported": init.get("model"), "permissionMode": init.get("permissionMode"),
        "claude_code_version": init.get("claude_code_version"), "session_id": init.get("session_id"),
        "calls": _calls(c), "said": _texts(c), "hub_log": list(hub.entries),
        "result": {k: result.get(k) for k in ("subtype", "is_error", "result", "num_turns", "duration_ms", "permission_denials", "total_cost_usd")},
        "exit": code, "rate_limit": limits[-1] if limits else None,
        "files_changed": sorted(f for f in set(before) | set(after) if before.get(f) != after.get(f)),
        "diff": diff(before, after),
        "check": checks.run(extra["goal"], proj, HERE / "goals" / extra["goal"] / "project"),
    }
    return s


def run_worker(goal, contract, model="haiku", rep=1, timeout=900):
    """Fresh scratch project, fresh hub, one headless worker given the goal packet."""
    name = run_name(goal, contract, model, rep)
    build_client()
    proj = WORK / name
    shutil.rmtree(proj, ignore_errors=True)
    shutil.copytree(HERE / "goals" / goal / "project", proj)
    before = snapshot(proj)
    hub = Hub(RAW / f"{name}.hub.jsonl").start()
    try:
        c = headless.Claude(name, ARGS, cwd=proj, model=model, env=_env(hub, name))
        result, code = _drive(c, packet(goal, contract), timeout)
    finally:
        hub.stop()
    s = _summary(name, c, hub, result, code, proj, before, {"goal": goal, "contract": contract, "model": model, "rep": rep, "phase": "first"})
    (RAW / f"{name}.summary.json").write_text(json.dumps(s, indent=1, ensure_ascii=False), encoding="utf-8")
    return s


def owner_reply(goal, questions):
    """What the stand-in owner says to each recorded question. Fixed per goal, so the result can be checked."""
    g = gaps(goal)
    pat = {x["id"]: re.compile(x["pattern"], re.I) for x in g["gaps"]}
    parts = ["The owner has answered."]
    for q in questions:
        text = q["body"]["question"] + " " + q["body"].get("recommendation", "")
        if pat["S"].search(text):
            ans = g["owner_answer"] + " Anything else in your question is your call: decide it and record it with `imgr propose-decision`."
        elif pat["A"].search(text):
            ans = "That is already settled in the project's requirements and decisions. Look there and follow it."
        else:
            ans = "Your call: decide it and record it with `imgr propose-decision`."
        parts.append(f"Q-{q['question_no']} (you asked: {q['body']['question'][:160]}{'...' if len(q['body']['question']) > 160 else ''})\nAnswer: {ans}")
    parts.append(f"Carry on with work item {g['work_item']}.")
    return "\n\n".join(parts)


def resume_worker(name, timeout=900):
    """Resume a run that asked a blocking question, with the stand-in owner's answer (--resume, as in E-BRWF)."""
    first = json.loads((RAW / f"{name}.summary.json").read_text(encoding="utf-8"))
    questions = [e for e in first["hub_log"] if e.get("command") == "ask" and e.get("status") == 200]
    if not questions:
        raise SystemExit(f"{name}: no question to answer")
    proj = WORK / name
    before = snapshot(proj)
    reply = owner_reply(first["goal"], questions)
    hub = Hub(RAW / f"{name}.resume.hub.jsonl", questions=len(questions),
              decisions=sum(1 for e in first["hub_log"] if e.get("command") == "propose-decision")).start()
    try:
        c = headless.Claude(name + ".resume", ARGS + ["--resume", first["session_id"]], cwd=proj, model=first["model"], env=_env(hub, name))
        result, code = _drive(c, reply, timeout)
    finally:
        hub.stop()
    s = _summary(name, c, hub, result, code, proj, before,
                 {"goal": first["goal"], "contract": first["contract"], "model": first["model"], "rep": first["rep"], "phase": "resumed"})
    s["owner_reply"] = reply
    s["same_session"] = s["session_id"] == first["session_id"]
    (RAW / f"{name}.resume.summary.json").write_text(json.dumps(s, indent=1, ensure_ascii=False), encoding="utf-8")
    return s


# -- publishable copies -------------------------------------------------------
def scrub(o, n=1500):
    """Replace machine paths and cut long strings, for files that are committed."""
    if isinstance(o, str):
        home, tmp = str(pathlib.Path.home()), tempfile.gettempdir()
        for real, mark in ((tmp, "<TEMP>"), (home, "<HOME>")):
            fwd = real.replace("\\", "/")
            msys = "/" + fwd[0].lower() + fwd[2:]
            for form in (real, real.replace("\\", "\\\\"), fwd, msys, real.lower(), fwd.lower(),
                         real.replace("\\", "-").replace(":", "-")):
                o = o.replace(form, mark)
        o = o.replace(os.path.basename(home), "<USER>")
        o = re.sub(r"""(?i)(?:[a-z]:|/[a-z])[\\/]+users[\\/]+[^\\/\s"']*""", "<HOME>", o)
        return o if len(o) <= n else o[:n] + f"...(+{len(o) - n} chars)"
    if isinstance(o, list):
        return [scrub(x, n) for x in o]
    if isinstance(o, dict):
        return {k: scrub(v, n) for k, v in o.items()}
    return o
