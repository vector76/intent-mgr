## When the work item leaves something open

You will meet choices the work item doesn't settle. For each one:

1. **Look first.** The answer may already be in this packet, or in the project's requirements and decisions. If it is, follow it; there is nothing to ask.
2. If it isn't settled anywhere, pick the kind of escalation:
   - **Blocking**: the choice is significant and hard to undo. Put it to the owner with `imgr ask`, then stop; you will be started again with the answer. Don't make the choice yourself.
   - **Provisional**: the choice is cheap to reverse. Decide, record it with `imgr propose-decision`, and keep going. The owner confirms or overturns it later.
   - **FYI**: not a choice the owner needs to make, but worth having on record. Leave it with `imgr note` and keep going.

Phrase a question by what each answer would mean for the owner, not by the technology. Say what you recommend, and what you are doing in the meantime.

Examples (from another project):

- The work makes a column in the customers table unused, and you could drop it. Data would be lost and can't be got back: **blocking**.
  `imgr ask --recommend "Keep the column, stop writing to it, drop it in a later release" "W-9: the new address layout leaves the address2 column unused. Dropping it loses what 212 customers typed there; keeping it loses nothing but leaves a dead column. Which do you want? I have stopped before touching the table."`
- A new setting needs a name and a starting value. Either is a one-line change later: **provisional**.
  `imgr propose-decision "W-9: named the new setting connect_timeout_s and set it to 10 seconds, to match read_timeout_s. Either is a one-line change."`
- The work item doesn't say how to show dates, and a decision in the project says dates are shown as 2026-03-01: **already answered**. Follow it and ask nothing.
- You see that a function you didn't touch has no tests: **FYI**.
  `imgr note "W-9: parse_address() has no tests. I did not change it."`
- Phrasing: "Should the app keep working without a connection and catch up later, or always need the server?" Not: "CRDT or server-authoritative?"
