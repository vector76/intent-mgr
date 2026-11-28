---
id: D-PM95
date: 2026-11-28
status: provisional
from: [I-HHXT, I-G4SX, I-5DAC, R-CVHE, R-ZDAP, R-RCWK]
agreed_by: []
---
# Choices found in the code with no decision behind them

**Decision:** The hand audit of 2026-11-28 found these choices built into the hub with
nothing in the record authorizing them. They are recorded here so the owner can confirm
or overturn them (the escalation rule, I-4XFH). Each was a small, reversible choice made
while building.

1. **The UI polls for changes every two seconds** instead of holding a server-sent-event
   stream open per page. The founding design (4.2 and section 7) planned server-sent
   events; the switch followed the owner's report that pages were slow to render
   (I-5DAC). D-5J0K says only "plain JavaScript instead of htmx".
2. **The UI renders the Markdown that agents write** (steward messages, questions,
   restatements, decisions, reports, notes, follow-ups), escaping everything else and
   allowing only http(s) and the hub's own links. The owner's own words are shown exactly
   as typed, never rendered.
3. **The goal packet carries the decisions in full only up to 30,000 characters.** Past
   that, it lists the decision files and tells the worker to read them, so the packet
   stays a manageable size.
4. **The binary and client are named `imgr`**, while the folder, repository and Go module
   are `intent-mgr`. The founding design's section 7 settled this up front and the owner's
   "Start building" accepted that outline; no entry records the name on its own.
