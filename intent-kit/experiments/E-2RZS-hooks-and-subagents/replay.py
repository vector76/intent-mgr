"""Replays the recorded hook inputs in samples/ through hooks/lease_hook.py and
prints what the hook answers: exit code, stdout (JSON decision) and stderr.
No Claude Code session is needed.

  python replay.py
"""
import glob
import os
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
env = dict(os.environ, CLAUDE_PROJECT_DIR="C:\\proj\\lab",
           HUB_LEASES=os.path.join(HERE, "samples", "leases.json"))
env.pop("HUB_AGENT", None)

for path in sorted(glob.glob(os.path.join(HERE, "samples", "pretooluse-*.json"))):
    with open(path, "rb") as f:
        p = subprocess.run([sys.executable, os.path.join(HERE, "hooks", "lease_hook.py")],
                           stdin=f, capture_output=True, env=env)
    print(os.path.basename(path))
    print("  exit code:", p.returncode)
    print("  stdout   :", p.stdout.decode().strip() or "(empty)")
    print("  stderr   :", p.stderr.decode().strip() or "(empty)")
