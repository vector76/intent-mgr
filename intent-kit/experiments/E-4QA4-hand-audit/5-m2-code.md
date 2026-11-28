Checked: the link requirements -> code for Milestone 2, all 10 requirements (R-V2RN, R-PMNJ, R-5PVE, R-T91M, R-PW58 in its 4 parts, R-82AJ, R-9MZ5, R-ANHM, R-KVHS) in intent-kit/plan/requirements.md:62-92. Read internal/hub/steward.go, packet.go, record.go, guardhook.go, api.go, web.go, runner.go (start, supervise, settle), worker.go (Answer), retention.go (settings), ui/chat.html; internal/cli/commands.go, main.go; internal/guard/check.go, hook.go, engine.go (Evaluate/eval), dcg/dcg.go, dcg/LICENSE, dcg/NOTICE.md; cmd/imgr/main.go; hub_test.go (steward and guard tests), guard tests, scripts/e2e_steward.py; D-9H1N, D-1PB8. Ran `go test ./internal/...`: all pass (cli, guard, guard/rx, hub; guard/dcg has no tests). TestDCGCases verbose: pack deny 97.1%, integration deny 96.2%, corpus deny 91.1% decided as DCG does, all above the floors. The e2e scripts were not run.

## Status of the 10 requirements

| Req | Status | Code | Tests |
|---|---|---|---|
| R-V2RN one steward per project, UI chat and `imgr chat` | built | steward.go:27-35 (stewardFor, one per project), :57-72 (Chat); api.go:125-131; web.go:84-85,118; ui/chat.html; cli/commands.go:127-135, cli/main.go:222-249 (waits for the reply) | TestStewardChat (hub_test.go:674), TestUIPolling renders /chat (:619); e2e_steward.py step 1 |
| R-PMNJ hub keeps words exactly; hub writes the entry; steward only picks messages and its own words | built (hub side); see F1 for how agents can get around it | steward.go:67 (stored as sent), :255-325 (Capture takes message IDs only, words from m.Text, questions must be substrings of the steward's own messages); record.go:40-99 (draft built from stored words, committed with entry.py intent); web.go:142-144 (UI normalizes CRLF and trailing newlines only) | TestStewardChat checks entry text verbatim, refusal of a second capture and of words the steward never said (hub_test.go:693-718); e2e_steward.py `entry_verbatim` |
| R-5PVE steward keeps vision/requirements/decisions current via kit tools; never edits an intent entry | partly built (F2) | steward.go:477-498 (CommitDocs runs entry.py docs); packet.go:132 (instructions only) | TestStewardChat (fake steward calls commit-docs, :645,721); e2e_steward.py `vision_changed` |
| R-T91M steward proposes items with checks; only the owner approves | partly built (F1) | steward.go:327-365 (ProposeItem forces Approve=false, Status proposed, hub.go:278-287); api.go:159-160 approve route is owner-only; api.go:254 role check | TestStewardChat (:720-734 proposed item stays proposed); TestAPIRoles; e2e_steward.py checks Status "proposed" |
| R-PW58 (a) follow-up -> proposed item or set aside with reason | built, untested (F4) | worker.go:102 -> steward.go:534-538; ProposeItem --from-followup steward.go:335-362; SetAside steward.go:374-394 (reason required) | none |
| R-PW58 (b) duplicate question merged, one answer reaches both | built | steward.go:398-429; worker.go:275-278, :315-325 | TestMergedQuestionsShareAnAnswer (hub_test.go:773) |
| R-PW58 (c) restatement beside the worker's words | built | steward.go:431-454; hub.go:531-532 (inbox text); ui/home.html:8, ui/item.html:22 | TestStewardSeesWorkersQuestions (hub_test.go:741) |
| R-PW58 (d) each owner answer passed to the steward | partly built (F3) | worker.go:326 (Answer), :415 (Reply), :456 (Overturn) -> steward.go:540-548 -> notifySteward(..., false) steward.go:39-42 | no Go test; e2e_steward.py only waits for the steward to go idle (:113), doesn't check the answer reached it |
| R-82AJ steward's model a setting, Opus by default | built | steward.go:16-24; retention.go:65-71 ('default' clears it); cli/commands.go:144; ui/projects.html:22-23; run uses it steward.go:161 | no Go test of the steward model or its default (TestSettings covers the worker model only); e2e_steward.py sets sonnet, so the default isn't exercised |
| R-9MZ5 DCG rules re-implemented in the hub binary, PreToolUse hook on workers, under DCG's licence with rider | built (see F6 on the documented parity gap; F5 on silent non-installation) | cmd/imgr/main.go:13-14 (`imgr guard` in the same binary); guardhook.go:17-46; runner.go:146; guard/dcg/packs.json embedded (dcg.go:12-13); dcg/LICENSE (MIT + OpenAI/Anthropic rider), dcg/NOTICE.md, check.go:1-4, dcg.go:1-3, README.md:38-39 | TestGuardBlockHoldsTheItem checks the settings file (hub_test.go:825-827); TestDCGCases parity floors (dcg_test.go:41-43) |
| R-ANHM fails closed on an unanalyzable command or its own error | partly built (F5) | hook.go:19-52 (recover -> deny; unreadable/unparsable input -> deny); check.go:26-30 (rules fail to load -> deny); engine.go:165-203 (depth, length, deadline, regex budget -> Unverified -> deny) | TestHook "not json" (hook_test.go:27-35); TestPipeline Unverified cases (guard_test.go:41,55); TestNoPanicOnPrefixes, TestLongCommands, FuzzEvaluate; no test of the panic path |
| R-KVHS block told (rule + instead), item held, nothing retried | partly built (F7, F8) | hook.go:66-75 (message), :79-95 (report to hub); steward.go:501-517 (RecordBlock); runner.go:426-432 (hold); steward.go:180-229 (steward runs never retried) | TestGuardBlockHoldsTheItem (hub_test.go:811); TestHook |

### F1: The owner-only actions (approving checks, chatting and answering as the owner) can be done by any local process, workers and the steward included, through the unauthenticated UI routes
- kind: partly-built
- where: internal/hub/web.go:91-137 (POST /ui/items/{id}/approve :127, /ui/chat :118, /ui/questions/{id}/answer :130, /ui/settings :115); internal/hub/api.go:203-227 (localOnly); R-T91M, R-PMNJ; tension with R-57QK
- evidence: The REST API checks roles (api.go:254), and approve is owner-only (api.go:159). But the /ui/ POST handlers take no token: localOnly only refuses non-loopback hosts and requests with a cross-site Sec-Fetch-Site or a foreign Origin header, which a command-line HTTP client doesn't send. Every agent run gets IMGR_URL in its environment (runner.go:212). So a steward could `curl -X POST $IMGR_URL/ui/items/W-x/approve` to approve its own checks, or post to /ui/chat and the message would be stored as the owner's words (steward.go:67, From "owner") and could then be captured as the owner's intent. hub.json, holding the owner's token, is also readable by the same OS user (hub.go:201-204, mode 0600 doesn't separate the agent from the owner). Nothing in the guard covers either. Whether auto mode's classifier would stop it was not checked. R-57QK ("needs no login") explains why the UI has no auth, but it conflicts with the role separation R-T91M and R-PMNJ need.
- fix: Owner decision: e.g. give the UI a session cookie or CSRF token issued only to a browser (minted at `imgr serve`, never in an agent's env), and keep hub.json out of agents' reach, or accept the risk explicitly and record that in R-T91M/R-PMNJ or a decision.
- who: owner
- confidence: high (code path); medium (whether an agent would actually do it)

### F2: "Never edits an intent entry" relies on instructions alone, and the steward has no allowed way to record a new decision entry
- kind: partly-built
- where: internal/hub/packet.go:132,139; internal/hub/steward.go:477-498; R-5PVE
- evidence: The steward runs with the Write/Edit tools and a shell in the project folder (runner.go:26, only PowerShell is disallowed). Nothing in the hub or guard stops it editing intent-kit/intent/log/ or writing a new log file; only the packet text says not to (packet.go:132). The kit's tools for a new D- entry (entry.py decision) commit by themselves, but the packet says "Commit only through imgr commit-docs" (packet.go:139), and the hub has no command for decisions. So "keeps the decisions current" can only mean editing existing decision files. R-5PVE is a target requirement, so instruction-only may be intended; that isn't recorded anywhere I found.
- fix: Either add a steward command that records a decision through entry.py decision (and tell the steward about it), or state in R-5PVE that the steward only edits existing decisions. For the intent log, decide whether instruction-only is enough or add a check (e.g. CommitDocs or the hub refusing to proceed if intent-kit/intent/log/ has uncommitted changes after a steward turn).
- who: owner
- confidence: medium

### F3: When the steward is switched off, the owner's answers, replies and overturns no longer reach it, though the setting says it only stops workers' questions and follow-ups
- kind: partly-built
- where: internal/hub/steward.go:39-42, :540-548; worker.go:326,415,456; cli/commands.go:145; retention.go:88; R-PW58 (d)
- evidence: tellStewardOwnerWords calls notifySteward(..., fromOwner=false), and notifySteward drops anything with fromOwner=false when Settings.StewardOff is set. The setting's help says it controls "whether workers' questions and follow-ups go to the steward (your chat messages always do)", and the settings reply says the same (retention.go:88). So with the steward off, the owner's answers are silently not passed on, and the steward's projections fall behind with no catch-up when it is turned back on. R-PW58 says each answer is passed to the steward. No test covers this.
- fix: Either pass the owner's words with fromOwner=true (they are the owner's words), or say in the setting's help and in R-PW58 that turning it off also stops answers. Add a Go test that an answer lands in the steward's inbox.
- who: owner (which behaviour is wanted); steward (the help text and test once decided)
- confidence: high

### F4: The follow-up half of R-PW58 has no test at all
- kind: partly-built
- where: internal/hub/steward.go:327-394, :534-538; hub_test.go; scripts/e2e_steward.py
- evidence: No Go test or e2e step exercises propose-item --from-followup, set-aside, or tellStewardFollowup (grep for followup/SetAside in *_test.go and scripts finds nothing). The code reads correctly: the follow-up must belong to the steward's project, its status becomes "proposed as W-n" or "set aside: <reason>", and an empty reason is refused.
- fix: Add a hub test: a worker proposes a follow-up, the fake steward turns one into a proposed item and sets another aside; check the statuses and that the item stays proposed.
- who: steward
- confidence: high

### F5: The guard fails open in places outside its own code: it is silently not installed when it has no rules, and a hook that times out or can't be started is left to Claude Code
- kind: partly-built
- where: internal/hub/guardhook.go:17-20; internal/guard/check.go:17-22; internal/hub/hub.go:110-112; guardhook.go:26 (timeout 30); R-ANHM
- evidence: (1) writeGuardSettings returns nil and installs nothing when guard.Ready() is false or cfg.Imgr is empty; the hub then starts workers with no guard and says nothing (no log line, no refusal to start). The comment explains why (a guard without rules would block everything), but the outcome is that runs proceed unguarded instead of being refused. With the rules embedded this is unlikely in practice. (2) Inside `imgr guard`, errors and panics in the main goroutine deny (hook.go:20-25), an unrecovered panic elsewhere exits with Go's status 2, which Claude Code treats as a blocking hook result. But if the hook can't be started (binary moved or replaced mid-run) or runs past its 30 s timeout, what happens is up to Claude Code. My understanding of Claude Code's hook docs is that these are non-blocking errors and the tool call goes ahead; I did not verify that here. The engine's own 3 s deadline (engine.go:84) is only checked when a nested eval starts (engine.go:200), so a long parse can still run past it. There is no test of the panic path.
- fix: Have the hub refuse to start runs (or hold the item) when the guard can't be installed, instead of running unguarded. Check (E- experiment) how Claude Code treats a hook that times out or fails to start, and if it lets the call through, record that as a known limit of R-ANHM, or find a way around it. Add a test that a panic inside Check becomes a deny.
- who: owner (whether to refuse to start runs); steward (test and experiment)
- confidence: medium (1 high, 2 depends on Claude Code behaviour I didn't verify)

### F6: The port lets through a few percent of the commands DCG's own tests expect it to block, under a decision the owner hasn't agreed yet
- kind: other
- where: internal/guard/dcg_test.go:41-43, TestDCGCases output; intent-kit/plan/decisions/D-9H1N-guard-port-of-dcg.md:51-54 (status provisional, agreed_by: [])
- evidence: Running it now: pack/deny 3852/3969, integration/deny 1081/1124, pipeline-corpus/deny 286/314 decided as DCG does, so about 190 DCG deny cases are allowed. D-9H1N documents this (point 8) and sets floors. R-9MZ5 says the guard "re-implements DCG's rules" without a tolerance. Not a code defect: a gap the record documents, waiting for the owner.
- fix: Owner confirms or overturns D-9H1N; if confirmed, R-9MZ5 could cite it for the measured coverage.
- who: owner
- confidence: high

### F7: A guard block doesn't always hold the item: an open question parks it instead, and a block the hub never heard about can end in "done"
- kind: partly-built
- where: internal/hub/runner.go:422-432 (case order in settle), :400-406, :318-325; internal/guard/hook.go:77-95; R-KVHS
- evidence: (1) In settle, `open > 0` (parked) comes before `len(r.GuardBlocks) > 0` (held). If a worker is blocked and then asks a question, the item is parked, the hold reason with the rule never appears, and when the owner answers, the worker resumes automatically. The owner gets the question but is not told about the block. (2) The hub only knows a block was a guard block if `imgr guard`'s best-effort POST to /v1/blocks got through (5 s timeout, errors ignored). Otherwise the denial shows only as a generic refusal from permission_denials (Kind "unknown"), and the refusal case comes after `ReportStatus == "done"`. So a worker that was blocked and then reported done ends as done, not held. hook.go:78 says the hub "also sees the call in the turn's permission_denials", but nothing treats that as a hold when there is a report. TestGuardBlockHoldsTheItem covers only the path where the report gets through and nothing else is going on.
- fix: In settle, check guard blocks (and hook-denied refusals) before the parked and done cases, or include the block in the parked item's hold or question view. Spot a guard deny in permission_denials by its "Blocked by the command guard" reason, so a lost POST still holds the item. Add tests for both.
- who: owner for (1) (whether a question after a block should park or hold); steward for (2)
- confidence: high (code order); medium (whether a hook deny reaches permission_denials as the comment assumes)

### F8: The block message tells the agent to use `imgr report --status blocked`, which the steward can't run
- kind: partly-built
- where: internal/guard/hook.go:72-73; internal/cli/commands.go:69 (report is worker-only); R-KVHS
- evidence: Verdict.Message always ends with "say so with `imgr report --status blocked`; the owner decides." The steward gets the same hook (guardArgs on every run, runner.go:146), but `report` has Role "worker", so the steward's client hides it and the hub refuses it with a 403. The steward has no item to hold. The hub adds a note to its chat reply (steward.go:212-215), so the owner does see the block. Only the instruction to the steward is wrong. Also, "what to do instead" is given only when the DCG rule has an alternative (hook.go:69-71); otherwise the agent gets only the generic instruction.
- fix: Choose the closing sentence by IMGR_ROLE (for the steward: "tell the owner in your reply").
- who: steward
- confidence: high

Notes for the automated audit:
- Worth checking: the order of cases in settle-style switch statements (F7), whether flags like fromOwner match what the help text claims (F3), and whether a role check that exists on one surface (REST) also exists on the others (UI POST routes, F1). All three were found by reading the code paths, not names. Running TestDCGCases with -v gave the real parity numbers, which aren't in the requirement.
- Noise to avoid: R-9MZ5's licence condition was fully met (LICENSE with rider unmodified as far as can be checked offline, NOTICE, package comments, README); comparing the LICENSE to upstream needs the network, not done. "Not tested" for R-82AJ's default is minor.
- Hard: R-ANHM's fail-closed depends on how Claude Code treats a hook that times out or crashes, which can't be settled from this repo; I marked it unverified rather than guess.
- Effort: about 20 files read in full or in part (around 3,500 lines of Go plus tests and two decisions), one full test run and one verbose run of TestDCGCases.
