---
id: E-GNFJ
date_started: 2026-11-27
status: planned
kind: test
question_from: [I-Z63A, I-PKWE, I-F74Q]
---
# Will a headless worker use the hub's command-line client?

Experiment 7 of the founding design ([docs/founding-design.md](../../../docs/founding-design.md), section 8).

**Question:** Give a headless worker `ask`, `reserve` and similar commands, as a thin command-line client that calls a REST API. Does the agent use them as instructed under a goal packet? Does long text with quotes and newlines get through intact, in Git Bash and in PowerShell? Is a tool section generated from the client's help text enough for the agent to use it correctly?

The founding design first had these tools as an MCP server. The owner chose a REST API with a thin command-line client instead (I-F74Q), so this experiment tests that. The folder keeps its original name.

**Depends on:** experiment 1.

**Design that rests on it:** founding design 4.6 (goal packet and hub tools).

**Method:** not run yet. Run it in its own Claude Code session; keep any code and data in this folder.

**Result:** none yet.

**What it changed:** nothing yet.
