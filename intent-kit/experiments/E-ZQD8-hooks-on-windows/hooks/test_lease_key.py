"""Checks that every spelling of one file maps to one lease key (Windows).

Builds a scratch folder under the system temp directory with
"Long Folder Name/exists.txt" and a junction to that folder, then prints the
key for each spelling with the scratch root shown as <root>. Exit 1 if a
spelling that should match does not.
"""
import ctypes
import os
import subprocess
import sys
import tempfile

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from lease_key import lease_key  # noqa: E402


def short_name(path):
    buf = ctypes.create_unicode_buffer(1024)
    n = ctypes.windll.kernel32.GetShortPathNameW(path, buf, 1024)
    return buf.value if n else path


def main():
    root = os.path.realpath(tempfile.mkdtemp(prefix="leasekey-"))
    long_dir = os.path.join(root, "Long Folder Name")
    os.mkdir(long_dir)
    open(os.path.join(long_dir, "exists.txt"), "w").close()
    subprocess.run(["cmd", "/c", "mklink", "/J", os.path.join(root, "jlink"), long_dir],
                   capture_output=True)
    short_dir = os.path.basename(short_name(long_dir))      # LONGFO~1 if 8.3 is on
    drive, rest = root[0], root[2:]
    msys = "/" + drive.lower() + rest.replace("\\", "/")

    same_existing = [
        ("absolute, as Claude Code sends it", root + "\\Long Folder Name\\exists.txt"),
        ("upper case", (root + "\\Long Folder Name\\exists.txt").upper()),
        ("lower case, forward slashes", (root + "/long folder name/exists.txt").lower().replace("\\", "/")),
        ("8.3 short name", root + "\\" + short_dir + "\\EXISTS.TXT"),
        ("relative to cwd", "Long Folder Name/exists.txt"),
        ("with .. segment", ".\\jlink\\..\\Long Folder Name\\exists.txt"),
        ("Git Bash /c/ form", msys + "/Long Folder Name/exists.txt"),
        ("\\\\?\\ prefix", "\\\\?\\" + root + "\\Long Folder Name\\exists.txt"),
        ("through a junction", "jlink\\exists.txt"),
        ("trailing dot", "Long Folder Name\\exists.txt."),
    ]
    same_new = [
        ("new file, long folder", "Long Folder Name\\new-file.txt"),
        ("new file, upper case", "LONG FOLDER NAME\\NEW-FILE.TXT"),
        ("new file, 8.3 folder", short_dir + "\\new-file.txt"),
        ("new file, junction", "jlink/new-file.txt"),
    ]
    same_existing.append(("default data stream", "Long Folder Name\\exists.txt::$DATA"))

    def show(label, path, key):
        shown = path.replace(root, "<root>").replace(root.upper(), "<ROOT>") \
                    .replace(root.lower().replace("\\", "/"), "<root>").replace(msys, "/<root>")
        print(f"  {label:36} {shown:48} -> {key.replace(root.lower().replace(chr(92), '/'), '<root>')}")

    bad = 0
    for title, group in (("one existing file", same_existing), ("one file not created yet", same_new)):
        print(title)
        keys = set()
        for label, path in group:
            key = lease_key(path, root)
            keys.add(key)
            show(label, path, key)
        if len(keys) != 1:
            bad += 1
            print("  !! more than one key")
    rel = lease_key(root.upper() + "\\" + short_dir + "\\EXISTS.TXT", root, root)
    print("with the project root given:", rel)
    bad += rel != "long folder name/exists.txt"
    os.rmdir(os.path.join(root, "jlink"))
    os.remove(os.path.join(long_dir, "exists.txt"))
    os.rmdir(long_dir)
    os.rmdir(root)
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
