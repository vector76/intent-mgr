Checked: all 15 recorded sessions in lists.txt (75 listed messages). 620bdc15: 48 messages in scope (1-48; 49-54 skipped per brief), of which 26 `*`, 2 `c`, 22 unmarked reviewed. 91c9b1e9: 3 messages, 1 `*`, 2 unmarked reviewed. 1b12f606: 5 of 5 `*`. 9 `[program?]` messages in 6 test/brief sessions (00617341, 21c2e367, 39e4f577, 69d0225f, 62d8a007, 64f0c6ec) reviewed. The 5 sessions listing 0 messages (270cec91, 3f43f768, 9b012253, f14345bf, f37fb2d5) were checked in the raw .jsonl: each holds only one SDK-sent brief/goal packet (plus task notifications), so the empty listing is correct and no typed words are lost. Each unmarked message was read with the agent's preceding turn.

### F1: "Start building" (the owner's go-ahead on the agent's milestone-1 definition) is not captured, and nothing else in the log endorses that definition
- kind: uncaptured-intent
- where: session 620bdc15-f829-4767-978e-3bf8e16f82e0, msg 38 (2026-11-28T00:17:42)
- evidence: In I-VVZK the owner asked the agent to propose the first milestone. The agent wrote it into founding design section 7 (hub, runner with park/resume, goal packet with the E-S6F4 contract, inbox/answer/digest, advisory reservations, web UI, tests; binary `imgr`, localhost only) and the owner answered "Start building". The vision's "The first milestone" section cites only I-VVZK (the request for a definition) and I-G4SX (the UI); the rest of section 7's scope has no owner entry behind it. Requirements R-2JT9..R-57QK cite I-5DAC/I-HHXT etc., none of which is this endorsement. The project captures similar go-aheads elsewhere (I-PJVY "Yes, settled", I-89JY "Yes, update 4.6", I-H7N9). Closest entries: I-VVZK, I-G4SX, I-HHXT (which accepts the seven later build choices, not the scope). Ambiguity: it may be read as a plain action request; that's why who is owner.
- fix: capture with --msg 38 --question "The plan settles the binary name (`imgr`), localhost only, and where the database lives up front." (the words can't be understood as agreement without it); then cite the new id from the vision's first-milestone section.
- who: owner
- confidence: medium

### F2: "Yes, update the kit" settles a vision open question (whether intent-kit itself adopts light edits) but isn't captured
- kind: uncaptured-intent
- where: session 620bdc15-f829-4767-978e-3bf8e16f82e0, msg 5 (2026-11-27T18:30:16)
- evidence: The agent had just said the kit repository still says "never edit" and that it listed this as an open question in the vision; the owner's reply decides it (intent about how the project is recorded). Covered in substance by I-VE32 (the loosening itself), and the outcome is visible: METHOD-RULES.md rule 1 now allows light edits. So this is a judgment call: the decision to change the kit upstream rather than only this project's CLAUDE.md has no entry of its own.
- fix: capture with --msg 5 --question "The intent-kit repository itself is unchanged: its philosophy and generated rules still say \"never edit\". I listed that as an open question in the vision." (quote exactly; check the escaped quotes match the transcript), or record in the ledger as covered by I-VE32.
- who: owner
- confidence: low

### F3: "Yes, fold them in" (adopting the E-S6F4 escalation-contract findings into the design) isn't captured, unlike the equivalent auto-mode acceptance I-H7N9
- kind: uncaptured-intent
- where: session 620bdc15-f829-4767-978e-3bf8e16f82e0, msg 32 (2026-11-27T23:31:09)
- evidence: Replies to the recap's "E-S6F4's findings are the only results not in the design yet." The agent then folded the recommended contract into 4.6/4.7 and wrote "I captured no new intent, since these findings are the experiment's". Milestone 1 now ships that contract in the goal packet, so the owner's acceptance matters. The parallel acceptance of auto-mode findings was captured (I-H7N9 "accept the auto mode additions and update the design"), as was I-89JY for the CLI experiment. Closest: I-4XFH (escalation stops by circumstance, from msg 34), which covers the provisional-decision question but not adoption of the contract text.
- fix: capture with --msg 32 --question "E-S6F4's findings are the only results not in the design yet." — or, if the owner holds that folding experiment findings is not intent, record that and note it in the ledger.
- who: owner
- confidence: low

### F4: "go ahead and fold the capture findings into the design" (E-QF07) isn't captured
- kind: uncaptured-intent
- where: session 620bdc15-f829-4767-978e-3bf8e16f82e0, msg 28 (2026-11-27T20:23:19)
- evidence: Same pattern as F3, for the transcript-capture experiment's findings (worker identity records authorship, headless capture rules). Understandable without a question. Weaker than F3: the design points it brought in are mostly the experiment's mechanics, and authorship-by-worker is already in substance in I-PJVY/I-8BN4.
- fix: capture with --msg 28, or ledger it as an action request.
- who: owner
- confidence: low

### F5: No stated rule for when a go-ahead or acceptance is intent; the log is inconsistent
- kind: other
- where: intent-kit/intent/log/ I-H7N9, I-89JY, I-PJVY, and 1b12f606 msgs 3 "Yes, run" and 4 "Accept all three" (captured) vs 620bdc15 msgs 5, 10, 28, 29, 32, 38 (not captured)
- evidence: Acceptances of agent proposals are captured in some turns and not in others with the same shape. F1-F4 all hinge on this. METHOD-RULES rule 3 says "Agreeing is a new entry by the person who agrees", which argues for capturing acceptances of agent-proposed content (F1, F3), but the rules don't say whether a bare go-ahead to carry out already-captured intent (msg 10, 29) counts.
- fix: owner states a rule (e.g. "an acceptance that adopts content not already in an entry is intent; a go-ahead to carry out already-captured intent is not"), captured as intent and added to CLAUDE.md project rules; then F1-F4 resolve mechanically.
- who: owner
- confidence: medium

## Reviewed, not intent (ledger)

| session | msg | reason |
|---|---|---|
| 620bdc15 | 1 | request (read handoff; covered by I-2WA6 in substance) |
| 620bdc15 | 6 | question |
| 620bdc15 | 10 | go-ahead (align design doc with already-captured I-DYV8/I-MW5P/I-EFZ4) |
| 620bdc15 | 11 | request (recap) |
| 620bdc15 | 16 | request (start experiment) |
| 620bdc15 | 17 | pasted-research (fact from web search; owner's position is msg 18 = I-XHX9) |
| 620bdc15 | 20 | request (recap) |
| 620bdc15 | 23 | request (start experiment) |
| 620bdc15 | 24 | request (recap) |
| 620bdc15 | 27 | request (recap) |
| 620bdc15 | 29 | bugfix (go-ahead to fix extractor bugs) |
| 620bdc15 | 30 | command (/compact) |
| 620bdc15 | 31 | request (recap) |
| 620bdc15 | 33 | question (asks for context; answer is msg 34 = I-4XFH) |
| 620bdc15 | 39 | request (walk-through) |
| 620bdc15 | 41 | request (recap) |
| 620bdc15 | 42 | question |
| 620bdc15 | 44 | observation (performance report, no wish) |
| 91c9b1e9 | 1 | question |
| 91c9b1e9 | 2 | request (retest; fact about CLI update; the rule is msg 3 = I-ZBMS) |
| 00617341 | 1 | program |
| 21c2e367 | 1 | program |
| 39e4f577 | 1 | program |
| 39e4f577 | 2 | program |
| 39e4f577 | 3 | program |
| 69d0225f | 1-3 | program (inherited from 39e4f577) |
| 69d0225f | 4 | program |
| 62d8a007 | 1 | program |
| 64f0c6ec | 1 | program (brief from another session) |

Judged intent but pending owner decision: 620bdc15 msgs 5, 28, 32, 38 (F1-F4).

Notes for the automated audit:
- Worth checking: unmarked short go-aheads ("Yes, X", "Start building") against the agent turn before them. The only real gaps found were of this kind, and they're judgment calls because the project has no rule for acceptances (F5). A substantive uncaptured statement of new intent was not found; long owner messages were all `*`.
- Noise: recaps, "/compact", experiment launches, and `[program?]` test prompts; the `[program?]` marks were all correct. Sessions with 0 listed messages were genuinely brief-only; checking that took one script.
- Hard: deciding whether an acceptance adopts new content (F1, F3) or just executes captured intent (msg 10). Needs the preceding agent turn; the last ~1-6k chars of it sufficed every time.
- Effort: ~25 messages read with context through a small script around extract_human_messages.human_messages/agent_messages; about a dozen tool calls.
