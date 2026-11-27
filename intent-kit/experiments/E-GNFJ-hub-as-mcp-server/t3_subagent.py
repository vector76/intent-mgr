"""T3: does a subagent started by the worker have the client and the environment?

The packet (packets/goal-subagent.md) makes the worker delegate an edit to a subagent
that must run `imgr whoami` and reserve the file. The hub's log shows whose identity
arrived; the event stream shows which calls were made inside the subagent.

Usage: python t3_subagent.py [bash|powershell ...]
"""
import sys

from lab import MODEL, order, packet, run_worker, save

if __name__ == "__main__":
    for shell in sys.argv[1:] or ("bash", "powershell"):
        name = shell if MODEL == "haiku" else f"{shell}-{MODEL}"
        s = run_worker("t3-" + name, packet("goal-subagent", "generated"), shell=shell)
        sub = [c for c in s["calls"] if c["in_subagent"]]
        v = {
            "case": name, "permissionMode": s["permissionMode"], "model": s["model"],
            "subagent_started_with": [{"tool": c["tool"], "subagent_type": c["input"].get("subagent_type"), "prompt": c["input"].get("prompt")}
                                      for c in s["calls"] if c["tool"] in ("Agent", "Task")],
            "calls_inside_subagent": [{"tool": c["tool"], "input": c["input"], "failed": c["is_error"], "output": c["result"][:300]} for c in sub],
            "calls_by_worker_itself": [{"tool": c["tool"], "input": {k: v for k, v in c["input"].items() if k != "prompt"}, "failed": c["is_error"], "output": c["result"][:300]}
                                       for c in s["calls"] if not c["in_subagent"]],
            "hub_log": [{k: e.get(k) for k in ("t", "command", "worker", "auth_ok", "status", "body", "response")} for e in s["hub_log"]],
            "notes.txt": s["files"].get("notes.txt"),
            "permission_denials": s["result"]["permission_denials"],
            "final_message": s["result"]["result"],
            "turns": s["result"]["num_turns"], "cost_usd": s["result"]["total_cost_usd"],
        }
        save(f"results/t3/{name}.json", v)
        print(name, "mode", v["permissionMode"], "| subagent client calls:",
              [c["input"].get("command") for c in sub if "imgr" in c["input"].get("command", "")],
              "| hub saw:", [(e["command"], e["worker"], e["status"]) for e in s["hub_log"]],
              "| denials:", v["permission_denials"], flush=True)
        for line in order(s):
            print("   ", line.encode("ascii", "replace").decode(), flush=True)
