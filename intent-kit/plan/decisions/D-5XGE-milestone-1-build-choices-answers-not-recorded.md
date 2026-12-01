---
id: D-5XGE
date: 2026-12-01
status: active
replaces: D-5J0K
from: [I-HHXT, I-VVZK, I-G4SX, I-4XFH, I-P4RS, R-RCWK, R-CVHE, R-Y7YQ, R-25QW, R-53Y1, R-XHF6]
agreed_by: [Jamie]
---
# Milestone 1 build choices, with answers no longer recorded as intent by the hub

**Decision:** The milestone 1 build choices of D-5J0K stand, except item 7: the hub no
longer records the owner's answers (or overturns, or held-item replies) as intent, so
nothing waits on recording them.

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
7. **An answer is kept verbatim in the hub and sent to the worker at once**, with or
   without an intent-kit. It reaches the steward like a chat message, which judges whether
   it is intent and captures it if so (R-XHF6).

**Why:** items 1 to 6 as in D-5J0K, confirmed by the owner (I-HHXT). Item 7 changes
because answers and overturns are judged like chat messages, not recorded as intent
automatically (I-P4RS); with no automatic recording, there is nothing whose failure
should stop an answer reaching the worker.
**Alternatives considered:** as in D-5J0K. For item 7: keeping the old rule for answers
the steward later captures (it would delay the worker on the steward's turn for no gain).
**Revisit if:** the state file is slow anyway, the owner wants a different default
retention, or answers need to reach the record even when the steward doesn't capture
them.