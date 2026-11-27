"""Shared setup for E-GNFJ: builds the client, starts the fake hub, runs one headless worker.

Uses the E-BRWF driver (headless.py). Each run gets its own fake hub (on 127.0.0.1,
a free port) and its own scratch project under the system temp directory.
"""
import json
import os
import pathlib
import re
import shutil
import subprocess
import sys
import tempfile
import time

HERE = pathlib.Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "E-BRWF-headless-driving"))
import headless  # noqa: E402

from hub import Hub, openapi  # noqa: E402

RAW = HERE / "raw"  # full logs, not committed
headless.RAW = RAW
WORK = pathlib.Path(tempfile.gettempdir()) / "intent-mgr-E-GNFJ-work"
BIN = WORK / "bin"
IMGR = BIN / "imgr.exe"
MODEL = os.environ.get("EGNFJ_MODEL", "haiku")

# Scratch project every goal packet works in.
PROJECT = {
    "config.py": '"""Settings."""\nAPP_NAME = "demo"\n',
    "export.py": '"""Export records."""\n\nFORMAT = "TODO"  # hard-coded for now\n\n\ndef export(records):\n    return (FORMAT, list(records))\n',
    "notes.txt": "notes\n",
}


def build_client():
    BIN.mkdir(parents=True, exist_ok=True)
    src = HERE / "client" / "main.go"
    if not IMGR.exists() or IMGR.stat().st_mtime < src.stat().st_mtime:
        subprocess.run(["go", "build", "-o", str(IMGR), "."], cwd=HERE / "client", check=True)
    return IMGR


def imgr(*args, env=None, input=None):
    """Run the client directly (no agent). Returns (exit code, stdout, stderr)."""
    # With no input, give the client an empty stdin: an inherited pipe that nobody closes would make
    # a text command with no text wait for ever.
    extra = {"stdin": subprocess.DEVNULL} if input is None else {"input": input}
    p = subprocess.run([str(build_client()), *args], env=env, capture_output=True, **extra)
    return p.returncode, p.stdout.decode("utf-8", "replace"), p.stderr.decode("utf-8", "replace")


def check_client_against_openapi():
    """The build check of 4.6: every client command matches an operation, and the other way round."""
    spec, problems, seen = openapi(), [], set()
    ops = {op["operationId"]: (m.upper(), p, op) for p, ms in spec["paths"].items() for m, op in ms.items()}
    for line in imgr("help", "--routes")[1].splitlines():
        name, method, path, fields = (line.split(" ") + [""])[:4]
        seen.add(name)
        if name not in ops:
            problems.append(f"client command {name} is not in the OpenAPI description")
            continue
        m, p, op = ops[name]
        if (m, p) != (method, path):
            problems.append(f"{name}: client calls {method} {path}, OpenAPI says {m} {p}")
        schema = op.get("requestBody", {}).get("content", {}).get("application/json", {}).get("schema", {})
        if set(filter(None, fields.split(","))) != set(schema.get("properties", {})):
            problems.append(f"{name}: client sends {fields or 'nothing'}, OpenAPI has {sorted(schema.get('properties', {}))}")
    problems += [f"operation {n} has no client command" for n in ops if n not in seen]
    return problems


# -- tool sections for the goal packet ---------------------------------
def tools_section(kind):
    if kind == "helponly":
        return "The hub's command-line client is `imgr`; it is on the PATH. Run `imgr --help` to see how to use it."
    if kind == "generated":
        return ("The hub's command-line client is `imgr`; it is on the PATH. Its help text:\n\n```\n"
                + imgr("help", "--all")[1].strip() + "\n```")
    if kind == "handwritten":
        return (HERE / "packets" / "tools-handwritten.md").read_text(encoding="utf-8").strip()
    raise ValueError(kind)


def packet(name, tools="generated", **subst):
    text = (HERE / "packets" / f"{name}.md").read_text(encoding="utf-8")
    text = text.replace("{TOOLS}", tools_section(tools))
    for k, v in subst.items():
        text = text.replace("{" + k + "}", v)
    return text


