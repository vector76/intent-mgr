---
id: D-5J0K
date: 2026-11-28
status: active
replaces: D-1PB8
from: [I-HHXT, I-VVZK, I-G4SX, I-4XFH, R-RCWK, R-CVHE, R-Y7YQ, R-25QW, R-53Y1]
agreed_by: [Jamie]
---
# Milestone 1 build choices, as confirmed

**Decision:** The choices made while building milestone 1 (D-1PB8), confirmed by the owner
(I-HHXT), with two additions the owner asked for:

1. **The hub's state is one JSON file** in its data folder, written atomically, not SQLite.
   **It doesn't grow indefinitely:** a work item that ended is deleted from it, with its
   workers, runs and their logs, questions, decisions, notes, follow-ups and history, a
   set time after it ends (R-25QW). The hub checks hourly. The time is a setting
   (`imgr settings --retain-days`, or the UI); the default of 90 days is a provisional
   choice. An ended item with decisions still waiting to be confirmed is kept until the
   owner confirms or overturns them, so nothing is deleted before it is reviewed.
2. **Plain JavaScript instead of htmx** for the UI's live updates.
3. **The UI's forms call the same hub operations as the REST API**, in the same process.
4. **Defaults:** port 7420, two workers at once, a 60-minute limit per run, the data folder
   under the user's config folder (`IMGR_HOME` overrides it). **The worker model is an
   option the tool provides** (R-53Y1): `imgr serve --model` gives the starting value,
   `imgr settings --model` or the UI changes it while the hub runs, and a work item's own
   model overrides it. Sonnet is the starting default.
5. **Workers don't commit**, push or switch branches.
6. **Identifiers:** random `W-` for work items; Q-, PD-, NT-, FU- and run- numbered per
   hub; generated worker names.
7. **An answer that can't be recorded as intent isn't sent**; a project without
   intent-kit keeps answers in the hub only, with a note saying so.

**Why:** the owner confirmed each (I-HHXT); retention and the model setting are what the
owner added.
**Alternatives considered:** as in D-1PB8. For retention: deleting at once when an item
ends (loses the history the UI shows while it is still fresh), or never (the file grows
for good).
**Revisit if:** the state file is slow anyway, or the owner wants a different default
retention.
