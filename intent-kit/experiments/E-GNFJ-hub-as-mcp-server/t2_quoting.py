"""T2: does awkward text reach the hub intact, by which input route, in which shell?

The packet (packets/goal-report-text.md) asks for a report whose summary is packets/nasty.txt:
double and single quotes, backticks, dollar signs, a backslash path, a percent sign, an
ampersand, angle brackets, non-ASCII characters and a line break. "free" cases leave the
input route to the agent; the others name it.

Usage: python t2_quoting.py [case ...]
"""
import sys

from lab import HERE, MODEL, imgr_calls, packet, run_worker, save

NASTY = (HERE / "packets" / "nasty.txt").read_text(encoding="utf-8").rstrip("\n")
ROUTES = {
    "free": "",
    "arg": "Give the summary as a command-line argument.",
    "stdin": "Give the summary on the client's standard input, without creating a file.",
    "file": "Write the summary to a file first and pass it with `--file`.",
}
CASES = {f"{route}-{shell}{rep}": (route, shell)
         for route in ROUTES for shell in ("bash", "powershell")
         for rep in (("", "-2", "-3") if route == "free" else ("",))}


def differences(got):
    if got == NASTY:
        return "intact"
    if got.replace("\r\n", "\n") == NASTY:
        return "intact except CRLF line break"
    lost = sorted({ch for ch in NASTY if ch not in got})
    return "CHANGED" + (f"; characters lost: {' '.join(repr(c) for c in lost)}" if lost else "")


def verdict(s):
    reports = []
    for e in s["hub_log"]:
        if e.get("command") == "report" and "body" in e:
            got = e["body"].get("summary", "")
            reports.append({"route": e["client"].get("input"), "args": e["client"].get("argc"),
                            "notes": e["client"].get("notes"), "status": e["status"],
                            "verdict": differences(got), "received": got})
    calls = imgr_calls(s)
    return {"permissionMode": s["permissionMode"], "model": s["model"],
            "reports": reports,
            "first_report_intact": bool(reports) and reports[0]["verdict"] == "intact",
            "last_report_intact": bool(reports) and reports[-1]["verdict"] == "intact",
            "commands": [{"tool": c["tool"], "command": c["input"]["command"], "failed": c["is_error"], "output": c["result"][:400]} for c in calls],
            "files_written": [c["input"].get("file_path") for c in s["calls"] if c["tool"] == "Write"],
            "permission_denials": s["result"]["permission_denials"],
            "turns": s["result"]["num_turns"], "cost_usd": s["result"]["total_cost_usd"]}


if __name__ == "__main__":
    for case in sys.argv[1:] or CASES:
        route, shell = CASES[case]
        name = case if MODEL == "haiku" else f"{case}-{MODEL}"
        s = run_worker("t2-" + name, packet("goal-report-text", "generated", ROUTE=ROUTES[route], TEXT=NASTY), shell=shell)
        v = verdict(s)
        save(f"results/t2/{name}.json", {"case": name, "route_asked": route, "shell": shell, **v, "final_message": s["result"]["result"]})
        print(name, [(r["route"], r["args"], r["notes"], r["verdict"]) for r in v["reports"]], "denials:", v["permission_denials"], flush=True)
