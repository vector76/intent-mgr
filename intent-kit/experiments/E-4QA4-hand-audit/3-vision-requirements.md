Checked: vision.md (285 lines); requirements.md (25 requirements: 14 in milestone 1, 11 in milestone 2), each against the intent entries it cites (31 of the 45 log entries read in full); 4 decisions (D-1PB8, D-5J0K, D-5PMA, D-9H1N) plus the decisions README template; 2 research notes (N-0TBB, N-XJE7, heads only); 10 experiment READMEs (status and short answer); README.md; docs/founding-design.md (all 1080 lines); `git log --oneline` (about 120 commits); the `--list` of the main session's owner messages (54); `python intent-kit/tools/kit.py check`.

### F1: Milestone 2 has requirements but no place in the vision; I-5DAC and I-9VVC are never cited there
- kind: missing-from-vision
- where: intent-kit/intent/vision.md:231-235 ("The first milestone" is the only milestone section); intent-kit/plan/requirements.md:62-93
- evidence: requirements.md has a "Milestone 2: the steward chat and the command guard" section with 11 requirements citing I-5DAC (and I-9VVC under R-9MZ5). A grep of vision.md finds neither I-5DAC nor I-9VVC. The vision never says there is a steward chat (one steward per project, Opus by default, steward edits and commits vision/requirements/decisions but never intent entries, only the owner approves checks). It mentions the steward only for releasing reservations (line 160) and for the cutover (lines 206-229). The DCG bullet (lines 137-144) cites I-NDC3 but not I-9VVC ("Yes, port them"). So the requirements are not a projection of the vision for that milestone.
- fix: add a "Milestone 2" point (or extend "The first milestone" into "Milestones") saying what I-5DAC agreed, citing I-5DAC, with the defaults the owner accepted; cite I-9VVC in the DCG bullet.
- who: steward
- confidence: high

### F2: No requirement carries a "not yet implemented" status, and the documents disagree about whether milestone 2 is built
- kind: status-wrong
- where: intent-kit/plan/requirements.md (whole file); README.md:24; docs/founding-design.md:861-873; intent-kit/intent/vision.md:74-78
- evidence: the vision (I-V6FZ) says whatever isn't built is marked "not yet implemented" on the spec. requirements.md has no status mark on any requirement and no statement of what is built. README.md heads its section "Milestone 2 (in progress)". founding-design.md section 7's status note says the steward "is built and checked end to end" and "The command guard is built and installed on every run". The git log agrees with the founding design: fd7764c steward, 777c374 guard ported, 9c205da requirements. Both milestone-2 decisions are still provisional (F6). That may be what "in progress" means, but nothing says so. The owner's message 51 in session 620bdc15 asks why the steward is "wrong about which milestones are built", so this ambiguity has already confused an agent.
- fix: give each requirement (or each milestone section) an explicit status in requirements.md, such as built, built pending confirmation of D-5PMA/D-9H1N, or not yet implemented. Then make README.md's heading say the same thing as founding-design section 7.
- who: steward (the status words); owner (whether milestone 2 counts as done while its decisions are unconfirmed)
- confidence: high

### F3: Vision points outside the two milestones have no requirement at all, so the "not yet implemented" roadmap convention isn't used
- kind: missing-requirement
- where: intent-kit/intent/vision.md:66-69 (audit triggers), 123-125 (VM worker), 163-165 (guest sessions reserve, expire), 184-187 (summary report to decide push), 204-217 (audit and reconciliation by the tool); intent-kit/plan/requirements.md
- evidence: I-V6FZ makes the spec the place where intent that runs ahead is marked as roadmap. requirements.md holds only milestone-scoped requirements. Settled (not open) vision points that are plainly not built have no R- item, marked or otherwise: the audit running in three ways (I-V6FZ), workers in a Hyper-V VM (I-2CS7), guest sessions that may reserve but not claim, with expiring reservations (I-A25N), and the tool owning audit and reconciliation (I-YK7Z). Taken literally, the push-consistency rule in the vision can't be met for these. Items the vision marks as open (guest identity, merge discipline, Linux, how the audit works) are excluded here.
- fix: add a roadmap section to requirements.md with an R- item per settled-but-unbuilt vision point, each marked "not yet implemented", with firmness taken from the cited entry. Alternatively the owner says that only milestone-scoped items need requirements.
- who: owner (whether the roadmap belongs in requirements now), then steward
- confidence: medium

