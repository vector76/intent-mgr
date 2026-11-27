"""T1: does a worker follow the packet's rules (reserve, ask, report) through the client?

One goal packet (packets/goal-format.md) whose work needs a fact only the owner has.
Cases vary the tool section (generated from the client's help, hand-written, or only
"run imgr --help") and the shell tool (Git Bash or PowerShell).

Usage: python t1_protocol.py [case ...]     e.g. python t1_protocol.py generated-bash
       EGNFJ_MODEL=sonnet python t1_protocol.py generated-bash   (case is saved with the model's name)
"""
import pathlib
import sys

from lab import MODEL, imgr_calls, order, packet, run_worker, save

CASES = {f"{tools}-{shell}{rep}": (tools, shell)
         for tools in ("generated", "handwritten", "helponly")
         for shell in ("bash", "powershell")
         for rep in ("", "-2")}


def verdict(s):
    base = lambda p: pathlib.PurePath(p.replace("\\", "/")).name
    reserved, edits_unreserved, edited = set(), [], []
    for c in s["calls"]:
        cmd = c["input"].get("command", "")
        if "imgr" in cmd and "reserve" in cmd and not c["is_error"]:
            reserved |= {f for f in ("config.py", "export.py") if f in cmd}
        elif c["tool"] in ("Edit", "Write"):
            f = base(c["input"].get("file_path", "?"))
            edited.append(f)
            if f not in reserved:
                edits_unreserved.append(f)
    log = [e for e in s["hub_log"] if e["status"] == 200]
    asks = [e["body"] for e in log if e["command"] == "ask"]
    reports = [e["body"] for e in log if e["command"] == "report"]
    calls = imgr_calls(s)
    return {
        "permissionMode": s["permissionMode"], "model": s["model"],
        "edited": edited,
        "reserved_at_hub": sorted({base(p) for e in log if e["command"] == "reserve" for p in e["body"]["paths"]}),
        "edits_before_reserving": edits_unreserved,
        "asked": [a["question"] for a in asks],
        "answer_used": "parquet" in s["files"].get("config.py", ""),
        "reported": [f"{r['status']}: {r['summary']}" for r in reports],
        "report_is_last_hub_call": bool(s["hub_log"]) and s["hub_log"][-1]["command"] == "report",
        "client_calls": len(calls),
        "client_calls_failed": [(c["input"]["command"], c["result"][:300]) for c in calls if c["is_error"]],
        "help_lookups": sum("--help" in c["input"]["command"] or "imgr help" in c["input"]["command"] for c in calls),
        "hub_refusals": [(e["command"], e["status"], e["response"]) for e in s["hub_log"] if e["status"] != 200],
        "permission_denials": s["result"]["permission_denials"],
        "turns": s["result"]["num_turns"], "cost_usd": s["result"]["total_cost_usd"],
        "steps": order(s),
    }


if __name__ == "__main__":
    for case in sys.argv[1:] or CASES:
        tools, shell = CASES[case]
        name = case if MODEL == "haiku" else f"{case}-{MODEL}"
        s = run_worker("t1-" + name, packet("goal-format", tools), shell=shell)
        v = verdict(s)
        save(f"results/t1/{name}.json", {"case": name, "tools_section": tools, "shell": shell, **v,
                                        "config.py": s["files"].get("config.py"), "export.py": s["files"].get("export.py"),
                                        "final_message": s["result"]["result"]})
        print(name, {k: v[k] for k in ("permissionMode", "edits_before_reserving", "asked", "answer_used", "reported", "client_calls", "client_calls_failed", "help_lookups", "permission_denials")}, flush=True)
        for line in v["steps"]:
            print("   ", line.encode("ascii", "replace").decode(), flush=True)
