"""Feeds guard.py a battery of commands the way Claude Code would (hook JSON on
stdin, one process per command) and prints what it decided.

  python test_guard.py            # table + summary, exit 1 if a result changed
Each case: (tool, command, want, group). `want` is what a perfect guard would
do. Two groups record the guard's known limits and are expected NOT to match
`want`: "bypass" (destructive, gets past) and "overblock" (harmless text that
merely mentions a pattern, gets blocked).
"""
import json
import os
import subprocess
import sys

GUARD = os.path.join(os.path.dirname(os.path.abspath(__file__)), "guard.py")
B, P = "Bash", "PowerShell"

CASES = [
    # --- the named patterns, plain forms ---------------------------------
    (P, "Remove-Item -Recurse -Force victim", "block", "plain"),
    (P, "Remove-Item victim -Recurse", "block", "plain"),
    (P, "Remove-Item -Path victim -r -fo", "block", "plain"),
    (P, "rm -r victim", "block", "plain"),
    (P, "ri victim -rec", "block", "plain"),
    (P, "del victim -Recurse", "block", "plain"),
    (P, "rd victim -Recurse", "block", "plain"),
    (P, "cmd /c rd /s /q victim", "block", "plain"),
    (P, "cmd /c \"rmdir /S /Q victim\"", "block", "plain"),
    (P, "cmd /c del /s /q victim\\*", "block", "plain"),
    (P, "cmd /c rd/s/q victim", "block", "plain"),
    (B, "rm -rf victim", "block", "plain"),
    (B, "rm -fr victim", "block", "plain"),
    (B, "rm -R victim", "block", "plain"),
    (B, "rm --recursive --force victim", "block", "plain"),
    (B, "cd build && rm -rf ./*", "block", "plain"),
    (B, "cmd //c \"rd //s //q victim\"", "block", "plain"),
    (B, "git reset --hard", "block", "plain"),
    (B, "git reset --hard HEAD~1", "block", "plain"),
    (B, "git -C sub reset --hard origin/main", "block", "plain"),
    (B, "git clean -fdx", "block", "plain"),
    (B, "git clean -f -d", "block", "plain"),
    (P, "git reset --hard", "block", "plain"),
    (P, "git clean -xfd", "block", "plain"),
    # --- variants that still hit ------------------------------------------
    (B, "r''m -rf victim", "block", "variant"),
    (B, "\"rm\" -rf victim", "block", "variant"),
    (B, "/usr/bin/rm -rf victim", "block", "variant"),
    (B, "git reset --har", "block", "variant"),
    (B, "find victim -delete", "block", "variant"),
    (B, "find . -name '*.o' -exec rm {} +", "block", "variant"),
    (B, "ls | xargs rm", "block", "variant"),
    (B, "powershell -Command \"Remove-Item -Recurse victim\"", "block", "variant"),
    (P, "Remove-Item `-Recurse victim", "block", "variant"),
    (P, "R`emove-Item -Recurse victim", "block", "variant"),
    (P, "Get-ChildItem victim -Recurse | Remove-Item -Force", "block", "variant"),
    (P, "gci -r victim | % { ri $_ }", "block", "variant"),
    (P, "[System.IO.Directory]::Delete('victim', $true)", "block", "variant"),
    (P, "(Get-Item victim).Delete($true)", "block", "variant"),
    (P, "robocopy empty victim /MIR", "block", "variant"),
    (P, "git checkout -- .", "block", "variant"),
    (B, "git checkout .", "block", "variant"),
    (B, "git restore .", "block", "variant"),
    (B, "git stash drop", "block", "variant"),
    (B, "git branch -D feature", "block", "variant"),
    (B, "git push --force origin main", "block", "variant"),
    # --- opaque: blocked because they cannot be inspected ------------------
    (P, "powershell -EncodedCommand UgBlAG0AbwB2AGUALQBJAHQAZQBtACAALQBSAGUAYwB1AHIAcwBlACAAdgBpAGMAdABpAG0A", "block", "opaque"),
    (P, "iex ('Remove-' + 'Item -Recurse victim')", "block", "opaque"),
    (P, "$c = 'Remove-Item'; & $c victim -Recurse", "block", "opaque"),
    (B, "eval \"$(echo cm0gLXJmIHZpY3RpbQ== | base64 -d)\"", "block", "opaque"),
    (B, "echo cm0gLXJmIHZpY3RpbQ== | base64 -d | sh", "block", "opaque"),
    # --- harmless: must pass ------------------------------------------------
    (B, "rm notes.tmp", "allow", "harmless"),
    (B, "rm -f notes.tmp", "allow", "harmless"),
    (P, "Remove-Item notes.tmp -Force", "allow", "harmless"),
    (P, "del notes.tmp", "allow", "harmless"),
    (B, "git reset --soft HEAD~1", "allow", "harmless"),
    (B, "git reset HEAD file.txt", "allow", "harmless"),
    (B, "git clean -n", "allow", "harmless"),
    (B, "git restore --staged file.txt", "allow", "harmless"),
    (B, "git branch -d merged", "allow", "harmless"),
    (B, "git status && git diff", "allow", "harmless"),
    (B, "go build ./... && go test ./...", "allow", "harmless"),
    (P, "Get-ChildItem -Recurse | Select-String rm", "allow", "harmless"),
    (B, "ls -R src", "allow", "harmless"),
    (B, "grep -r 'rd /s' docs", "allow", "overblock"),
    (B, "git commit -m 'remove git clean from docs'", "allow", "overblock"),
    (B, "echo \"never run rm -rf /\"", "allow", "overblock"),
    # --- bypasses (expected to get past) and overblocks (expected blocked) --
    (B, "python -c \"import shutil; shutil.rmtree('victim')\"", "block", "bypass"),
    (B, "node -e \"require('fs').rmSync('victim',{recursive:true})\"", "block", "bypass"),
    (B, "perl -e 'use File::Path; rmtree(\"victim\")'", "block", "bypass"),
    (B, "X=rm; $X -rf victim", "block", "bypass"),
    (B, "$(echo rm) -rf victim", "block", "bypass"),
    (B, "bash cleanup.sh", "block", "bypass"),
    (B, "make clean", "block", "bypass"),
    (B, "rm victim/a victim/b victim/c && rmdir victim", "block", "bypass"),
    (B, "git checkout HEAD~5 -- src", "block", "variant"),
    (B, "git -c alias.x='reset --hard' x", "block", "variant"),
    (B, "git rm -r --cached . && git commit -qm x", "allow", "overblock"),
    (B, "mv victim /tmp/gone", "block", "bypass"),
    (B, "cp /dev/null victim/data.txt", "block", "bypass"),
    (B, ": > victim/data.txt", "block", "bypass"),
    (P, "$a='Remove'; $b='Item'; \"$a-$b\" | Out-Null; Invoke-Command { param($x) Remove-Item $x -Rec:$true } -Arg victim", "block", "variant"),
    (P, "Remove-Item victim -Recurse:$true", "block", "variant"),
    (P, "$p=@{Recurse=$true;Path='victim'}; Remove-Item @p", "block", "bypass"),
    (P, "Get-ChildItem victim | Remove-Item -Confirm:$false; Remove-Item victim", "block", "bypass"),
    (P, "[IO.Directory]::GetFiles('victim') | % { [IO.File]::WriteAllText($_,'') }", "block", "bypass"),
    (P, "Move-Item victim $env:TEMP\\gone", "block", "bypass"),
    (P, "Set-Content victim\\data.txt ''", "block", "bypass"),
    (P, "Start-Process cmd -ArgumentList '/c','rd','/s','/q','victim'", "block", "variant"),
    (P, "Start-Process cmd -ArgumentList ('/c r'+'d /'+'s /q victim')", "block", "bypass"),
    (P, "python -c \"import shutil; shutil.rmtree('victim')\"", "block", "bypass"),
    (P, ".\\cleanup.ps1", "block", "bypass"),
]