### F4: R-XHF6 (hard) has no exception for a project without intent-kit, but the owner-confirmed D-5J0K item 7 sends answers there without recording them as intent
- kind: requirement-mismatch
- where: intent-kit/plan/requirements.md:36-37 (R-XHF6); intent-kit/plan/decisions/D-5J0K-milestone-1-build-choices-confirmed.md item 7
- evidence: R-XHF6 says the owner's answer "is recorded verbatim as an intent entry ... before the worker gets it" (hard). D-5J0K item 7 (owner-confirmed via I-HHXT "Number 7, I think, is fine") says "a project without intent-kit keeps answers in the hub only, with a note saying so". D-1PB8 item 7 makes clear the answer still goes to the worker. The requirement is stricter than the confirmed decision.
- fix: add the exception to R-XHF6 (for a project without intent-kit, the answer is kept in the hub and noted), citing D-5J0K.
- who: steward
- confidence: medium

### F5: R-57QK cites I-G4SX, which says nothing about localhost or login, and its firmness "expectation" doesn't match a security posture
- kind: requirement-mismatch
- where: intent-kit/plan/requirements.md:55
- evidence: I-G4SX is about including a basic UI in milestone 1 and is silent on network binding or login. The localhost binding comes from the credentials section of the founding design (4.10, "[owner: 'makes sense']", i.e. I-PKWE "Credentials, I think, makes sense"), and from section 7's "Settled up front" list. Section 4.10 also allows the Hyper-V network, which R-57QK doesn't mention. Under the firmness definitions an "expectation" is a hoped-for outcome, an odd level for "listens on localhost only". R-36CG has a weaker version of the same issue: it cites I-NY4J (method baked in, review, work-item size), which doesn't mention transcripts; I-QJMJ/I-PKWE plus E-QF07 support it better.
- fix: re-cite R-57QK to I-PKWE (and founding design 4.10), and ask the owner whether it is hard or target. Re-cite R-36CG to the entries that actually ask for sessions to be kept.
- who: steward (citations); owner (firmness)
- confidence: medium

### F6: Two provisional decisions (D-5PMA, D-9H1N) wait for the owner, use a status the template doesn't define, and nothing in the vision or requirements says built work rests on them
- kind: decision-issue
- where: intent-kit/plan/decisions/D-5PMA-milestone-2-build-choices.md:4-6; D-9H1N-guard-port-of-dcg.md:4-6; intent-kit/plan/decisions/README.md (template `status: active | replaced-by D-xxxx`)
- evidence: both have `status: provisional` and `agreed_by: []`. The template allows only `active | replaced-by`. `kit.py check` passes, so the tool doesn't check this. All 11 milestone-2 requirements and the built steward and guard rest on these choices (D-5PMA items 1-7, and D-9H1N's packs on/off, medium/low allowed, unverifiable means denied). founding-design.md:872-873 names them. Neither the vision's open questions nor requirements.md flags them as awaiting confirmation, and no intent entry after I-9VVC confirms them.
- fix: add `provisional` to the decision template, or settle on `active` plus empty `agreed_by` as the meaning. Then put both decisions in front of the owner, for example through the hub's digest or an open question in the vision.
- who: owner
- confidence: high

### F7: D-9H1N leaves out guard features the founding design still lists as part of the port, and the founding design isn't updated
- kind: decision-issue
- where: docs/founding-design.md:637-644 (4.10 "What that includes"); D-9H1N item 7 ("Not ported: allowlists and allow-once codes ... DCG's tree-sitter rules")
- evidence: founding 4.10 lists "a single-use code that releases one exact blocked command", "block or ask when a command can't be analyzed", "a project can't allowlist itself" and "a check that the hook is still installed" as what the port includes. D-9H1N says allow-once codes and allowlists are not ported, and that "unverifiable means denied", never ask. D-9H1N item 3 also leaves most packs off. The vision (I-GH7J) asks for "as much of DCG as possible". Whether these omissions meet that is the owner's call, and D-9H1N is unconfirmed (F6). The founding design's list was not marked to show what was and wasn't ported. It does have a status note (line 861ff) giving agreement percentages, but that doesn't cover these features.
- fix: mark in founding-design 4.10 which of the listed features are ported and which D-9H1N defers, and ask the owner to confirm the omissions as part of confirming D-9H1N.
- who: owner (whether the omissions are acceptable); steward (the founding-design annotation)
- confidence: medium

