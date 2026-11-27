---
id: E-BRWF
date_started: 2026-11-27
status: planned
kind: test
question_from: [I-ANND, I-PKWE]
---
# Can `claude -p` be driven headless, turn by turn?

Experiment 1 of the founding design ([docs/founding-design.md](../../../docs/founding-design.md), section 8).

**Question:** With stream-json input and output: does multi-turn work, what do session IDs look like, how do `--resume` and `--fork-session` behave, how is a run interrupted, and what do errors and exits look like?

**Depends on:** nothing; most other experiments build on it.

**Design that rests on it:** founding design 4.6 (how a worker runs), 4.7 (parking and resuming).

**Method:** not run yet. Run it in its own Claude Code session; keep any code and data in this folder.

**Result:** none yet.

**What it changed:** nothing yet.
