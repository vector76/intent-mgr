Checked: cmd/imgr (1 file); internal/cli (35 client commands in commands.go, plus help/role/connection/`chat` wait in main.go); internal/hub (39 REST routes in api.go, 7 UI pages + 12 UI form posts + 2 UI JSON endpoints in web.go, the scheduler/runner/settle logic, the steward loop, hourly retention purge, record sweep and intent capture through the kit, guard-hook install, startup recovery); internal/guard at behavior level (hook.go, check.go, engine timeouts, D-9H1N scope); scripts/ (e2e.py, e2e_steward.py, dcg/*). Sources checked against: requirements.md (24 R-), decisions D-1PB8/D-5J0K/D-5PMA/D-9H1N, vision.md, docs/founding-design.md, experiments E-2RZS/E-GNFJ cited by code. git log: 142 commits, 21 with no ID in the subject (7 touch code; see F8).

Behaviours that trace cleanly, not listed as findings: headless `claude -p` stream-json runs and the auto-mode check with kill (R-2JT9, R-PNKX); `--disallowedTools PowerShell` and `--allowedTools Bash(imgr *)` (founding design 7 item 3, E-GNFJ); refusals as blocks with no retry (R-SP1X); parking and resume (R-8C50); answer captured before delivery (R-XHF6); reservations released at item end (R-Y7YQ); stop = kill the process tree, end the worker, release (vision, I-A25N); interrupted on hub restart (vision, I-A25N); record sweep `capture_session.py --all --commit` after every run, private record only, no push (R-36CG); retention purge of ended items and their run logs (R-25QW, D-5J0K 1); model settings (R-53Y1, R-82AJ); steward capture from stored words, commit-docs through `entry.py docs` only, path-limited commits (R-PMNJ, R-5PVE, D-5PMA 1, 4); flag-item (founding design 4.4/4.5); guard hook with JSON deny, internal errors denied, 3 s evaluation deadline that denies (R-ANHM, D-9H1N); localhost-only with a Host/Origin check (R-57QK). Nothing in the code pushes, and nothing commits to the owner's repo except the two kit calls above.

### F1: Replies to held items and overturned decisions are committed as intent entries; no requirement or decision covers that
- kind: untraced-code
- where: internal/hub/worker.go:391-396 (Reply -> captureIntent, slug `reply-w-...`), worker.go:443-447 (Overturn -> captureIntent, slug `overturn-pd-...`); also api.go:163-165, 175-177, cli/commands.go:173-174, 179-180 ("your words are recorded as intent")
- evidence: R-XHF6 and founding design 7 item 5 cover only the answer to a worker's question. R-CVHE lists "answer"; D-1PB8/D-5J0K say nothing about replies or overturns becoming intent. The only mention is the after-the-fact milestone-2 status text in founding-design.md:887 ("is told each answer, reply and overturned decision"), which is about telling the steward, not about writing entries. It matters because every hold reason ends in "Reply to resume it" (hub.go:79, runner.go:417, 432, 448), and the only way to resume an interrupted, timed-out, crashed or guard-blocked item is `imgr reply`. So a "go on" or "resume" lands as an intent entry committed to the owner's repository. D-5PMA 1 rejects exactly that for chat ("'go ahead' doesn't become an entry").
- fix: the owner decides whether a reply or overturn is always intent. If not: either a reply records intent only when the owner (or the steward) says it is, or there's a separate resume action that records nothing. Then add a requirement (or extend R-XHF6) and a decision saying which owner words the hub records.
- who: owner
- confidence: high (that it's untraced); medium (that it's unwanted)

### F2: If the guard's rules fail to load, the hub runs every worker and steward without the guard and says nothing
- kind: contradicted-by-code
- where: internal/hub/guardhook.go:17-19 (`if h.cfg.Imgr == "" || !(guardReady() || h.cfg.ForceGuard) { return nil }`), guard/check.go:20-23 (Ready), runner.go:146 (guardArgs empty means no `--settings`)
- evidence: R-9MZ5 says the guard "is installed as a PreToolUse hook on the hub's workers", and R-ANHM says "an error of its own blocks the command". D-5PMA 6 allowed "not installed until it has rules" while the rules were still waiting on DCG's licence (commit 9711920). Now the rules are embedded (guard/dcg/dcg.go:12), so Ready() is false only when the embedded data fails to parse or yields no packs, which means a broken build. In that case workers start with no guard, no hold, no inbox item and no log line. That is failing open at install time. E-2RZS also recommended that the hub confirm at worker start that the hook answers; that isn't done.
- fix: once rules ship, make a missing or failed guard refuse to start runs (hold the item with the reason) instead of skipping the hook, and replace or close D-5PMA 6 to say so.
- who: owner (D-5PMA 6 is the owner's to confirm or overturn); the code change is then the steward's
- confidence: high

### F3: Chat messages, steward runs and their logs are never deleted, so the hub's state still grows without limit
- kind: contradicted-by-code
- where: internal/hub/retention.go:102-136 (purgeEnded filters only by work item); steward.go:161 (steward runs have no Item); steward.go:67-68, 231-234 (Chat appended, never pruned)
- evidence: vision.md:169-170 (I-HHXT): "It must not grow indefinitely". R-25QW is scoped to ended work items and is met. But each steward turn adds a Run to state.json and a runs/run-N.jsonl log, and every chat message stays in state.json for good. The chat page shows only the last 200 (web.go:238) and chat-log the last 30 (steward.go:107). Steward turns run on every worker question, follow-up and owner answer (D-5PMA 3), so this is the fastest-growing part of the state.
- fix: the owner sets a retention rule for chat and steward runs (for example, delete chat messages already captured or older than N days, and steward run logs after N days), then add it to R-25QW or a new requirement and to purgeEnded. Mind F4: for a project with no kit, the chat is the only copy of the owner's words.
- who: owner
- confidence: high

### F4: Retention deletes owner's words kept "in the hub only" and follow-ups nobody has handled
- kind: untraced-code
- where: internal/hub/record.go:41-43 (no kit means "hub-only"), worker.go:331-336; retention.go:110, 128, 131
- evidence: D-5J0K 7 says "a project without intent-kit keeps answers in the hub only". D-5J0K 1 says ended items are deleted after 90 days, with only unconfirmed decisions holding an item back. Put together, the code permanently deletes the owner's answers, replies and overturns for kit-less projects 90 days after the item ends. The settings help (commands.go:147-149) says "what must last is in the project's record", which isn't true for those projects. Follow-ups whose Status is still "" (not proposed or set aside, for example when the steward is off) are deleted the same way, although D-5J0K's own reason for keeping unconfirmed decisions ("nothing is deleted before it is reviewed") applies to them too. No source authorizes either deletion.
- fix: the owner decides whether hub-only answers and unhandled follow-ups block the purge like unconfirmed decisions do, or may be deleted. Record that in D-5J0K's successor and in purgeEnded.
- who: owner
- confidence: high

### F5: `--steward off` also stops the owner's answers, replies and overturns from reaching the steward
- kind: contradicted-by-code
- where: internal/hub/steward.go:39-42 (notifySteward drops anything with fromOwner=false when StewardOff), steward.go:540-548 (tellStewardOwnerWords passes false); callers worker.go:326, 415, 456
- evidence: D-5PMA 3 says "`imgr settings --steward off` stops [workers' questions and follow-ups going to the steward]; the owner's chat always goes". The settings help says the same (commands.go:145). R-PW58: "each answer the owner gives is passed to the steward to bring the projections up to date". With the steward off, the owner's recorded answers never reach the steward, so the vision and requirements aren't brought up to date from them.
- fix: pass the owner's words with fromOwner=true, or, if the owner wants "off" to mean "steward not told anything from the work", reword D-5PMA 3, R-PW58 and the help text.
- who: steward (align the code with D-5PMA 3), unless the owner prefers the other reading
- confidence: high

### F6: With a restatement, the inbox hides the worker's own words, and the intent entry quotes text the owner didn't see
- kind: contradicted-by-code
- where: internal/hub/ui/home.html:8 (`<details><summary>The worker's own words</summary>...`); worker.go:294-296 (the captured context is qc.Text, the worker's words)
- evidence: R-PW58 says a restatement goes "beside the worker's own words"; D-5PMA 3 says the worker's words "stay visible". On the home page (the UI's inbox) they're collapsed by default, so the owner usually answers the steward's restatement. The intent entry then records the worker's original text as "the worker's question these words answer, as the hub received it", not the restatement the owner answered. The item page (item.html:22-24) and `imgr inbox` (hub.go:445-447) show both.
- fix: show both texts open on the home page. The owner decides whether a captured answer should also quote the restatement as context.
- who: steward (display); owner (what the entry quotes)
- confidence: medium

### F7: The UI shows steward flags and "proposed by the steward" that `imgr show` doesn't
- kind: contradicted-by-code
- where: internal/hub/ui/item.html:5-6 vs hub.go:464-527 (ItemText prints neither Flags nor ProposedBy, nor a question's restatement)
- evidence: R-CVHE: "The UI does only what the command line does." FlagItem replies "the owner sees it on the item" (steward.go:473), but only the UI shows it. A command-line owner never sees that new intent touches an item.
- fix: add flags, ProposedBy and restatements to ItemText.
- who: steward
- confidence: high

### F8: UI changes committed with no ID; polling replaced server-sent events with no decision
- kind: untraced-code
- where: commits eaf7da5 (polling instead of SSE), 923d41d (Markdown rendering of agent text), 4435054 (digest count on every page); web.go:15-17, markdown.go
- evidence: founding-design.md:194-195 and 831 say "htmx over server-sent events". D-1PB8 2 described an SSE stream. Its replacement D-5J0K 2 says only "plain JavaScript", and no decision records the switch to polling every two seconds or the rendering of agent-written Markdown (links allowed to http(s)). The commit bodies give sound reasons. The other no-ID code commits are explained: e65c08d by the R- list in 33e4474, e61291a by R-PW58/R-CVHE, 9711920 by D-5PMA 6.
- fix: add both as provisional choices to a decision (or to D-5J0K's successor) so the owner can confirm them. No code change.
- who: steward
- confidence: high (low significance)

### F9: The steward's read commands aren't limited to its own project
- kind: untraced-code
- where: internal/hub/api.go:157-158, 166-167, 79-80 (show, inbox, reservations for the steward role); hub.go ItemText/InboxText/ReservationsText take no project
- evidence: `items` is scoped to the steward's project (api.go:156, c.project), and every steward write checks the project (steward.go:342-345, 388-389, 413-415). But `imgr inbox` and `imgr show W-x` from project A's steward return project B's questions, held items and goals. No source asks for cross-project visibility. "One steward per project" (R-V2RN) suggests otherwise.
- fix: scope InboxText, ItemText and ReservationsText to c.project for the steward role.
- who: steward
- confidence: medium (low significance)

Notes for the automated audit:
- Worth checking: every place the hub writes outside its own state: `entry.py` calls (commits to the owner's repo), `capture_session.py` (record), `os.Remove` in retention, process kills. Then match each to a requirement or decision. That found F1, F3 and F4 quickly. Comparing decision wording with conditionals in the code (StewardOff, guardReady) found F2 and F5. Comparing UI templates with the CLI's text views found F6 and F7.
- Noise to avoid: almost every helper, flag and command traces to the founding design's milestone outlines, which are detailed. Listing them adds nothing. Commits with no ID were mostly README, kit upgrades or scaffolding. Only the UI ones were worth a line.
- Hard: the founding design's milestone-2 "status" paragraph was written after the build and describes the code (founding-design.md:878-890), so it can look like it authorizes behaviour, such as replies being told to the steward, that nothing earlier asked for. An automated check should treat post-build description in the founding design as weaker than requirements and decisions.
- Effort: about 4,000 lines of hub/cli code read in full, the guard at signature level (about 4,000 lines skimmed), plus the requirements, vision, four decisions, two experiments and the git log. Roughly 40 tool calls.