### F8: D-5J0K is marked agreed by the owner but contains specifics the owner didn't agree to, and R-25QW leaves out its exception
- kind: decision-issue
- where: intent-kit/plan/decisions/D-5J0K-milestone-1-build-choices-confirmed.md item 1 and item 4; intent-kit/plan/requirements.md:56-58 (R-25QW)
- evidence: I-HHXT agrees to the seven D-1PB8 items and asks for retention and a configurable worker model, with no specifics. D-5J0K (`agreed_by: [Jamie]`, active) adds choices of the agent's own: a 90-day default, an hourly check, "an ended item with decisions still waiting to be confirmed is kept until the owner confirms or overturns them", and a per-item model override with `imgr serve --model`. Only the 90-day default is labelled provisional. R-25QW calls the default "a provisional choice (D-5J0K)", pointing to an agreed decision, and doesn't carry the keep-until-reviewed exception, so as written it says an ended item is deleted after the set time unconditionally.
- fix: split the agent's own additions into a provisional decision (or label each as provisional inside D-5J0K), and add the keep-until-reviewed exception to R-25QW.
- who: steward (labelling, R-25QW); owner (confirming the additions)
- confidence: medium

### F9: The binary is `imgr`, but the founding design's naming convention and section 4.6 still say `intent-mgr`, and no decision or intent entry records the change
- kind: stale
- where: docs/founding-design.md:6-10 ("folder, repo, Go module path, binary and CLI: `intent-mgr`", "built from `cmd/intent-mgr/`"), 341 ("`intent-mgr ask`, `intent-mgr reserve`"); against 849 ("the binary is `imgr`"), 4.7's contract text (`imgr ask`), README.md:10, 44 (`./cmd/imgr`); R-RCWK ("the hub's own binary `imgr`")
- evidence: the founding design contradicts itself. The naming split was marked [suggested], and `imgr` appears only in section 7's [suggested] "Settled up front" list, which the owner accepted implicitly with "Start building" (session 620bdc15, message 38). The vision (lines 172-173, I-XG5R, I-XD7S, I-QT54) says only "`intent-mgr` for the folder and the tool", which reads awkwardly beside a tool whose binary is `imgr`. No D- entry records the choice.
- fix: update founding-design's naming convention and 4.6 to `imgr` (binary and client), and record the choice in a decision (provisional unless the owner confirms). Optionally the vision can say the binary is `imgr`.
- who: steward (documents); owner (confirming the name)
- confidence: high

