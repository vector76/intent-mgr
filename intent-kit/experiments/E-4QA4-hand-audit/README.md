---
id: E-4QA4
date_started: 2026-11-28
status: done
kind: test
question_from: [I-04J9, I-YK7Z, I-KN6M]
---
# What does a full audit of this project find, and what would an automated one need?

**Question:** The owner wants drift between the record and the work found by an in-depth
audit of the current state, not by a marker in git, with the findings fed into a
reconciliation (I-04J9, I-YK7Z). Before building that into the tool, run one by hand on
this project (I-KN6M): what does it find, which checks find real problems and which are
noise, and what does it cost? It started from a steward that called milestone 1 "the next
big target" after milestones 1 and 2 were built.

## Method

2026-11-28, in a plain Claude Code session (Opus). Six read-only subagents ran in
parallel, one per link of the chain, each under a common brief ([brief.md](brief.md)) and a
fixed findings format: what is wrong, where, the evidence, the fix, whether an agent can
fix it under the rules or the owner must decide, and a confidence.

| Link | Findings file |
|---|---|
| the owner's words in every recorded session → intent entries | [1-intent-capture.md](1-intent-capture.md) |
| intent entries → vision | [2-intent-vision.md](2-intent-vision.md) |
| vision → requirements, decisions, founding design, README, `kit.py check` | [3-vision-requirements.md](3-vision-requirements.md) |
| milestone 1 requirements → code and tests | [4-m1-code.md](4-m1-code.md) |
| milestone 2 requirements → code and tests | [5-m2-code.md](5-m2-code.md) |
| code → requirements (untraced behavior) | [6-untraced-code.md](6-untraced-code.md) |

The session then checked the findings: every code claim marked high-stakes was confirmed
by reading the code (the order of cases in `settle`, the UI's form routes, the guard's
install condition, replies captured as intent). It reconciled what an agent can fix under
the rules and listed the rest for the owner.

## Result

**59 findings** across the six links, with overlaps (several links found the same thing
from different sides). None of the six links came back empty.

- **Why the steward was wrong:** the steward read only the vision and the hub's empty
  work list. The vision had no milestone 2 at all and described milestone 1 as a plan;
  the requirements carried no status, though the vision says unbuilt items are marked
  "not yet implemented" on the spec (I-V6FZ); the README said milestone 2 was "in
  progress" while the founding design said built. Three links found this independently.
- **The owner's words:** almost all captured. Four short go-aheads may be intent, and the
  project has no rule for when an acceptance counts (1-intent-capture F5). All nine
  messages marked `[program?]` were correctly programs.
- **Vision:** 14 findings: milestone 2 and the steward missing; six stale points
  (a settled open question still open, a finished phase described as current); three
  readings that overstated or misplaced what the owner said.
- **Requirements and documents:** 16 findings: requirement wording behind the decisions it
  cites, citations that don't support the requirement, the founding design contradicting
  itself and the decisions (the binary's name, workers committing, server-sent events),
  two provisional decisions with built work resting on them.
- **Code against requirements:** of 24 requirements, 13 fully built and 11 partly built,
  none missing. The real defects found by reading code paths, not names or tests:
  - a refusal followed by a "done" report ends the item instead of holding it (R-SP1X);
  - a guard block followed by a question parks the item and hides the block (R-KVHS);
  - if the guard's rules fail to load, workers run unguarded and nothing says so (R-ANHM);
  - the UI's form routes take no token, so an agent on the machine could approve its own
    acceptance checks or post to the chat as the owner (R-T91M, R-PMNJ).
  All Go tests pass; each defect sat on a path the tests don't exercise.
- **Untraced code:** replies to held items and overturns are always recorded as intent,
  with nothing authorizing it; chat and steward runs are never deleted; retention deletes
  answers kept only in the hub; turning the steward off also stops the owner's answers
  reaching it; two UI choices have no decision. Nothing in the code pushes.
- **One finding rejected:** that the vision's cutover section misreads the owner by not
  listing the guard trial as a condition. That condition was this session's own
  proposal, explained to the owner and not adopted; leaving it out is accurate.

**Cost:** each subagent ran 2.5 to 5 minutes (wall clock about 5 minutes in parallel),
with 105,000 to 195,000 tokens each, about 930,000 in all, plus the main session's
checking and reconciliation.

## What it changed

- The vision gained milestone 2, the steward and its accepted defaults, and the
  accepted milestone 1 build choices; stale points were fixed.
- Every requirement now carries a status (built, or partly built with what's missing),
  following I-V6FZ. R-XHF6, R-25QW and R-PNKX were brought in line with the decisions and
  intent they rest on, two requirements re-cited, and R-4KRE added for the runner points
  the owner accepted in I-89JY.
- D-PM95 records four built choices that had no decision, for the owner to confirm.
- The founding design, README and N-0TBB were corrected where they disagreed with what is
  built.
- Code defects and owner decisions are not fixed here; they are listed for the owner.

## Notes for the automated audit

- **Worth automating first:** grep the vision for every ID the requirements cite (found
  the most important problem in seconds); compare each requirement's wording with the
  decisions it cites; compare status words across documents; check each open question
  against later entries.
- **Code against requirements needs real reading.** The defects were in the order of
  cases in a switch, a flag's meaning against its help text, and a role check present on
  one surface (the API) and missing on another (the UI). Names and test names would have
  said "built". The useful question per requirement was "which paths do the tests
  exercise, and which do they not".
- **Short answers need their questions.** An answer to numbered options with no quoted
  question (I-V6FZ) can only be checked against the transcript.
- **Noise:** hedge-level overstatements and wording that reads as history are real but
  low value; rank them last. Recaps, experiment launches and program prompts in the
  capture check.
- **The ledger works.** The capture check produced a "reviewed, not intent" table; reusing
  it means later audits review only new messages without relying on a git position.
- **A post-build status note can look like authorization.** The founding design's
  milestone 2 status paragraph describes the code, so it can seem to authorize behavior
  nothing earlier asked for. An automated check should weigh it below requirements and
  decisions.
