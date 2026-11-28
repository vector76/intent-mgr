---
id: D-1PB8
date: 2026-11-28
status: replaced-by D-5J0K
from: [I-VVZK, I-G4SX, I-4XFH, R-RCWK, R-CVHE, R-Y7YQ]
agreed_by: []
---
# Milestone 1 build choices, made without asking

**Decision:** Small choices made while building milestone 1, for the owner to confirm or
overturn. Each is cheap to change and touches nothing outside the hub (I-4XFH):

1. **No outside dependencies.** The hub's state is one JSON file in its data folder,
   written atomically, instead of SQLite. The design names SQLite (founding design 4.3,
   section 7); a pure-Go SQLite driver would have meant downloading third-party code, and
   the hub's database is small, local and losable.
2. **Plain JavaScript instead of htmx** for the UI's live updates: the page listens to a
   server-sent-event stream and re-fetches its main part when something changes. Same
   reason; the look and behavior are what htmx would give.
3. **The UI's forms call the same hub operations as the REST API**, in the same process,
   rather than the browser calling the REST API with a token. Answering in the browser
   and with `imgr answer` run the same code, so both record the owner's words the same
   way (R-CVHE).
4. **Defaults:** port 7420, two workers at once, Sonnet as the default worker model, a
   60-minute limit per run; the data folder is the user's config folder
   (`intent-mgr` under it), overridden by `IMGR_HOME`.
5. **Workers don't commit.** The packet tells them not to commit, push or switch
   branches, since landing isn't in milestone 1.
6. **Identifiers:** work items get a random `W-` identifier like the kit's; questions,
   provisional decisions, notes, follow-ups and runs are numbered per hub (Q-3, PD-2,
   NT-1, FU-1, run-7); workers get generated names (amber-heron).
7. **An answer that can't be recorded as intent isn't sent.** If the project's intent-kit
   refuses the entry (a likely secret, no author set), the answer stays saved in the hub,
   the worker stays parked, and the owner is told why. A project without intent-kit gets
   its answers kept in the hub only, with a note saying so.

**Why:** milestone 1 is built without stopping for questions (I-VVZK); these are the
provisional kind under the escalation rule (I-4XFH).
**Alternatives considered:** SQLite through a downloaded driver; htmx from a CDN; the
browser calling the REST API with the owner's token.
**Revisit if:** the state file grows enough to be slow, the UI needs more than refresh on
change, or the owner wants any of these the other way.