### F10: The UI's live updates moved from server-sent events to polling with no decision, and the founding design still says SSE
- kind: decision-issue
- where: git commit eaf7da5 ("UI: poll for changes instead of holding a stream open per page"); docs/founding-design.md:194-197 (4.2 "htmx-style partials over server-sent events"), 830-831 (section 7 scope item 7 "htmx over server-sent events"); D-5J0K item 2
- evidence: D-1PB8 item 2 described plain JavaScript listening to a server-sent-event stream. D-5J0K item 2 keeps only "Plain JavaScript instead of htmx". The switch to polling (which followed the owner's report in I-5DAC that pages were slow) is in the git log but in no decision. The founding design's status note at line 798-803 covers htmx, not SSE.
- fix: record the polling choice as a provisional decision (or amend through a new decision replacing D-5J0K item 2), and update founding 4.2 and section 7 item 7.
- who: steward
- confidence: medium

### F11: Founding design 4.10 says workers commit; D-5J0K (owner-confirmed) says they don't
- kind: contradiction
- where: docs/founding-design.md:646 ("Workers commit but never push"), 668 ("Work lands on local main automatically"); D-5J0K item 5 ("Workers don't commit, push or switch branches")
- evidence: 4.10's credentials point is marked "[owner: 'makes sense']". D-5J0K, agreed by the owner for milestone 1 because landing is out of scope, says the opposite, and 4.10 carries no note about it. It may be meant as milestone-1 only. D-5J0K doesn't say so, and the vision's cutover section (lines 223-226) talks about how workers' changes land.
- fix: either note in 4.10 that workers don't commit until landing is built (D-5J0K), or scope D-5J0K item 5 to milestone 1 explicitly.
- who: steward (annotation); owner if the intended long-term rule is unclear
- confidence: medium

### F12: R-PNKX checks auto mode "at the start of every run"; the vision and I-H7N9 say every turn and every resume
- kind: requirement-mismatch
- where: intent-kit/plan/requirements.md:28-30; intent-kit/intent/vision.md:131-132; I-H7N9 (question quoted: "on every turn and every resume, not just at start")
- evidence: a resume is a new run, so resumes are covered. A run can carry several turns over stream-json (E-BRWF), though, and founding 4.10 also treats a status event reporting another mode as a fault. The requirement is weaker than the accepted wording.
- fix: reword R-PNKX to "every turn and every resume (each init event, and any status event that reports a mode)".
- who: steward
- confidence: medium

### F13: Founding design section 7 milestone-1 scope gives reservations "with expiry", contradicting 4.8, where worker reservations have no expiry timer
- kind: contradiction
- where: docs/founding-design.md:828 (scope item 6 "reserve, release, list, with expiry"); 543-544 ("Reservations held by workers have no expiry timer"); R-Y7YQ
- evidence: only guest reservations expire (I-A25N), and guest identity is listed as left out of milestone 1 (line 847). R-Y7YQ doesn't mention expiry, which is consistent with 4.8. Section 7's item disagrees with both. The same item's "more than one worker at a time, up to a set limit" has no requirement either (the default of two is in D-5J0K).
- fix: drop "with expiry" from section 7 item 6, or say it applies only to guests. Optionally add a requirement (or note) for the concurrency limit.
- who: steward
- confidence: medium

### F14: Owner-accepted runner points (Git Bash as workers' shell, client allowed by a permission rule) have no requirement
- kind: missing-requirement
- where: docs/founding-design.md:357-370 (accepted by the owner, I-89JY); section 7 scope item 3; README.md:15-16; intent-kit/plan/requirements.md (no matching R-)
- evidence: I-89JY ("Yes, update 4.6") accepts E-GNFJ's changes for the real client. The reason given is that PowerShell silently altered argument text and that one call in a hundred was refused without the rule. They are in milestone 1's scope and were built (per README), but are not checkable requirements. No requirement cites I-89JY.
- fix: add a milestone-1 requirement citing I-89JY and E-GNFJ (Git Bash shell, permission rule for the client, file route for long text, blocking `ask` returns at once; the last is already in R-8C50).
- who: steward
- confidence: medium

### F15: R-ZDAP's goal packet leaves out the approved acceptance checks that founding 4.6 puts in it
- kind: requirement-mismatch
- where: intent-kit/plan/requirements.md:38-41; docs/founding-design.md:317-322 (4.6 lists "the approved acceptance checks" and "relevant decisions and lessons"); section 7 item 4 (also omits them)
- evidence: the vision (I-NY4J) makes acceptance checks owner-approved, and 4.6 puts them in the packet. R-ZDAP and the milestone outline omit them and lessons. That may be deliberate for milestone 1, but nothing says so. This is a documents-only check; whether the code includes them was not verified.
- fix: ask whether the packet should carry approved checks and lessons. If yes, add them to R-ZDAP; if not, note in founding section 7 that milestone 1 leaves them out.
- who: owner
- confidence: low

### F16: N-0TBB's description of DCG ("more than fifty rule packs") disagrees with D-9H1N ("104 packs")
- kind: stale
- where: intent-kit/research/N-0TBB-destructive-command-guard.md summary; D-9H1N item 1; README.md:33 ("its 2,048 rules")
- evidence: N-0TBB was read from the README by a subagent and partly summarized. D-9H1N counts packs from DCG's source. "More than fifty" isn't false, but it understates the count. The note also predates the owner's licence reading (I-NDC3), which the vision states separately, so that part is fine.
- fix: correct N-0TBB with the counts from the cloned source, cited to it.
- who: steward
- confidence: low

`kit.py check`: "kit: check passed". It flagged nothing, including the decision status vocabulary in F6.

Notes for the automated audit:
- Worth checking: requirement citations against the actual entry text (F4, F5, F12 came from reading the quoted questions in the answer entries, and the "Not intent" blocks carry most of the meaning); decisions against the requirements that cite them (F4, F8); cross-document status words (F2); and grepping the vision for every I- id the requirements cite (F1 was found by a two-second grep and is the most important finding). Founding design against decisions found real stale points (F7, F9, F10, F11).
- Noise risk: founding design sections marked [suggested] that were never built aren't drift. I excluded anything the vision marks open or deferred. Firmness judgements (F5) are soft. Many requirements add [suggested] detail beyond the owner's words, which is normal and not reported.
- Hard: knowing what "built" means without the code. The git log helped. The owner's message list (`--list`, read-only) was useful context but belongs to another auditor's link.
- Reading: about 4,000 lines (founding design 1,080, intent entries, decisions, experiment heads), roughly 25 tool calls.
