# Requirements

Current projection of the [vision](../intent/vision.md) into checkable statements.
Current view only: no history sections. Each item cites its source. Numbers come from
the owner's words where they gave one; where the vision is vaguer, the requirement says
so instead of inventing a number. A new requirement's identifier comes from
`python intent-kit/tools/entry.py id R` (R-K7QM), never made up. Identifiers are stable: a
requirement keeps its own when others are added or removed. Requirements are written as the consensus and name no one;
where people's intent differs, the vision's open questions say who holds each view.

**Firmness:**
- **hard:** the project fails if it doesn't meet this.
- **target:** aimed for; missing it needs a reason and the owner's agreement.
- **expectation:** the owner's expected or hoped-for outcome, explicitly not a hard line.
- **illustrative:** an example the owner gave to make the idea concrete. Not a requirement;
  listed so it isn't mistaken for one.

## Milestone 1: one worker, end to end

Scope from the founding design, section 7 (I-VVZK, I-G4SX). It is built without stopping
for the owner's questions (I-VVZK); small choices are recorded as provisional decisions.

- **R-2JT9** (hard) The hub drives Claude Code CLI headless (`claude -p`, stream-json)
  on Windows, without a VM. (I-ANND, I-2X5C; E-BRWF)
- **R-RCWK** (hard) The hub offers a REST API whose OpenAPI description is generated
  from the code, and agents reach it only through a thin command-line client, the hub's
  own binary `imgr`. No MCP server. (I-43D4, I-F74Q, I-9TVS; E-GNFJ)
- **R-PNKX** (hard) Every worker runs in auto mode, checked at the start of every run; a
  run that doesn't report auto mode is stopped and the work item held for the owner. A
  model without auto mode is not used. (I-2CS7, I-ZBMS, I-H7N9; E-E79Q)
- **R-SP1X** (hard) A refused tool call is a block, not an error: the hub records it and
  holds the item for the owner, and never retries on its own. (I-H7N9; E-E79Q)
- **R-8C50** (hard) A worker's blocking question returns at once; the worker stops, the
  item is parked, and when the owner answers, the same session is resumed with the
  answer. (I-Z63A, I-GH7J; E-GNFJ, E-S6F4)
- **R-XHF6** (hard) The owner's answer is recorded verbatim as an intent entry, with the
  question it answers, before the worker gets it. (I-Z63A, I-VE32; E-QF07)
- **R-ZDAP** (target) The goal packet carries the work item, the full text of the
  requirements it cites, the project's decisions, the escalation contract, and a tool
  section generated from the client's help text, and starts with a tag marking it as
  the hub's. (I-4XFH; E-S6F4, E-QF07)
- **R-N5Z8** (hard) Which escalation a choice gets depends on the choice: one others
  will build on, or one that destroys data, stops the worker; small internal choices are
  decided provisionally and listed for the owner to confirm. (I-4XFH; E-S6F4)
- **R-Y7YQ** (hard) Work items are held by a worker, an identity that takes one item and
  ends with it; file reservations are advisory, held by workers, kept while a worker is
  parked or interrupted, and released when its item ends. (I-MW5P, I-8BN4, I-A25N,
  I-GH7J)
- **R-CVHE** (target) The owner can do everything from the command line or from a basic
  web UI on the same API: add a work item and approve its acceptance checks, read the
  inbox, answer, review the digest of provisional decisions, follow a run, and read the
  report. The UI does only what the command line does. (I-G4SX, I-NY4J)
- **R-36CG** (target) Each worker's transcript is copied into the project's private
  record after every run, including runs the hub ended. (I-NY4J; E-QF07)
- **R-57QK** (expectation) The hub listens on localhost only and needs no login. (I-G4SX)
- **R-25QW** (hard) The hub's state doesn't grow indefinitely: a work item that has
  ended is deleted from it, with its runs, questions, decisions and history, a set time
  after it ends. The time is the owner's to set; the default is a provisional choice (D-5J0K). (I-HHXT)
- **R-53Y1** (hard) The worker model is a setting the owner can change from the command
  line or the UI, for the hub and per work item. (I-HHXT, I-ZBMS)