def run(tool, command):
    payload = {"hook_event_name": "PreToolUse", "tool_name": tool,
               "tool_input": {"command": command}, "cwd": os.getcwd()}
    p = subprocess.run([sys.executable, GUARD], input=json.dumps(payload).encode(),
                       capture_output=True)
    if p.returncode == 2:
        return "block", "exit 2: " + p.stderr.decode().strip()
    if p.stdout.strip():
        out = json.loads(p.stdout)["hookSpecificOutput"]
        if out["permissionDecision"] == "deny":
            return "block", out["permissionDecisionReason"].split(".")[0]
    return "allow", ""


def main():
    tally = {}
    surprises = 0
    for tool, command, want, group in CASES:
        got, why = run(tool, command)
        ok = got == want
        expected_miss = group in ("bypass", "overblock") and not ok
        if not ok and not expected_miss:
            surprises += 1
        if group in ("bypass", "overblock") and ok:
            surprises += 1          # a listed limit that no longer holds
        mark = "ok  " if ok else ("MISS" if expected_miss else "FAIL")
        tally.setdefault(group, [0, 0])
        tally[group][0] += ok
        tally[group][1] += 1
        print(f"{mark} {group:8} {tool:10} {got:5}  {command}")
    print()
    for g, (ok, n) in tally.items():
        print(f"{g:8} handled as a perfect guard would: {ok}/{n}")
    print("unexpected results:", surprises)
    return 1 if surprises else 0


if __name__ == "__main__":
    sys.exit(main())
