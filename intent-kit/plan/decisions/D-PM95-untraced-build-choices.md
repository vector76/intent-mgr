---
id: D-PM95
date: 2026-11-28
status: provisional
from: [I-HHXT, I-G4SX, I-5DAC, R-CVHE, R-ZDAP, R-RCWK, R-KVHS, R-ANHM, E-4QA4]
agreed_by: []
---
# Build choices found by the hand audit, and made in fixing it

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
5. **A guard block holds the work item even when the worker then asked a question.** The
   hold reason says the question also waits, and the question can still be answered as
   usual. Parking it instead would let the owner answer the question without seeing the
   block (E-4QA4).
6. **No run starts without the guard.** If the guard can't be installed (its rules fail
   to load, or the hub can't find its own binary), a worker's item is held and a
   steward's turn is reported in the chat, with the reason. This replaces D-5PMA item 6
   ("not installed until it has rules"), which was right only while the rules weren't
   there yet.
