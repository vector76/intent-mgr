"""T0b: the awkward text through each shell with no agent, one way of writing it at a time.

Shows which ways of writing the text in Git Bash and in Windows PowerShell 5.1 deliver
packets/nasty.txt to the hub intact. The agent trials (T2) show which of them an agent picks.
"""
import base64
import json
import os
import shutil
import subprocess

from hub import Hub
from lab import BIN, HERE, RAW, WORK, build_client, save

NASTY = (HERE / "packets" / "nasty.txt").read_text(encoding="utf-8").rstrip("\n")
build_client()
tmp = WORK / "t0b"
tmp.mkdir(parents=True, exist_ok=True)
(tmp / "nasty.txt").write_text(NASTY + "\n", encoding="utf-8", newline="\n")

R = "imgr report --status done"
bash_dq = '"' + NASTY.replace("\\", "\\\\").replace('"', '\\"').replace("$", "\\$").replace("`", "\\`") + '"'
bash_sq = "'" + NASTY.replace("'", "'\\''") + "'"
ps_dq = '"' + NASTY.replace("`", "``").replace('"', '`"').replace("$", "`$") + '"'
ps_dq_bashstyle = '"' + NASTY.replace('"', '\\"') + '"'
ps_sq = "'" + NASTY.replace("'", "''") + "'"
ps_sq_backslashed = "'" + NASTY.replace("'", "''").replace('"', '\\"') + "'"
ps_here = "@'\n" + NASTY + "\n'@"

BASH = {
    "argument, double-quoted with backslash escapes": f"{R} {bash_dq}",
    "argument, single-quoted": f"{R} {bash_sq}",
    "stdin, quoted here-document": f"{R} <<'EOF'\n{NASTY}\nEOF",
    "stdin, redirected from a file": f"{R} < nasty.txt",
    "stdin, piped from cat": f"cat nasty.txt | {R}",
    "--file": f"{R} --file nasty.txt",
}
POWERSHELL = {
    "argument, double-quoted with backtick escapes (correct PowerShell)": f"{R} {ps_dq}",
    'argument, double-quoted with \\" (Bash habit)': f"{R} {ps_dq_bashstyle}",
    "argument, single-quoted (correct PowerShell)": f"{R} {ps_sq}",
    'argument, single-quoted with \\" for the quotes': f"{R} {ps_sq_backslashed}",
    "argument, single-quoted here-string": f"{R} {ps_here}",
    "stdin, here-string piped": f"{ps_here} | {R}",
    "stdin, here-string piped after setting $OutputEncoding to UTF-8": f"$OutputEncoding = [System.Text.UTF8Encoding]::new($false)\n{ps_here} | {R}",
    "stdin, Get-Content -Raw piped": f"Get-Content -Raw nasty.txt | {R}",
    "stdin, < redirection": f"{R} < nasty.txt",
    "--file, existing UTF-8 file": f"{R} --file nasty.txt",
    "--file, written by Set-Content -Encoding UTF8": f"{ps_here} | Set-Content -Encoding UTF8 ps-made.txt\n{R} --file ps-made.txt",
    "--file, written by Out-File (default encoding)": f"{ps_here} | Out-File ps-made2.txt\n{R} --file ps-made2.txt",
}


def differences(got):
    if got == NASTY:
        return "intact"
    if got.replace("\r\n", "\n") == NASTY:
        return "intact except CRLF line break"
    lost = sorted({ch for ch in NASTY if ch not in got})
    return "CHANGED" + (f"; characters lost: {' '.join(repr(c) for c in lost)}" if lost else "")


hub = Hub(RAW / "t0b.hub.jsonl").start()
env = dict(os.environ, IMGR_URL=hub.url, IMGR_TOKEN=hub.token, IMGR_WORKER="worker-t0b",
           PATH=str(BIN) + os.pathsep + os.environ["PATH"])
rows = []
try:
    for shell, forms in (("Git Bash", BASH), ("PowerShell 5.1", POWERSHELL)):
        for label, cmd in forms.items():
            n = len(hub.entries)
            if shell == "Git Bash":
                argv = [shutil.which("bash"), "-c", cmd]
            else:
                argv = ["powershell", "-NoProfile", "-EncodedCommand", base64.b64encode(cmd.encode("utf-16-le")).decode()]
            p = subprocess.run(argv, cwd=tmp, env=env, capture_output=True, stdin=subprocess.DEVNULL)
            new = [e for e in hub.entries[n:] if e.get("command") == "report" and "body" in e]
            row = {"shell": shell, "form": label, "command": cmd, "exit": p.returncode,
                   "stderr": p.stderr.decode("utf-8", "replace").strip()[:300]}
            if new:
                got = new[-1]["body"].get("summary", "")
                row.update(route=new[-1]["client"].get("input"), args=new[-1]["client"].get("argc"),
                           notes=new[-1]["client"].get("notes"), verdict=differences(got), received=got)
            else:
                row["verdict"] = "NOTHING REACHED THE HUB"
            rows.append(row)
            print(f"{shell:15} {label:70} {row['verdict']}".encode("ascii", "replace").decode())
finally:
    hub.stop()
save("results/t0b_shells.json", rows)
