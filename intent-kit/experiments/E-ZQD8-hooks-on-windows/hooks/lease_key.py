"""Map any path form a hook receives to one lease key (Windows).

Rule, in order:
  1. MSYS/Git Bash form  /c/dir/f  ->  C:/dir/f   (Bash tool cwd and some models)
  2. Relative paths are joined to the hook input's `cwd` (not the hook
     process's own cwd).
  3. abspath: collapses `.`/`..`, unifies separators, adds the drive.
  4. realpath on the longest existing prefix: expands 8.3 short names, follows
     junctions/symlinks/subst drives, and returns the on-disk letter case.
     The part that does not exist yet (a file about to be created) is appended.
  5. Strip the \\\\?\\ prefix, drop trailing dots and spaces from each segment
     (Win32 ignores them), lower-case, forward slashes.
  6. If a project root is given and the path is inside it, the key is the part
     below the root, so a lease means the same thing wherever the checkout is.

Not folded: hard links to one file (two names, two keys).

Usage:  python lease_key.py <cwd> <path> [<path> ...]
"""
import os
import re
import sys


def lease_key(path: str, cwd: str, root: str = "") -> str:
    p = path.strip().strip('"')
    m = re.match(r"^/([a-zA-Z])(/.*)?$", p)
    if m:  # /c/Users/... -> C:/Users/...
        p = m.group(1).upper() + ":" + (m.group(2) or "/")
    if not os.path.isabs(p) and not re.match(r"^[a-zA-Z]:", p):
        p = os.path.join(cwd, p)
    p = os.path.abspath(p)
    p = os.path.realpath(p)  # non-strict: resolves the existing prefix
    if p.startswith("\\\\?\\UNC\\"):
        p = "\\\\" + p[8:]
    elif p.startswith("\\\\?\\"):
        p = p[4:]
    parts = re.split(r"[\\/]+", p)
    parts = [parts[0]] + [s.rstrip(". ") or s for s in parts[1:]]
    key = "/".join(parts).lower()
    if root:
        r = lease_key(root, cwd).rstrip("/") + "/"
        if key.startswith(r):
            key = key[len(r):]
    return key


if __name__ == "__main__":
    cwd = sys.argv[1]
    for arg in sys.argv[2:]:
        print(f"{arg!r:60} -> {lease_key(arg, cwd)}")
