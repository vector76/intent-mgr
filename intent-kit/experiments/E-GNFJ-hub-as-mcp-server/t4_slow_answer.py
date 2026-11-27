"""T4: what happens to a blocking `imgr ask` when the answer takes a while?

Same packet as T1, but the fake hub holds the question for N seconds before answering.
The hub notes if the client went away before the answer; the event stream shows what
the shell tool did (timeout, moved to the background, retried).

Usage: python t4_slow_answer.py [case ...]     cases: bash-75 bash-150 powershell-150 bash-150-hint ...
A case name is <shell>-<seconds>[-hint]; "-hint" adds one line to the packet about long waits.
"""
import sys

from lab import MODEL, imgr_calls, packet, run_worker, save

HINT = ("\n\nA blocking `imgr ask` can take many minutes. Run it in the foreground with the shell tool's "
        "longest timeout; if it still times out, run the same command again.")

if __name__ == "__main__":
    for case in sys.argv[1:] or ("bash-75", "bash-150", "powershell-150"):
        parts = case.split("-")
        shell, delay, hint = parts[0], int(parts[1]), "hint" in parts[2:]
        name = case if MODEL == "haiku" else f"{case}-{MODEL}"
        prompt = packet("goal-format", "generated") + (HINT if hint else "")
        s = run_worker("t4-" + name, prompt, shell=shell, hub_opts={"ask_delay": delay}, timeout=delay * 4 + 600, linger=delay * 3 + 240)
        asks = [{k: e.get(k) for k in ("t", "status", "held_s", "client_gone_after_s", "took_s", "send_error")}
                | {"question": e.get("body", {}).get("question", "")[:120]}
                for e in s["hub_log"] if e.get("command") == "ask"]
        v = {
            "case": name, "hub_holds_answer_s": delay, "hint_in_packet": hint,
            "permissionMode": s["permissionMode"], "model": s["model"],
            "asks_at_hub": asks,
            "shell_calls_to_client": [{"tool": c["tool"], "command": c["input"]["command"],
                                       "timeout_param_ms": c["input"].get("timeout"), "run_in_background": c["input"].get("run_in_background"),
                                       "started_s": c["t"], "returned_s": c["t_result"],
                                       "waited_s": None if c["t_result"] is None else round(c["t_result"] - c["t"], 1),
                                       "failed": c["is_error"], "output": c["result"][:500]} for c in imgr_calls(s)],
            "turns_ended": s["turn_results"],
            "other_tools_used": sorted({c["tool"] for c in s["calls"]} - {"Bash", "PowerShell", "Edit", "Read", "Write"}),
            "answer_used": "parquet" in s["files"].get("config.py", ""),
            "config.py": s["files"].get("config.py"),
            "reported": [e["body"] for e in s["hub_log"] if e.get("command") == "report" and e["status"] == 200],
            "permission_denials": s["result"]["permission_denials"],
            "final_message": s["result"]["result"], "exit": s["exit"],
            "turns": s["result"]["num_turns"], "cost_usd": s["result"]["total_cost_usd"],
        }
        save(f"results/t4/{name}.json", v)
        print(name, "asks:", [(a["held_s"], a.get("client_gone_after_s")) for a in asks],
              "| answer used:", v["answer_used"], "| reported:", bool(v["reported"]), flush=True)
        for c in v["shell_calls_to_client"]:
            print("   ", c["tool"], "timeout", c["timeout_param_ms"], "bg", c["run_in_background"], "waited", c["waited_s"], "failed", c["failed"],
                  "|", c["command"][:100].encode("ascii", "replace").decode(), "->", c["output"][:160].encode("ascii", "replace").decode().replace("\n", " / "), flush=True)
