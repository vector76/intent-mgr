Checked: the 14 Milestone 1 requirements (R-2JT9 .. R-53Y1, intent-kit/plan/requirements.md:23-60) against the code in internal/hub/ (runner.go, worker.go, hub.go, api.go, packet.go, record.go, retention.go, state.go, web.go, ui/*.html), internal/cli/ (main.go, commands.go), cmd/imgr/main.go; the tests in internal/hub/hub_test.go and internal/cli/cli_test.go (`go test ./internal/hub/ ./internal/cli/`: all 17 hub tests and 6 cli tests PASS, run 2026-11-28); scripts/e2e.py read only, not run; decisions D-1PB8 (replaced) and D-5J0K; intent entries I-H7N9, I-HHXT, I-ZBMS, I-G4SX, I-NY4J; experiment E-E79Q README. 7 findings.

## Status table

| Req | Status | Code | Tests (all pass) |
|---|---|---|---|
| R-2JT9 headless `claude -p` stream-json on Windows | built | runner.go:144-150 (args), :37-47 (taskkill /T on Windows), :216-352 (stream parse) | all hub_test runs use a fake `claude` (hub_test.go:47-123); real CLI only in scripts/e2e.py (not run) |
| R-RCWK REST + generated OpenAPI, thin client `imgr`, no MCP | built | api.go:55-182 (Routes), :191-194 (/v1/openapi.json), :342-400 (OpenAPI from Routes); cli/commands.go:57-185; cmd/imgr/main.go; no "mcp" anywhere in internal/ | TestOpenAPI, TestClientMatchesRoutes, TestAPIRoles, cli TestBuild* |
| R-PNKX auto mode checked every run, else stopped + held | partly built (F1) | runner.go:26 (`--permission-mode auto`), :267-279 (init check, kill), :419-421 (hold) | TestNotAutoModeIsHeld |
| R-SP1X refusal = block, recorded, held, never retried | partly built (F2) | runner.go:289-294, :317-327 (record), :445-448 (hold only when no report) | TestRefusalIsHeldNotRetried (refusal + no report only) |
| R-8C50 blocking question returns at once, park, resume same session | built | worker.go:35-55 (Ask returns at once), runner.go:422-425 (park), worker.go:340-369 (queueResume), runner.go:114-127 (`--resume` same SessionID) | TestAskParkAnswerResume, TestMergedQuestionsShareAnAnswer |
| R-XHF6 answer recorded verbatim as intent, with question, before the worker gets it | built (no-kit exception, F6) | worker.go:265-329 (capture, then queueResume), record.go:34-99 | TestAskParkAnswerResume (entry content, resume text) |
| R-ZDAP goal packet contents, starts with hub tag | built (cap noted in F7) | packet.go:44-77, :80-112; cli/main.go:156-165 (AllHelp) | TestAskParkAnswerResume (packet assertions), TestRequirementText, TestWorkerHelpHidesOwnerCommands |
| R-N5Z8 escalation by kind of choice | built (as packet contract) | packet.go:15-29; worker.go:35-72 (ask / propose-decision); hub.go:572-590 (digest) | TestAskParkAnswerResume (contract text, PD-1 in digest) |
| R-Y7YQ worker identity, advisory reservations kept while parked/interrupted, released at end | built | runner.go:113-125 (one worker per item), hub.go:342-362 (release on end), worker.go:159-228; hub.go:94-103 (interrupted keeps them) | TestAskParkAnswerResume (held while parked, 0 after done, token dead); TestRestartMarksRunningWorkersInterrupted (no reservation check) |
| R-CVHE everything from CLI or basic UI; UI only what CLI does | partly built (F4) | cli/commands.go:127-185; web.go:80-138, ui/*.html | TestUIPolling (renders only), TestClientMatchesRoutes |
| R-36CG transcript copied into record after every run, incl. hub-ended | built | runner.go:338 (sweepRecord after every run, before settle), record.go:103-115 | TestAskParkAnswerResume (RecordSweep with a stub tool) |
| R-57QK localhost only, no login | built | hub.go:190 (127.0.0.1), api.go:199-227 (Host/RemoteAddr/Origin checks); client reads token from hub.json (cli/main.go:510-523) | TestAPIRoles (foreign Host, cross-origin form) |
| R-25QW state doesn't grow: ended items deleted after a set time | partly built (F3, F6) | retention.go:14, :24-30, :102-136; runner.go:56-59 (hourly) | TestPurgeEndedItems, TestSettings |
| R-53Y1 worker model settable from CLI or UI, hub and per item | partly built (F5) | retention.go:17-22, :33-90; api.go:136-143; ui/projects.html:16-27; per item: hub.go:268-283, ui/home.html:68 | TestSettings (hub-level via API only) |

### F1: A run that never reports a permission mode is not stopped; only a reported non-auto mode is
- kind: partly-built
- where: internal/hub/runner.go:267-279, :419-421; R-PNKX
- evidence: the auto-mode check sits inside `case typ == "system" && sub == "init"`; `pr.notAuto` is set only there. If no init event arrives (or it lacks `permissionMode`, which still triggers since "" != "auto" — but only if the init event itself arrives), the run continues and can end `done` (settle's `pr.notAuto != ""` case never fires). R-PNKX says "a run that doesn't report auto mode is stopped". In practice Claude Code always emits init first (E-E79Q), so this is a robustness gap, not an observed failure. Also no test for a run without init.
- fix: track whether an init with `permissionMode == "auto"` was seen; on the first non-init event before it (or at the end of the run without it), kill and hold with "the run never reported its permission mode". Add a fake-claude mode that skips init.
- who: steward
- confidence: medium

### F2: A refused tool call does not hold the item when the worker then reports done or failed
- kind: contradicted-by-code
- where: internal/hub/runner.go:435-448 (settle order); R-SP1X
- evidence: in `settle`, `ReportStatus == "done"` (endItem StDone) and `"failed"` come before `len(r.Refusals) > 0`; the refusal case says "...and the run ended without a report". So a run with an auto-mode refusal followed by `imgr report --status done` ends the item as done; the refusal stays only in the run record (`imgr run`), not in the inbox. E-E79Q README:131 found agents carry on after a refusal in about half the runs, so this path is common. By contrast guard blocks (runner.go:426-432) hold even after a done report, which TestGuardBlockHoldsTheItem checks. R-SP1X: "the hub records it and holds the item for the owner". The only test (TestRefusalIsHeldNotRetried, fake mode "refuse") emits no report, so the done path is untested.
- fix: move the refusal case above the done/failed cases (as for guard blocks), appending the worker's report to the hold reason; add a fake-claude mode "refuse then report done" and a test. If the owner prefers that a worker that worked around a refusal may finish, the requirement should say so instead (owner decision).
- who: owner (which behaviour is wanted), then steward
- confidence: high (code behaviour); medium that the owner meant "always hold"

### F3: Steward runs, their logs and the chat are never deleted, so the hub's state still grows without bound
- kind: partly-built
- where: internal/hub/retention.go:102-136; internal/hub/steward.go:68, :161, :233; R-25QW
- evidence: `purgeEnded` only removes records tied to an ended work item (`gone[r.Item]`). Steward runs are created with no Item (steward.go:161: `&Run{... Worker: s.Name, Project: p.ID ...}`), and chat messages (`st.Chat`, steward.go:68, :233) have no item; neither is ever filtered, and run logs in runs/ accumulate. R-25QW's first clause is "The hub's state doesn't grow indefinitely" (I-HHXT: "I don't want it to grow indefinitely"). The steward is Milestone 2, so this is a gap the M2 work introduced against an M1 requirement; the requirement's second sentence only speaks of work items, so it's ambiguous whether chat is in scope.
- fix: add retention for steward runs/logs and chat older than the retention period (or a separate setting), or state in R-25QW that only work-item state is bounded and record the chat as an open question.
- who: owner (scope), then steward
- confidence: medium

### F4: The UI shows a work item's history, which the command line can't; the command line can't follow a live run
- kind: partly-built
- where: internal/hub/web.go:275-279 + ui/item.html:45 (History); internal/hub/hub.go:446-506 (ItemText has no history); hub.go:592-621 and cli/commands.go:181 (`imgr run` is a snapshot); R-CVHE
- evidence: R-CVHE requires "follow a run" from both, and "The UI does only what the command line does" (I-G4SX: "kept to exactly what the command-line tool already does"). The UI's run page polls new lines live (web.go:304-325); `imgr run RUN` prints the log once, with no follow option. The item page lists the item's History events; `imgr show` prints questions, decisions, notes, follow-ups and runs but not History, and no route exposes History. Both are small; whether re-running `imgr run` counts as "following" is a judgement. (Also: web.go:137 registers `/ui/workers/{id}/release` but no page has a form for it; harmless.)
- fix: add the item's history to `ItemText` (and so to `imgr show`), and either a `--follow` option for `imgr run` (poll the same lines) or accept the snapshot and say so in R-CVHE.
- who: steward (history); owner (whether a follow mode is needed)
- confidence: medium

### F5: A work item's model can be set only when the item is added, not changed afterwards
- kind: partly-built
- where: internal/hub/hub.go:268-283 (AddItem sets Model), api.go:146-154, ui/home.html:68, cli/commands.go:159; no route or UI form changes `Item.Model`; R-53Y1
- evidence: R-53Y1: "a setting the owner can change from the command line or the UI, for the hub and per work item". Hub-level: `imgr settings --model`, POST /v1/settings, UI projects.html:16-27; works. Per item: `--model` on `imgr add` and the UI add form only; an item proposed by the steward (`propose-item --model`, api.go:101-108) or one that is held can't have its model changed by the owner. Also only the hub-level API path is tested (TestSettings); per-item model, the UI settings form, and the CLI flag aren't. Note the "per work item" wording comes from D-5J0K item 4, not from I-HHXT itself ("a configurable option that the tool provides").
- fix: add an owner route + `imgr set-model ITEM MODEL` (and a field on the item page) that changes `Item.Model` for runs that start from then on; test it.
- who: steward
- confidence: medium (depends on whether "change" includes after creation)

### F6: Two agreed exceptions in D-5J0K aren't in the requirements' wording
- kind: requirement-mismatch
- where: intent-kit/plan/requirements.md:56-58 (R-25QW), :36-37 (R-XHF6); code retention.go:110, record.go:41-43 / worker.go:331-336
- evidence: the code keeps an ended item with unconfirmed decisions forever (retention.go:110, `h.unconfirmed(it.ID) == 0`), as D-5J0K item 1 says (agreed_by Jamie); R-25QW says an ended item "is deleted ... a set time after it ends" with no exception. For a project without intent-kit, an answer is kept "hub-only" and given to the worker without any intent entry (record.go:41-43), as D-5J0K item 7 says; R-XHF6 says the answer is "recorded verbatim as an intent entry ... before the worker gets it" without exception. The code follows the decision; the requirement text is what's out of date.
- fix: add the exceptions to R-25QW and R-XHF6 with a citation of D-5J0K.
- who: steward
- confidence: high

### F7: The goal packet carries the decisions only as a list of file names once they pass 30,000 characters
- kind: requirement-mismatch
- where: internal/hub/packet.go:41, :103-111; R-ZDAP
- evidence: R-ZDAP: "the goal packet carries ... the project's decisions". `recordSection` includes them in full only while the total is <= maxRecordText (30000); above that it lists paths and tells the worker to read them. This is a sensible size cap but isn't stated in the requirement or a decision I found (D-5J0K doesn't mention it). Low impact while R-ZDAP is a target.
- fix: either state the cap in R-ZDAP (or a provisional decision), or confirm with the owner.
- who: steward (record a provisional decision) / owner (confirm)
- confidence: medium

Notes for the automated audit:
- Worth checking: the order of cases in `settle` (runner.go:413-453) against each hold/park requirement. That's where F2 was, and it isn't visible from function names or test names (TestRefusalIsHeldNotRetried passes and reads as if it covers R-SP1X). Checking which paths the fake-claude modes exercise (hub_test.go:86-118) against each requirement's clauses was the most productive check.
- Worth checking: requirement wording against the decisions it cites (F6). The code was right there and the requirement was out of date. It's cheap to check by diffing the decision's exceptions against the requirement's text.
- Probably noise: "agents reach it only through the client" (R-RCWK). Workers have IMGR_TOKEN in their environment and could call the API with curl, but nothing in the intent asks for that to be enforced, so I didn't report it. Same for the short race between the init event and the kill in R-PNKX, and sweepRecord reporting success when capture_session's git commit fails quietly (capture_session.py:117-122 prints to stderr and exits 0). Both are real but small.
- Hard: what "the worker stops" (R-8C50) means. The hub tells the worker to stop and parks the item even if the worker reports done, but it doesn't kill the run, so I treated that as built. Also hard: whether M2 additions (steward, chat) count against M1 requirements (F3).
- Effort: about 4,000 lines of Go read in full (the hub and cli packages, not the guard), plus 2 decisions, 5 intent entries and one experiment README. The tests take about 7 seconds.
