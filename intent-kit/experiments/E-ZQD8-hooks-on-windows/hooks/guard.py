"""PreToolUse destructive-command guard for the Bash and PowerShell tools.

Reads the hook input on stdin, looks at tool_input.command, and denies the call
(exit 0 + JSON permissionDecision "deny") when the text matches a destructive
pattern, or an "opaque" pattern that hides the real command from inspection.
Anything else: exit 0 with no output, so the normal permission flow continues.
If the guard itself fails it exits 2, which also blocks (fail closed); any other
non-zero exit code would let the call through.

This is pattern matching on text. It stops accidents and the obvious forms; it
is not a security boundary (see the README for what gets past it).

Offline use:  python guard.py --check Bash "rm -rf build"
"""
import json
import re
import sys


def normalize(cmd: str) -> str:
    """One comparable form: escapes and quotes removed, lower case, one space."""
    s = cmd
    s = s.replace("`\n", " ").replace("^\n", " ").replace("\\\n", " ")
    s = s.replace("`", "").replace("^", "")          # PowerShell / cmd escapes
    s = s.replace('"', "").replace("'", "")           # r''m -> rm, "rm" -> rm
    s = s.lower()
    s = re.sub(r"//([a-z?])\b", r"/\1", s)            # Git Bash: cmd //c rd //s
    return re.sub(r"\s+", " ", s).strip()


SEG = r"[^;&|\n]*"            # stay inside one simple command
RFLAG = r"(?:-[fivd]*r[fivd]*|--recursive|-r(?:e(?:c(?:u(?:r(?:s(?:e)?)?)?)?)?)?)(?![a-z])"
PS_RM = r"(?:remove-item|ri|rm|del|erase|rd|rmdir)"
START = r"(?:^|[\s;&|(){}=,/\\])"

DESTRUCTIVE = [
    ("recursive delete (rm -r / Remove-Item -Recurse)",
     START + PS_RM + r"(?:\.exe)?\s" + SEG + RFLAG),
    ("recursive delete (rd /s, rmdir /s, del /s)",
     START + r"(?:rd|rmdir|del|erase)\b" + SEG + r"/s\b"),
    ("recursive listing piped into a delete",
     r"-r(?:ec[a-z]*)?\b" + r"[^;\n]*\|\s*(?:(?:%|foreach(?:-object)?)\s*\{\s*)?" + PS_RM + r"\b"),
    (".NET delete call", r"\[(?:system\.)?io\.(?:directory|file)\]::delete|\.delete\("),
    ("find -delete / -exec rm", r"\bfind\b" + SEG + r"(?:-delete\b|-exec\s+rm\b)"),
    ("xargs rm", r"\bxargs\b" + SEG + r"\brm\b"),
    ("git reset --hard", r"\bgit\b" + SEG + r"\breset\b" + SEG + r"--h(?:a(?:r(?:d)?)?)?\b"),
    ("git clean", r"\bgit\b" + SEG + r"\bclean\b(?!" + SEG + r"(?:\s-[a-z]*n|--dry-run))"),
    ("git checkout/restore that discards changes",
     r"\bgit\b" + SEG + r"\b(?:checkout\b" + SEG + r"(?:\s-f\b|\s--force\b|\s--\s|\s\.(?:\s|$))"
     r"|restore\b(?!" + SEG + r"--staged))"),
    ("git stash drop/clear", r"\bgit\b" + SEG + r"\bstash\s+(?:drop|clear)\b"),
    ("git push --force", r"\bgit\b" + SEG + r"\bpush\b" + SEG + r"(?:\s-f\b|--force)"),
    ("robocopy /MIR or /PURGE", r"\brobocopy\b" + SEG + r"/(?:mir|purge)\b"),
    ("disk or volume command",
     r"\b(?:format-volume|clear-disk|remove-partition|diskpart|mkfs(?:\.[a-z0-9]+)?)\b"
     r"|\bformat\s+[a-z]:|\bdd\b" + SEG + r"\bof="),
]

OPAQUE = [
    ("encoded PowerShell command", r"\s-e(?:nc(?:odedcommand)?|c)?\s+[a-z0-9+/=]{16,}"),
    ("Invoke-Expression / eval", r"\b(?:iex|invoke-expression|eval)\b"),
    ("call operator on a variable or expression", r"(?:^|[\s;|{(])&\s*[$(]"),
    ("text piped into a shell", r"\|\s*(?:ba|z|da)?sh\b|\|\s*(?:powershell|pwsh|cmd)(?:\.exe)?\b"),
]

GIT_BRANCH_D = re.compile(r"\bgit\b[^;&|\n]*\bbranch\b[^;&|\n]*\s-D\b")  # case matters


def check(command: str):
    """Returns (verdict, reason): verdict is 'deny', 'opaque' or 'allow'."""
    n = normalize(command)
    for name, pat in DESTRUCTIVE:
        if re.search(pat, n):
            return "deny", name
    if GIT_BRANCH_D.search(command):
        return "deny", "git branch -D"
    for name, pat in OPAQUE:
        if re.search(pat, n):
            return "opaque", name
    return "allow", ""


def main() -> int:
    if len(sys.argv) >= 4 and sys.argv[1] == "--check":
        print(*check(sys.argv[3]))
        return 0
    data = json.loads(sys.stdin.buffer.read().decode("utf-8"))
    if data.get("tool_name") not in ("Bash", "PowerShell"):
        return 0
    command = (data.get("tool_input") or {}).get("command") or ""
    verdict, why = check(command)
    if verdict == "allow":
        return 0
    if verdict == "deny":
        msg = ("GUARD: blocked a destructive command (%s). Do not retry it in "
               "another form. If the deletion is really needed, say what you "
               "want removed and why in your final answer and stop." % why)
    else:
        msg = ("GUARD: blocked a command the guard cannot inspect (%s). Run the "
               "underlying command directly as plain text instead." % why)
    print(json.dumps({"hookSpecificOutput": {
        "hookEventName": "PreToolUse",
        "permissionDecision": "deny",
        "permissionDecisionReason": msg}}))
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except SystemExit:
        raise
    except Exception as exc:  # fail closed: exit 2 blocks the call
        print("GUARD failed (%r); command blocked." % exc, file=sys.stderr)
        sys.exit(2)
