"""Small helper for driving `claude -p` headless with stream-json (copied from experiment E-BRWF for E-S6F4;
the model and environment are per process here so runs can go in parallel).

Not the hub's runner: just enough to observe the CLI's behavior on Windows.
"""
import json
import os
import pathlib
import queue
import shutil
import subprocess
import tempfile
import threading
import time

HERE = pathlib.Path(__file__).resolve().parent
RAW = HERE / "raw"  # full event logs, not committed (see .gitignore)
MODEL = os.environ.get("EBRWF_MODEL", "haiku")  # small model: prompts are trivial

# Sessions are run in a scratch directory outside the repository, so the
# repository's hooks and CLAUDE.md are not loaded and each turn stays tiny.
WORKDIR = pathlib.Path(
    os.environ.get("EBRWF_WORKDIR", pathlib.Path(tempfile.gettempdir()) / "intent-mgr-E-BRWF-work")
)


def claude_exe():
    exe = shutil.which("claude")
    if not exe:
        raise SystemExit("claude not found on PATH")
    return exe


def child_env():
    """Environment for the child: drop the variables a parent Claude Code session sets."""
    env = dict(os.environ)
    for k in list(env):
        if k == "CLAUDECODE" or k.startswith("CLAUDE_CODE_") or k.startswith("CLAUDE_AGENT_SDK"):
            del env[k]
    return env


def projects_dir(cwd):
    """Where Claude Code keeps transcripts for sessions started in `cwd`."""
    slug = "".join(c if c.isalnum() else "-" for c in str(pathlib.Path(cwd).resolve()))
    return pathlib.Path.home() / ".claude" / "projects" / slug


def transcript_path(session_id, cwd):
    return projects_dir(cwd) / f"{session_id}.jsonl"


class Claude:
    """One `claude -p` process with line-delimited JSON on stdin and stdout."""

    def __init__(self, name, args, cwd=None, stream_input=True, new_group=False, model=None, env=None):
        self.name = name
        self.cwd = pathlib.Path(cwd or WORKDIR)
        self.cwd.mkdir(parents=True, exist_ok=True)
        RAW.mkdir(parents=True, exist_ok=True)
        self.cmd = ["claude", "-p", "--output-format", "stream-json", "--verbose", "--model", model or MODEL]
        if stream_input:
            self.cmd += ["--input-format", "stream-json"]
        self.cmd += args
        flags = 0
        if new_group and os.name == "nt":
            flags = subprocess.CREATE_NEW_PROCESS_GROUP
        self.t0 = time.time()
        self.proc = subprocess.Popen(
            [claude_exe()] + self.cmd[1:],
            cwd=self.cwd,
            env=env or child_env(),
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            creationflags=flags,
        )
        self.events = []  # (seconds since start, parsed event or {"_raw": line})
        self.stderr = []
        self._q = queue.Queue()
        self._log = open(RAW / f"{name}.jsonl", "w", encoding="utf-8")
        self._log.write(json.dumps({"_cmd": self.cmd}) + "\n")
        threading.Thread(target=self._read_out, daemon=True).start()
        threading.Thread(target=self._read_err, daemon=True).start()

    def _read_out(self):
        for line in self.proc.stdout:
            text = line.decode("utf-8", "replace").rstrip("\r\n")
            if not text:
                continue
            try:
                ev = json.loads(text)
            except ValueError:
                ev = {"_raw": text}
            t = round(time.time() - self.t0, 2)
            self._log.write(json.dumps({"_t": t, "ev": ev}) + "\n")
            self._log.flush()
            self._q.put((t, ev))
        self._q.put(None)

    def _read_err(self):
        for line in self.proc.stderr:
            self.stderr.append(line.decode("utf-8", "replace").rstrip("\r\n"))

    # -- input ---------------------------------------------------------
    def send(self, obj):
        self._log.write(json.dumps({"_t": round(time.time() - self.t0, 2), "stdin": obj}) + "\n")
        self.proc.stdin.write((json.dumps(obj) + "\n").encode("utf-8"))
        self.proc.stdin.flush()

    def send_raw(self, text):
        self._log.write(json.dumps({"_t": round(time.time() - self.t0, 2), "stdin_raw": text}) + "\n")
        self.proc.stdin.write(text.encode("utf-8"))
        self.proc.stdin.flush()

    def user(self, text):
        self.send({"type": "user", "message": {"role": "user", "content": text}})

    def interrupt(self, request_id="req_1"):
        self.send({"type": "control_request", "request_id": request_id, "request": {"subtype": "interrupt"}})

    def close_stdin(self):
        try:
            self.proc.stdin.close()
        except OSError:
            pass

    # -- output --------------------------------------------------------
    def read_until(self, pred, timeout=120):
        """Collect events until pred(event) is true. Returns that event, or None on EOF/timeout."""
        end = time.time() + timeout
        while True:
            try:
                item = self._q.get(timeout=max(0.05, end - time.time()))
            except queue.Empty:
                return None
            if item is None:
                self._q.put(None)
                return None
            self.events.append(item)
            if pred(item[1]):
                return item[1]

    def read_result(self, timeout=120):
        return self.read_until(lambda e: e.get("type") == "result", timeout)

    def drain(self, timeout=20):
        self.read_until(lambda e: False, timeout)

    def wait(self, timeout=60):
        """Wait for exit; returns the exit code or None if still running."""
        try:
            code = self.proc.wait(timeout=timeout)
        except subprocess.TimeoutExpired:
            return None
        self.drain(5)
        time.sleep(0.2)
        self._log.write(json.dumps({"_exit": code, "_stderr": self.stderr[-20:]}) + "\n")
        self._log.close()
        return code

    def alive(self):
        return self.proc.poll() is None

    def session_ids(self):
        return sorted({e["session_id"] for _, e in self.events if isinstance(e, dict) and e.get("session_id")})

    def kinds(self):
        """Event types in order, as 'type/subtype'."""
        out = []
        for _, e in self.events:
            k = e.get("type", "?")
            if e.get("subtype"):
                k += "/" + e["subtype"]
            elif e.get("response", {}).get("subtype"):
                k += "/" + e["response"]["subtype"]
            out.append(k)
        return out


def result_summary(ev):
    if not ev:
        return None
    keep = ("subtype", "is_error", "result", "session_id", "num_turns", "stop_reason", "terminal_reason", "errors")
    return {k: ev[k] for k in keep if k in ev}


def transcript_summary(path):
    """Line count and the record types in a transcript file."""
    p = pathlib.Path(path)
    if not p.exists():
        return {"exists": False}
    types, sids = [], set()
    for line in p.read_text(encoding="utf-8").splitlines():
        try:
            rec = json.loads(line)
        except ValueError:
            types.append("?")
            continue
        types.append(rec.get("type", "?"))
        if rec.get("sessionId"):
            sids.add(rec["sessionId"])
    return {"exists": True, "lines": len(types), "types": types, "sessionIds_inside": sorted(sids)}
