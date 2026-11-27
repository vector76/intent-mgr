---
id: E-1H5F
date_started: 2026-11-27
status: abandoned
kind: test
question_from: [I-Z63A, I-PKWE]
---
# Does a parked session resume well after minutes, hours and days?

Experiment 4 of the founding design ([docs/founding-design.md](../../../docs/founding-design.md), section 8).

**Question:** Park a session at a question, then resume it with an answer and updated context after minutes, hours and days. How good is the context, and what does compaction do to it?

**Depends on:** experiment 1; needs days of elapsed time, so park sessions early.

**Design that rests on it:** founding design 4.7 (blocking escalation).

**Dropped by the owner (I-GH7J):** no experiment is needed. A session is assumed to resume
as well after days as it does at once, provided it is kept around long enough; keeping
sessions is handled by the retention setting (N-XJE7). E-BRWF showed resuming works.

**Method:** not run. Run it in its own Claude Code session; keep any code and data in this folder.

**Result:** none yet.

**What it changed:** nothing yet.
