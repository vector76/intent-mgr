"""T5: does a permission rule naming the client match the calls agents actually write?

Run outside auto mode (`--permission-mode default`, where a headless session has nobody to
approve a shell command) so the rule's effect is visible: without a rule the client's calls
are refused, with `Bash(imgr *)` those that are plain client calls go through.

Usage: python t5_allow_rule.py [norule|rule ...]
"""
import sys

from lab import imgr_calls, packet, run_worker, save

CASES = {"norule": [], "rule": ["--allowedTools", "Bash(imgr *)"]}

if __name__ == "__main__":
    for case in sys.argv[1:] or CASES:
        s = run_worker("t5-" + case, packet("goal-format", "generated"), mode="default", extra_args=CASES[case])
        v = {"case": case, "args": CASES[case], "permissionMode": s["permissionMode"],
             "client_calls": [{"command": c["input"]["command"], "refused": bool(c["is_error"]), "output": c["result"][:300]} for c in imgr_calls(s)],
             "hub_saw": [(e["command"], e["status"]) for e in s["hub_log"]],
             "permission_denials": s["result"]["permission_denials"],
             "final_message": s["result"]["result"]}
        save(f"results/t5/{case}.json", v)
        print(case, s["permissionMode"], "| hub saw:", v["hub_saw"])
        for c in v["client_calls"]:
            print("   ", "REFUSED" if c["refused"] else "ran    ", c["command"][:140].encode("ascii", "replace").decode().replace("\n", " "))
