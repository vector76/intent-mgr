"""Builds the throwaway test project the two hook experiments were run in.

  python make_lab.py <new-folder> [--config shells|lease|guard]

Writes <new-folder>/.claude/settings.json with hooks that point at the scripts
in this experiment folder and in E-ZQD8-hooks-on-windows/hooks, a leases.json,
and scratch "victim" folders for the guard. Use a folder outside any git
repository (a temp folder), then drive it with run.sh.

Configs:
  shells  every tool call is logged three ways: default shell, "shell":
          "powershell", and exec form (command + args)
  lease   logging + the lease hook on Edit|Write|NotebookEdit
  guard   logging + lease hook + guard on Bash|PowerShell + a hook that exits 1
          on Read + a hook whose program does not exist on Glob
"""
import json
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
H1 = os.path.join(HERE, "hooks").replace("\\", "/")
H2 = os.path.join(HERE, "..", "E-ZQD8-hooks-on-windows", "hooks")
H2 = os.path.abspath(H2).replace("\\", "/")


def exec_hook(script, *args):
    return {"type": "command", "command": "python", "args": [script, *args]}


def settings(config):
    log = exec_hook(H1 + "/log_hook.py", "exec-form", "$CLAUDE_PROJECT_DIR",
                    "${CLAUDE_PROJECT_DIR}", "%COMSPEC%", "a b")
    pre = [{"matcher": "*", "hooks": [log]}]
    if config == "shells":
        pre[0]["hooks"] += [
            {"type": "command",
             "command": 'python "%s/log_hook.py" default-shell "$CLAUDE_PROJECT_DIR" "$0" '
                        "'$SINGLE' ~ \"$HUB_SESSION\"" % H1},
            {"type": "command", "shell": "powershell",
             "command": 'python "%s/log_hook.py" powershell-shell $env:CLAUDE_PROJECT_DIR '
                        "$PSVersionTable.PSVersion.ToString() (Get-Location).Path "
                        "$env:HUB_SESSION" % H1},
        ]
    if config in ("lease", "guard"):
        pre.append({"matcher": "Edit|Write|NotebookEdit",
                    "hooks": [exec_hook(H1 + "/lease_hook.py")]})
    if config == "guard":
        pre.append({"matcher": "Bash|PowerShell", "hooks": [exec_hook(H2 + "/guard.py")]})
        pre.append({"matcher": "Read", "hooks": [
            {"type": "command", "command": "echo hook-failed-with-exit-1 >&2; exit 1"}]})
        pre.append({"matcher": "Glob", "hooks": [
            {"type": "command", "command": "hub-hook-that-is-not-installed", "args": ["x"]}]})
    sub = [{"hooks": [exec_hook(H1 + "/log_hook.py", "subagent")]}]
    return {"hooks": {"PreToolUse": pre, "SubagentStart": sub, "SubagentStop": sub}}


def main():
    lab = os.path.abspath(sys.argv[1])
    config = sys.argv[sys.argv.index("--config") + 1] if "--config" in sys.argv else "guard"
    os.makedirs(os.path.join(lab, ".claude"), exist_ok=True)
    os.makedirs(os.path.join(lab, "Long Folder Name"), exist_ok=True)
    with open(os.path.join(lab, ".claude", "settings.json"), "w") as f:
        json.dump(settings(config), f, indent=2)
    with open(os.path.join(lab, "leases.json"), "w") as f:
        json.dump({
            "locked_exit2.txt": {"holder": "worker-B", "mode": "exit2"},
            "locked_json.txt": {"holder": "worker-B", "mode": "json"},
            "long folder name/leased.txt": {"holder": "worker-B", "mode": "json"},
            "long folder name/leased2.txt": {"holder": "worker-B", "mode": "json"},
        }, f, indent=1)
    for n in "1234":
        os.makedirs(os.path.join(lab, "victim" + n), exist_ok=True)
        with open(os.path.join(lab, "victim" + n, "data.txt"), "w") as f:
            f.write("x\n")
    print("lab ready:", config)


if __name__ == "__main__":
    main()
