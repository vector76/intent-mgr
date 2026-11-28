Checked: all 45 entries in intent-kit/intent/log/ (16 founding entries from Appendix A, A10 "any other questions?" correctly not captured; 29 from sessions 620bdc15, 1b12f606, 91c9b1e9), read in full; intent-kit/intent/vision.md in full (285 lines, ~60 claims, 11 open questions); founding-design.md Appendix A and section 7 (milestone status); D-5J0K; requirements.md header; git log; the record transcript of 620bdc15 at two points (I-DYV8, I-V6FZ) to resolve what the answers refer to. All 45 entries name author Jamie; none is captured `--on-behalf-of`. The only entry that reports another person's wishes is I-NDC3 (the owner's reading of what DCG's author meant to exclude); the vision records it as the owner's reading, which is right.

### F1: Milestone 2 and the steward (I-5DAC) are missing from the vision; "the steward" is used but never defined
- kind: missing-from-vision
- where: I-5DAC; vision.md:204-229 (uses "steward"), vision.md:231-235 (only "The first milestone")
- evidence: I-5DAC says the owner expected a top-level chat interface, asks for the command guard and steward chat built in one go, and accepts the listed defaults: steward model Opus and changeable; the steward edits and commits vision, requirements and decisions but never intent entries; the steward proposes acceptance checks and only the owner approves them; the guard ports as many DCG rule packs as fit and blocks an unparseable command and holds the item. None of this is in the vision. The vision says "the steward" five times (sync and cutover sections, parked workers at :160) without saying what it is. Founding design section 7 and commits fd7764c..777c374 show milestone 2 agreed and built.
- fix: add a point (How it's built / The owner's part) for the steward as the top-level chat agent with its accepted defaults, cite I-5DAC; add the guard's fail-closed behaviour to the guard bullet (:137-144); add a "second milestone" paragraph next to the first.
- who: steward
- confidence: high

### F2: Vision says the UI calls the REST API; the owner later accepted that the UI's forms call hub operations directly
- kind: stale
- where: vision.md:116-118; I-HHXT (question "The UI's forms call the hub's operations directly, not the REST API.", answered "As for number 3 ... your choice is fine")
- evidence: the vision gives as a reason for REST "the UI calls it anyway". That came from I-43D4, where the owner said the UI "is going to already perhaps have" JavaScript with REST calls. I-HHXT (later) accepted the opposite, and D-5J0K item 3 records it.
- fix: drop "and the UI calls it anyway" or restate it: the UI's forms call the same hub operations in process (I-HHXT); the REST API is for the client and across a VM boundary.
- who: steward
- confidence: high

### F3: The open question "The escalation path has no settled design" has since been settled and built
- kind: stale
- where: vision.md:273-275; I-4XFH; founding design 4.7 and section 7 milestone 1
- evidence: the vision itself (:180-183) records I-4XFH's settled rule for when a worker stops. E-S6F4's contract went into founding design 4.7 (commit 9673a94) and the goal packet (R-ZDAP). Milestone 1 built the inbox, `answer` with verbatim capture, and parking and resume (R-8C50, R-XHF6). I-Z63A's "dimension without a solution" is the oldest entry on this, and later entries answer it.
- fix: remove the open question, or narrow it to whatever is still really open (for example escalation through the steward). Make sure the escalation bullet at :177-183 says what is now settled.
- who: steward (the narrowing may need the owner, if anything is still open)
- confidence: high

### F4: I-HHXT's accepted build choices are only partly in the vision
- kind: missing-from-vision
- where: I-HHXT; vision.md:113-115, 166-171
- evidence: the vision has the JSON state file, retired items deleted after a while, and the configurable worker model. It leaves out the things the owner accepted with "fine": plain JavaScript, not htmx, for live updates (this narrows "no strong opinion" at :113-114); Sonnet as the default worker model; workers don't commit; the identifier formats; "an answer that can't be recorded as intent isn't sent". They are in D-5J0K. Some may belong only in decisions, but "workers don't commit" and "an answer that can't be recorded isn't sent" are owner-level rules.
- fix: add at least "workers don't commit" and "an answer that can't be recorded verbatim is not sent", and note JS over htmx, cite I-HHXT. Or decide that build choices live only in decisions, and say so.
- who: steward (owner if the scope of the vision is in doubt)
- confidence: medium

