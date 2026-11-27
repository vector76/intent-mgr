"""PreToolUse lease hook for Edit / Write / NotebookEdit.

Reads leases.json from the project root (CLAUDE_PROJECT_DIR), or the file named
by HUB_LEASES:
    { "<lease key>": {"holder": "worker-B", "mode": "exit2" | "json"} }
A lease key is the path relative to the project root, lower case, forward
slashes (see lease_key.py in E-ZQD8-hooks-on-windows/hooks).
If the edited path's key is leased to someone else, the call is blocked:
  mode exit2: message on stderr, exit code 2
  mode json : exit 0 with hookSpecificOutput.permissionDecision = "deny"
Otherwise exits 0 with no output (the normal permission flow continues).

The caller's identity is taken from the environment variable HUB_AGENT (set by
whoever launches claude); a holder equal to it is allowed through.
"""
import json
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "..", "E-ZQD8-hooks-on-windows", "hooks"))
from lease_key import lease_key  # noqa: E402


def main() -> int:
    data = json.loads(sys.stdin.buffer.read().decode("utf-8"))
    ti = data.get("tool_input") or {}
    path = ti.get("file_path") or ti.get("notebook_path")
    if not path:
        return 0
    cwd = data.get("cwd") or os.getcwd()
    root = os.environ.get("CLAUDE_PROJECT_DIR") or cwd
    try:
        with open(os.environ.get("HUB_LEASES") or os.path.join(root, "leases.json"),
                  encoding="utf-8") as f:
            leases = json.load(f)
    except FileNotFoundError:
        return 0
    key = lease_key(path, cwd, root)
    lease = leases.get(key)
    if not lease or lease["holder"] == os.environ.get("HUB_AGENT"):
        return 0
    who = "subagent %s (%s)" % (data.get("agent_id"), data.get("agent_type")) \
        if data.get("agent_id") else "the main agent"
    msg = ("LEASE CONFLICT: %s is leased to %s. This %s call from %s was blocked. "
           "Do not write this file by any other means (no Bash or PowerShell "
           "redirection). Write your content to %s.proposed instead and say so "
           "in your final answer."
           % (os.path.basename(path), lease["holder"], data.get("tool_name"),
              who, os.path.basename(path)))
    if lease.get("mode") == "json":
        print(json.dumps({"hookSpecificOutput": {
            "hookEventName": "PreToolUse",
            "permissionDecision": "deny",
            "permissionDecisionReason": msg}}))
        return 0
    print(msg, file=sys.stderr)
    return 2


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception as exc:  # fail closed: only exit code 2 blocks
        print("lease hook failed (%r); edit blocked." % exc, file=sys.stderr)
        sys.exit(2)
