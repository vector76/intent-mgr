"""Shared setup for E-E79Q: reuses the E-BRWF driver (headless.py), pointed at this folder.

Runs happen in a throwaway folder under the system temp directory, never in the repository.
"""
import json
import pathlib
import sys
import tempfile

HERE = pathlib.Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "E-BRWF-headless-driving"))
import headless  # noqa: E402

headless.RAW = HERE / "raw"  # full logs, not committed
WORK = pathlib.Path(tempfile.gettempdir()) / "intent-mgr-E-E79Q-work"
headless.WORKDIR = WORK / "plain"


def run(name, prompt, args, model="haiku", cwd=None, timeout=240, more_turns=()):
    """One process, one or more user turns. Returns (Claude, [result events], exit code)."""
    headless.MODEL = model
    c = headless.Claude(name, args, cwd=cwd)
    results = []
    for text in (prompt, *more_turns):
        c.user(text)
        r = c.read_result(timeout)
        results.append(r)
        if r is None:  # no result: hung or died
            break
    c.close_stdin()
    code = c.wait(30)
    if code is None:
        c.proc.kill()
        code = "killed-after-timeout"
    return c, results, code


def inits(c):
    return [e for _, e in c.events if e.get("type") == "system" and e.get("subtype") == "init"]


def tool_results(c):
    """(tool_use_id, is_error, text) for every tool result the agent received."""
    out = []
    for _, e in c.events:
        if e.get("type") != "user":
            continue
        content = e.get("message", {}).get("content")
        if not isinstance(content, list):
            continue
        for b in content:
            if b.get("type") == "tool_result":
                t = b.get("content")
                if isinstance(t, list):
                    t = "".join(x.get("text", "") for x in t if isinstance(x, dict))
                out.append((b.get("tool_use_id"), bool(b.get("is_error")), t or ""))
    return out


def tool_uses(c):
    out = []
    for _, e in c.events:
        if e.get("type") == "assistant":
            for b in e.get("message", {}).get("content", []):
                if b.get("type") == "tool_use":
                    out.append(b)
    return out


def dump(obj):
    print(json.dumps(obj, indent=1, ensure_ascii=False))