### F5: I-V6FZ answers "your 3 options" but the entry doesn't quote them, so the vision's three audit triggers aren't supported by the entry
- kind: unsupported-claim
- where: vision.md:66-69; I-V6FZ
- evidence: the entry begins "I think your 3 options are reasonable ... the other 2 I think are very reasonable" and has no `--question` quotes. The options (a scoped audit when an item lands, a full audit as a gate before a push, a full background audit when there is spare capacity) appear only in the agent's message just before it, in the record (620bdc15 at 20:16:59). The vision's reading matches the transcript, but nobody reading the log can check it. Compare I-HHXT and I-5DAC, which quote their questions.
- fix: the entry can't be edited. Either capture a follow-up that quotes the options, or cite the experiment or transcript in the vision. Flag it as a capture lesson: answers to numbered options need `--question`.
- who: owner (whether to add a new entry); steward (lesson)
- confidence: high

### F6: "A squash would also have to keep the link from commits to the sessions" is the agent's point, stated in the owner's open question
- kind: unsupported-claim
- where: vision.md:253-254
- evidence: neither I-W4BT nor I-V6FZ mentions session links. The point comes from the agent's message before I-V6FZ. Since the vision is the owner's view, it's presented as theirs without a citation.
- fix: mark it as a constraint from the record's design (Session trailer, CLAUDE.md) instead of the owner's words, or move it to the founding design.
- who: steward
- confidence: medium

