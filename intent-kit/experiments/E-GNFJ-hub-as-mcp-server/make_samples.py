"""Turn full logs in raw/ (not committed) into trimmed, publishable files in samples/.

Machine paths are replaced with <TEMP>, <HOME> and <USER>; long strings are cut.
Also writes the goal packet exactly as a worker received it, with the generated tool section.
"""
import json

from hub import openapi
from lab import HERE, RAW, packet, scrub, tools_section

OUT = HERE / "samples"
OUT.mkdir(exist_ok=True)
(OUT / "openapi.json").write_text(json.dumps(openapi(), indent=1) + "\n", encoding="utf-8")
(OUT / "tools-generated.md").write_text(tools_section("generated") + "\n", encoding="utf-8", newline="\n")
(OUT / "packet-goal-format-generated.md").write_text(packet("goal-format", "generated"), encoding="utf-8", newline="\n")

# hub logs: what the fake hub received in one run of each kind
for run in ("t1-generated-bash", "t1-generated-powershell", "t1-handwritten-powershell", "t2-free-bash",
            "t2-stdin-powershell", "t3-bash", "t4-bash-150", "t4-bash-150-hint"):
    src = RAW / f"{run}.summary.json"
    if not src.exists():
        continue
    s = json.loads(src.read_text(encoding="utf-8"))
    lines = [json.dumps(scrub(e, 600), ensure_ascii=False) for e in s["hub_log"]]
    (OUT / f"hub-log-{run}.jsonl").write_text("\n".join(lines) + "\n", encoding="utf-8", newline="\n")
    calls = [{"at_s": c["t"], "returned_s": c["t_result"], "tool": c["tool"], "in_subagent": c["in_subagent"],
              "input": c["input"], "is_error": c["is_error"], "result": c["result"]} for c in s["calls"]]
    (OUT / f"agent-calls-{run}.json").write_text(json.dumps(scrub(calls, 700), indent=1, ensure_ascii=False) + "\n", encoding="utf-8", newline="\n")
print("wrote", len(list(OUT.iterdir())), "files to samples/")