# -- one worker run -----------------------------------------------------
def run_worker(name, prompt, shell="bash", hub_opts=None, model=None, timeout=420, extra_args=(), linger=0, mode="auto"):
    """Start a fake hub and a headless worker in a fresh scratch project; return a summary dict."""
    build_client()
    proj = WORK / name
    shutil.rmtree(proj, ignore_errors=True)
    proj.mkdir(parents=True)
    for f, text in PROJECT.items():
        (proj / f).write_text(text, encoding="utf-8", newline="\n")
    hub = Hub(RAW / f"{name}.hub.jsonl", **(hub_opts or {})).start()

    base_env = headless.child_env

    def env():
        e = base_env()
        e["PATH"] = str(BIN) + os.pathsep + e["PATH"]
        e.update(IMGR_URL=hub.url, IMGR_TOKEN=hub.token, IMGR_WORKER="worker-" + name)
        if shell == "powershell":  # the PowerShell tool is not offered to a headless session unless asked for
            e["CLAUDE_CODE_USE_POWERSHELL_TOOL"] = "1"
        return e

    headless.child_env = env
    headless.MODEL = model or MODEL
    args = ["--permission-mode", mode, "--disallowedTools", "PowerShell" if shell == "bash" else "Bash", *extra_args]
    try:
        c = headless.Claude(name, args, cwd=proj)
        c.user(prompt)
        result = c.read_result(timeout)
        results_seen = [result]
        # A turn can end while a shell command is still running in the background; the session
        # then starts another turn by itself when the command finishes. Keep listening for those.
        end = time.time() + linger
        while result and linger and time.time() < end and not any(e.get("command") == "report" for e in hub.entries):
            nxt = c.read_result(max(1, end - time.time()))
            if nxt is None:
                break
            results_seen.append(nxt)
            result = nxt
        c.close_stdin()
        code = c.wait(30)
        if code is None:
            subprocess.run(["taskkill", "/T", "/F", "/PID", str(c.proc.pid)], capture_output=True)
            code = "killed-after-timeout"
    finally:
        headless.child_env = base_env
        hub.stop()

    init = next((e for _, e in c.events if e.get("type") == "system" and e.get("subtype") == "init"), {})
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
            inp = b.get("input", {})
            rt, err, txt = results.get(b["id"], (None, None, ""))
            calls.append({"t": t, "t_result": rt, "tool": b["name"], "in_subagent": bool(e.get("parent_tool_use_id")),
                          "input": {k: inp[k] for k in ("command", "file_path", "timeout", "run_in_background", "subagent_type", "prompt", "content") if k in inp},
                          "is_error": err, "result": txt})
    r = result or {}
    summary = {
        "name": name, "shell": shell, "model": init.get("model"), "permissionMode": init.get("permissionMode"),
        "claude_code_version": init.get("claude_code_version"),
        "shell_tools_offered": [t for t in init.get("tools", []) if t in ("Bash", "PowerShell")],
        "calls": calls, "hub_log": hub.entries,
        "result": {k: r.get(k) for k in ("subtype", "is_error", "result", "num_turns", "duration_ms", "permission_denials", "total_cost_usd")},
        "exit": code,
        "turn_results": [{"at_s": next((t for t, e in c.events if e is r0), None), "origin": (r0 or {}).get("origin"),
                          "text": ((r0 or {}).get("result") or "")[:300]} for r0 in results_seen],
        "files": {f: (proj / f).read_text(encoding="utf-8", errors="replace") for f in sorted(os.listdir(proj)) if (proj / f).is_file()},
    }
    (RAW / f"{name}.summary.json").write_text(json.dumps(summary, indent=1, ensure_ascii=False), encoding="utf-8")
    return summary


def imgr_calls(summary):
    """Shell calls that mention the client, in order."""
    return [c for c in summary["calls"] if c["tool"] in ("Bash", "PowerShell") and "imgr" in c["input"].get("command", "")]


def order(summary):
    """One line per step, to compare with the packet's rules: hub commands and file edits in order."""
    out = []
    for c in summary["calls"]:
        cmd = c["input"].get("command", "")
        if c["tool"] in ("Edit", "Write"):
            out.append(f"{c['tool']} {pathlib.PurePath(c['input'].get('file_path', '?')).name}")
        elif "imgr" in cmd:
            out.append(f"{c['tool']}{' (failed)' if c['is_error'] else ''}: {cmd if len(cmd) < 160 else cmd[:160] + '...'}")
        elif c["tool"] in ("Agent", "Task"):
            out.append(c["tool"])
    return out


# -- publishable copies -------------------------------------------------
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
        # a path cut short by an earlier trim no longer matches the forms above
        o = re.sub(r"""(?i)(?:[a-z]:|/[a-z])[\\/]+users[\\/]+[^\\/\s"']*""", "<HOME>", o)
        return o if len(o) <= n else o[:n] + f"...(+{len(o) - n} chars)"
    if isinstance(o, list):
        return [scrub(x, n) for x in o]
    if isinstance(o, dict):
        return {k: scrub(v, n) for k, v in o.items()}
    return o


def save(rel, obj):
    p = HERE / rel
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(json.dumps(scrub(obj), indent=1, ensure_ascii=False) + "\n", encoding="utf-8")