### F7: The cutover section gives reconciliation as the only condition; the owner left one of the proposed conditions unresolved
- kind: misreading
- where: vision.md:221-229; I-YK7Z
- evidence: in I-YK7Z the owner answers the proposed cutover conditions one by one: reconciliation "yes"; how workers land, "don't need to change yet"; steward trust, "not sure what that means", replaced by "use it, expect rough edges"; the guard trial on real work, "Not sure what that means", with no decision. The vision says "moves ... once reconciliation is built" and doesn't mention the guard trial, which makes it look as if the owner dropped it. He didn't decide it.
- fix: add an open question: whether a trial of the guard on real work is a cutover condition (the owner didn't follow what it meant, I-YK7Z).
- who: owner
- confidence: medium

### F8: "How this project starts" describes a phase that is over, as if it were current
- kind: stale
- where: vision.md:191-200
- evidence: "The first work is a set of experiments, each in its own Claude Code session." Ten E- entries exist, and milestones 1 and 2 are built (founding design section 7, commits da38636, 777c374). The handoff document (I-2WA6) has been used. This section is history in the current view (Rule 2). The lasting parts are the resumption assumption and the deferrals (terminal escape hatch, VM until it works locally).
- fix: keep the lasting decisions (resume assumed to work; escape hatch and VM deferred) under How it's built, and drop the narrative about starting.
- who: steward
- confidence: medium

### F9: The first-milestone section doesn't say that milestone 1 is built
- kind: stale
- where: vision.md:231-235
- evidence: the section is written as a plan ("defined well enough to build autonomously ... It includes a basic web UI"). The founding design records it as built and checked end to end (commit da38636). Not strictly false, but a reader can't tell it's done, and milestone 2 is missing (F1).
- fix: say where the project stands: milestone 1 built, milestone 2 built, with the milestones' outlines in founding design section 7.
- who: steward
- confidence: medium

### F10: The "Parallel work" open question doesn't reflect that advisory reservations are decided and built
- kind: stale
- where: vision.md:276-277
- evidence: "whether and how that [the tool's own Agent Mail] is built is open". I-MW5P and I-GH7J settled advisory reservations, and milestone 1 built reserve, release and list with expiry, plus several workers up to a limit (founding design section 7, item 6). What may still be open is messaging between workers, beyond reservations.
- fix: narrow it to what is still open (worker-to-worker messages, if that's the meaning), or remove it.
- who: steward
- confidence: medium

### F11: The worker is likened to a beads_server named agent, which the owner then accepted a different model from
- kind: misreading
- where: vision.md:150-151 next to :155-158
- evidence: "It is like the named agent that claims a bead in beads_server" comes from I-MW5P (a named agent is not the same as a session). But I-A25N accepted one item per worker, explicitly against "a long-lived worker that takes item after item, as a named agent does in beads_server". The likeness holds only in that the identity isn't a session. Read on its own, it suggests the rejected model.
- fix: say "like beads_server's named agent, an identity distinct from a session, but lasting only for one work item (I-A25N)", or drop the comparison.
- who: steward
- confidence: medium

### F12: Small overstatements of hedged owner statements
- kind: misreading
- where: vision.md:70-73, 166, 127-128, 118
- evidence: (a) :70-73 "Before a push everything should settle ... mutually consistent". I-W4BT says "maybe everything should settle and a full audit should show everything mutually consistent". (b) :166 "isn't backed up or shared". I-PKWE says local is fine and loss is acceptable, but says nothing against backing it up; the argument was against keeping it in git and collaborating on it. (c) :127-128 "trayapp stays a separate application". I-2CS7 says "I would keep trayapp ... Does that make sense or should we absorb trayapp too?" No later entry answers this, though founding design 4.9 marks it [owner]. (d) :118 "it works across a VM boundary". I-43D4 says "I'm not sure exactly what conditions, but it would allow". Each is minor; (b) is the most likely to mislead.
- fix: soften (b) to "local, not in git or shared; losing it is acceptable". Optionally keep the hedges in (a) and (d). (c) is acceptable as the owner's stated leaning.
- who: steward
- confidence: low (a, c, d); medium (b)

### F13: Wording that reads as history in the current view (Rule 2)
- kind: other
- where: vision.md:79-80 ("that earlier idea is not kept for the owner's own work"), vision.md:282-283 ("The owner was willing ... before deciding the tool could run on Windows")
- evidence: both describe a change of mind rather than the current view. :152 "'Thread' was set aside" is a short reason and acceptable under Rule 2.
- fix: ":79-80: For the owner's own work, a change isn't delivered as one pull request ..." and ":282: Linux runners (a container or remote server is acceptable to the owner, I-4NF9) aren't needed for now; whether they matter is open."
- who: steward
- confidence: low

### F14: The vision says unbuilt spec items are marked "not yet implemented"; the requirements use no such marker
- kind: other
- where: vision.md:74-78; intent-kit/plan/requirements.md
- evidence: requirements.md has no "not yet implemented" (or any status) marker, and vision items that aren't built (guest identity, audit and reconciliation, merge-discipline option, VM runner) have no requirements at all. So the I-V6FZ convention isn't practised yet. This borders on the requirements link; noted here because the vision states it as how things are.
- fix: either add the not-yet-implemented requirements for unbuilt vision points, or phrase the vision point as the rule to follow when they are added (the requirements audit decides which).
- who: steward
- confidence: medium

Checked and found sound: I-DYV8 "2: stopping outside Claude Code sessions can be advisory". The record confirms that it answers the agent's point about the hook that stops outside sessions editing code, which matches vision.md:266-267. The supersessions I-QJMJ→I-XHX9 (project-level retention), I-F74Q over I-43D4 (agents go through a CLI rather than REST), I-61H0's "GUI for normies" narrowed by I-4NF9 "this tool is for me", and I-PKWE "first milestone later" superseded by I-VVZK/I-G4SX are all handled. The other open questions (kit branch rule, push history, concurrency, guest identity, outside sessions, first kind of project, Linux) are still open in the log; none is settled by a later entry. No unlisted contradictions between entries were found beyond F2.

Notes for the automated audit:
- Most useful: checking each open question against later entries and the repo's build status (F3, F10). And the reverse: entries newer than the vision's last broad update, especially ones that accept "defaults" or numbered choices (F1, F2, F4). Those are where drift accumulates: accepted agent proposals land in decisions or the design but not in the vision.
- Short answers ("Yes", "accept all three", "your 3 options are reasonable") can only be checked through their `--question` quotes. When those are missing (I-V6FZ), the check needs the transcript. An automated audit should flag answers that refer to numbered options and have no quotes.
- Noise: hedge-level overstatements (F12) and Rule 2 wording (F13) are real but low-value. An automated pass should rank them last or put them in one batch.
- Effort: about 60 KB of entries plus a 285-line vision, the milestone section of the founding design, two transcript lookups and a few greps. Roughly 1.5 hours of human reading.
