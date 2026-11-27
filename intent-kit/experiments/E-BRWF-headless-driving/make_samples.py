"""Turn the full event logs in raw/ (not committed) into trimmed, publishable samples/.

Long strings are cut, long lists shortened, and the lists that describe this
machine's setup (tools, plugins, skills, MCP servers) are replaced by counts.
Home-directory paths are replaced with `~`.
"""
import json
import pathlib
import re

HERE = pathlib.Path(__file__).resolve().parent
HOME = str(pathlib.Path.home())
SETUP_LISTS = {"tools", "mcp_servers", "slash_commands", "terminal_slash_commands", "agents", "skills", "plugins"}
DROP = {"signature", "messaging_socket_path"}


def clean_str(s, n):
    for h in (HOME, HOME.replace("\\", "\\\\"), HOME.replace("\\", "/"), HOME.replace("\\", "-").replace(":", "-")):
        s = s.replace(h, "~")
    s = re.sub(r"C--Users-[A-Za-z0-9]+", "~", s)
    return s if len(s) <= n else s[:n] + f"...(+{len(s) - n} chars)"


def trim(o, n=200, key=None):
    if isinstance(o, str):
        return clean_str(o, n)
    if isinstance(o, list):
        if key in SETUP_LISTS:
            return f"<{len(o)} items>"
        return [trim(x, n) for x in o[:5]] + ([f"<+{len(o) - 5} more>"] if len(o) > 5 else [])
    if isinstance(o, dict):
        return {k: trim(v, n, k) for k, v in o.items() if k not in DROP}
    return o


(HERE / "samples").mkdir(exist_ok=True)
for src in sorted((HERE / "raw").glob("*.jsonl")):
    lines = []
    for line in src.read_text(encoding="utf-8").splitlines():
        lines.append(json.dumps(trim(json.loads(line)), ensure_ascii=False))
    (HERE / "samples" / src.name).write_text("\n".join(lines) + "\n", encoding="utf-8")
    print(src.name, len(lines))
