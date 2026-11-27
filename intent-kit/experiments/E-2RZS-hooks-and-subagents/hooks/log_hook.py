"""Logging hook: records everything a Claude Code hook process can see.

Usage in a hook command:  python hooks/log_hook.py <label> [extra args...]
Appends one JSON line to the file named by HOOK_LOG, or logs/hooks.jsonl under
CLAUDE_PROJECT_DIR. Always exits 0 and prints nothing, so it never affects the
tool call.

The log holds the whole hook environment's CLAUDE* variables, which include a
per-session messaging token: keep raw logs out of the repository.
"""
import ctypes
import ctypes.wintypes as wt
import datetime
import json
import os
import sys

LOG = os.environ.get("HOOK_LOG") or os.path.join(
    os.environ.get("CLAUDE_PROJECT_DIR") or os.getcwd(), "logs", "hooks.jsonl")

ENV_KEEP_PREFIX = ("CLAUDE", "ANTHROPIC_MODEL", "MSYS", "MINGW", "PS")
ENV_KEEP = {"SHELL", "COMSPEC", "PWD", "OLDPWD", "TERM", "HOME", "SHLVL", "_",
            "PROMPT", "GIT_EDITOR", "NoDefaultCurrentDirectoryInExePath",
            "PSMODULEPATH", "EXEPATH", "OSTYPE", "CLAUDECODE"}


def parent_chain():
    """Names of this process's ancestors, nearest first (Windows only)."""
    if os.name != "nt":
        return []

    class PE(ctypes.Structure):
        _fields_ = [("dwSize", wt.DWORD), ("cntUsage", wt.DWORD),
                    ("th32ProcessID", wt.DWORD),
                    ("th32DefaultHeapID", ctypes.POINTER(ctypes.c_ulong)),
                    ("th32ModuleID", wt.DWORD), ("cntThreads", wt.DWORD),
                    ("th32ParentProcessID", wt.DWORD),
                    ("pcPriClassBase", ctypes.c_long), ("dwFlags", wt.DWORD),
                    ("szExeFile", ctypes.c_char * 260)]

    k = ctypes.windll.kernel32
    k.CreateToolhelp32Snapshot.restype = wt.HANDLE
    snap = k.CreateToolhelp32Snapshot(2, 0)
    procs = {}
    pe = PE()
    pe.dwSize = ctypes.sizeof(PE)
    ok = k.Process32First(wt.HANDLE(snap), ctypes.byref(pe))
    while ok:
        procs[pe.th32ProcessID] = (pe.th32ParentProcessID,
                                   pe.szExeFile.decode(errors="replace"))
        ok = k.Process32Next(wt.HANDLE(snap), ctypes.byref(pe))
    k.CloseHandle(wt.HANDLE(snap))
    chain, pid, seen = [], os.getpid(), set()
    while pid in procs and pid not in seen and len(chain) < 8:
        seen.add(pid)
        ppid, name = procs[pid]
        chain.append(name)
        pid = ppid
    return chain


def main():
    raw = sys.stdin.buffer.read()
    try:
        payload = json.loads(raw.decode("utf-8"))
    except Exception as exc:  # keep the raw text if it isn't JSON
        payload = {"_unparsed": raw.decode("utf-8", "replace"), "_error": str(exc)}
    env = {k: v for k, v in os.environ.items()
           if k.upper().startswith(ENV_KEEP_PREFIX) or k.upper() in
           {e.upper() for e in ENV_KEEP}}
    rec = {
        "ts": datetime.datetime.now().isoformat(timespec="milliseconds"),
        "label": sys.argv[1] if len(sys.argv) > 1 else "",
        "argv": sys.argv[1:],
        "cwd": os.getcwd(),
        "process_chain": parent_chain(),
        "env": env,
        "env_names": sorted(os.environ),
        "stdin_bytes": len(raw),
        "input": payload,
    }
    os.makedirs(os.path.dirname(LOG), exist_ok=True)
    with open(LOG, "a", encoding="utf-8") as f:
        f.write(json.dumps(rec) + "\n")


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:  # never disturb the tool call
        try:
            with open(LOG + ".err", "a", encoding="utf-8") as f:
                f.write(repr(exc) + "\n")
        except Exception:
            pass
    sys.exit(0)
