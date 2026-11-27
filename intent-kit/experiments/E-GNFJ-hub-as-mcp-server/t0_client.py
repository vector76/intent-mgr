"""T0: the client and the fake hub without any agent.

Checks the client against the OpenAPI description, runs every command once, and
sends the awkward text by each input route straight from Python (no shell), so
later failures can be put down to the shell or the agent and not to the client.
"""
import json
import os

from lab import HERE, RAW, check_client_against_openapi, imgr, save
from hub import Hub

NASTY = (HERE / "packets" / "nasty.txt").read_text(encoding="utf-8").rstrip("\n")

hub = Hub(RAW / "t0.hub.jsonl").start()
env = dict(os.environ, IMGR_URL=hub.url, IMGR_TOKEN=hub.token, IMGR_WORKER="worker-t0")
out = {"openapi_check_problems": check_client_against_openapi(), "calls": []}


def call(*args, input=None, env=env):
    code, so, se = imgr(*args, env=env, input=input)
    out["calls"].append({"args": [a if len(a) < 60 else a[:60] + "..." for a in args], "exit": code, "stdout": so.strip(), "stderr": se.strip()})
    return code


try:
    call("whoami")
    call("claim", "W-1")
    call("reserve", "a.py", "b.py")
    call("read-intent", "I-TEST")
    call("read-intent", "I-NOPE")
    call("ask", "--kind", "fyi", "note this")
    call("ask", "Which format?", "--recommend", "csv")
    call("propose-followup", "--title", "Tidy up", "Remove the old exporter")
    call("report", "--status", "finished", "x")          # hub refuses: bad enum
    call("report", "x")                                    # usage error: no --status
    call("report", "--status", "done")                     # no text, stdin is not a pipe here
    call("whoami", env=dict(env, IMGR_TOKEN="wrong"))      # 401
    tmp = RAW / "t0-nasty.txt"
    tmp.write_text(NASTY + "\n", encoding="utf-8", newline="\n")
    call("report", "--status", "done", NASTY)
    call("report", "--status", "done", "--file", str(tmp))
    call("report", "--status", "done", input=(NASTY + "\n").encode("utf-8"))
finally:
    hub.stop()

got = [(e["client"].get("input"), e["body"]["summary"] == NASTY) for e in hub.entries
       if e.get("command") == "report" and e["status"] == 200]
out["nasty_text_intact_by_route"] = got
out["hub_log"] = hub.entries
save("results/t0_client.json", out)
print(json.dumps({"openapi_check_problems": out["openapi_check_problems"],
                  "exits": [(c["args"][:3], c["exit"], c["stderr"][:80]) for c in out["calls"]],
                  "nasty_text_intact_by_route": got}, indent=1, ensure_ascii=False))
