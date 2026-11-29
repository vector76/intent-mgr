---
id: E-1K5T
date_started: 2026-11-29
status: done
kind: test
question_from: [I-T1DG]
---
# Where do recorded sessions lose effort, and what upfront instruction or tool would have prevented it?

**Question:** Across every recorded session of this project, which errors and wasted effort
come up again and again? For each, what is the likely root cause, and what instruction or
tool, given upfront, would have prevented it? Where would that change go (I-T1DG)? This is a
survey only: it changes no code, prompts, rules or settings.

## Method

W-F4AJ, 2026-11-29. A script pass, with no model reading, then a hand reading of cases.

1. **Script.** `scripts/sessionsurvey` reads every transcript in the private record
   (`intent-kit/record/sessions/`, subagent transcripts included). It reuses guardcorpus's
   (E-6CZB) way of reading tool calls and their results, and its privacy check. Rerun it with:

   ```
   go run ./scripts/sessionsurvey -out "$TEMP/sessionsurvey" -skip-item W-F4AJ
   ```

   `-out` must be outside the repository or under `intent-kit/record/`, and the tool refuses
   anything else. Stdout gets counts only. Every signal, with its session, turn, call number
   and a clipped raw excerpt, goes to `OUT/events.jsonl`, and per-session totals to
   `OUT/sessions.jsonl`. `-skip-item W-F4AJ` leaves out this survey's own session.
2. **Role.** Each session is sorted by role from its opening prompt: steward, worker, audit or
   other (interactive design sessions, experiment test cases, subagents, one commit task).
   A worker session's review turn (the one that begins with the owner's review prompt) is
   counted as the role **review**. Its commit and audit-fix turns stay under worker.
3. **Signals.**
   - failed tool calls, sorted by kind of failure;
   - auto-mode refusals and command-guard blocks, with what the agent did next;
   - a command run again after it failed;
   - edits redone (a revert, or a re-edit of text the session had just written);
   - source files rewritten by a Python, sed or perl one-off instead of the Edit tool;
   - build failures in a file the session never named, so another worker's change;
   - hub commands chained or piped, which the packets ask agents not to do;
   - `imgr ask`, `imgr wait`, provisional decisions and reports by status;
   - the hub's resume turns: items stopped and held, by reason, and how the owner resumed
     them, resumes after a wait, and audit findings sent back to the item;
   - review turns that changed code;
   - owner messages that match a correction phrase. This one is a heuristic and was checked
     by hand.
4. **Cost.** "Lost" counts the failing call plus the calls after it, up to the first success
   of the same tool in that turn (at most 5). A hold or a wait counts as one owner turn.
   Signals are clustered by kind and finer cause, then ranked by count and cost.
5. **Hand reading.** For the top clusters, a few cases each were read in the raw events and
   transcripts to find the root cause.

Sessions are cited by the first 8 characters of their id, with t = human turn (1 is the
opening prompt) and c = tool call number in the session. Examples below are paraphrased or
sanitized by hand. No transcript text is copied.

## Result

**Read:** 167 transcripts from 2026-11-27 to 2026-11-29, with this survey's own session left
out. The record grows while work goes on, so a rerun reads more sessions and its counts
come out a little higher. In the review turn, the heredoc handling was fixed: a heredoc
body now ends only at its own delimiter. That raised the chained-hub-command count by 2.
No other count changed.

| Role | Sessions | Human turns | Tool calls |
|---|---:|---:|---:|
| steward | 14 | 226 | 1,017 |
| worker (review turns included) | 82 | 279 | 4,843 |
| audit | 37 | 37 | 638 |
| other: 15 subagents, 9 interactive, 5 test cases, 4 empty, 1 commit task | 34 | 115 | 1,960 |

Edit and Write tool calls, all roles: 1,148.

**Signals by role.** Review is the review turn of a worker session. Lost is in calls, or in
owner turns for holds and waits.

| Signal | Total | Steward | Worker | Review | Audit | Other | Lost |
|---|---:|---:|---:|---:|---:|---:|---:|
| source file rewritten by a script | 572 | 110 | 379 | 49 | 0 | 34 | — |
| hub command chained or piped | 301 | 71 | 199 | 31 | 0 | 0 | — |
| shell command failed | 167 | 8 | 93 | 8 | 3 | 55 | 302 |
| edit redone | 69 | 6 | 34 | 1 | 0 | 28 | 69 |
| review turn | 69 | — | — | 69 | — | — | — |
| resumed after waiting for files | 34 | 0 | 34 | 0 | 0 | 0 | 34 |
| item stopped and held | 20 | 0 | 17 | 3 | 0 | 0 | 20 |
| owner message matching a correction phrase | 18 | 13 | 0 | 0 | 0 | 5 | 18 |
| audit findings sent back to the item | 12 | 0 | 12 | 0 | 0 | 0 | — |
| command-guard block | 11 | 1 | 10 | 0 | 0 | 0 | 16 |
| `imgr wait` | 11 | 0 | 10 | 0 | 1 | 0 | — |
| other tool failure (Edit, Write, TaskStop, browser) | 9 | 0 | 5 | 1 | 0 | 3 | 26 |
| auto-mode refusal | 7 | 1 | 6 | 0 | 0 | 0 | 14 |
| context compacted | 4 | 0 | 0 | 0 | 0 | 4 | — |
| `imgr ask` (question to the owner) | 4 | 0 | 3 | 0 | 0 | 1 | — |
| same command failed again | 1 | 0 | 1 | 0 | 0 | 0 | — |

Also counted: 244 owner messages (184 to the steward, 60 in interactive sessions), 51
provisional decisions, and 244 reports. Of the reports, 162 were worker done, 69 review done
and 8 worker blocked; there were no failed reports.

**Failed shell commands, by cause:**

| Cause | Count | Sessions |
|---|---:|---:|
| Go build or vet failed | 32 | 20 |
| other non-zero exit (mostly grep finding nothing, or a probe) | 32 | 23 |
| Go source left with an unterminated string by a scripted edit | 23 | 19 |
| Go tests failed (two interactive build sessions) | 18 | 2 |
| Python script failed | 17 | 11 |
| bash quoting broke the command (mostly a Python heredoc) | 14 | 14 |
| Go build or vet failed in a file the session never named | 11 | 7 |
| `imgr` used wrongly (unknown command, usage) | 9 | 7 |
| `imgr` refused by the hub | 6 | 6 |
| PowerShell error, path not found, encoding | 5 | 4 |

## Findings, ranked

### 1. Source files edited by inline Python or sed scripts break the code

- **How often:** 572 shell commands rewrote a `.go`, `.html` or `.md` file through Python
  (522), sed (45) or perl (5), in about 100 sessions. Over the same period there were
  1,148 Edit and Write calls. The breakage that followed:
  - 23 Go builds failing with "string literal not terminated" or "newline in string", in 19
    sessions;
  - 14 commands that bash couldn't parse (unexpected EOF, mostly a Python heredoc), in 14
    sessions;
  - a Go file left with NUL characters, 4 failed builds in 251305ce;
  - a byte-order mark in the middle of a file, in bc08c387.

  About 80 calls were lost, plus the fix-up edits. This survey's own session hit the same
  failure once, while tightening the script.
- **Cases:**
  - 69b0bbe5 t1 c15: quota.go no longer builds after a Python replace;
  - 59dd703a t2 c18: api.go;
  - 26de458e t2 c18: runner.go;
  - 3f6f3e22 t3 c66, in the review turn: commit.go;
  - 225795cc t1 c12 and 78276125 t1 c34: the heredoc itself broke;
  - 251305ce t1 c18: NUL characters.
- **Root cause:** The replacement text sits in Python `'''...'''` strings, which turn Go's
  `\n`, `\t` and `\"` escapes into real newlines and tabs. Large heredocs also break bash
  quoting. Agents reach for scripts to make several replacements at once. Nothing upfront
  says to prefer the Edit tool, or how to script an edit safely.
- **Suggested change:** "Edit source with the Edit tool. If you must script a rewrite, put
  the script in a temp file, use raw strings (`r'''...'''`), and run gofmt and go vet right
  after."
- **Where:** a project rule in CLAUDE.md, and the worker packet's rules.
- **Confidence:** high on the cause and on the build failures. Medium on the 572: the
  detector matches a script that names a source file and writes a file, and its excerpt is
  clipped.

### 2. Every hold in the record was resumed by the owner with no new instructions

- **How often:** 20 holds in 18 worker sessions. All 20 were resumed with "the owner lets
  you carry on, with no new instructions", so the owner spent a turn on each and added
  nothing:
  - 6 auto-mode refusals (finding 4);
  - 4 command-guard blocks (finding 5);
  - 3 review turns that ended without a report;
  - 3 workers that reported blocked because files were held;
  - 2 holds where a needed file was expected by another item, and waiting would deadlock;
  - 1 expired sign-in;
  - 1 commit whose message didn't name the item.
- **Cases:**
  - review turns with no report: 38a7d8fc t4, bdeadfb8 t4, c0b492f5 t3. Each worker wrote
    its review summary as its final message and never ran `imgr report`.
  - reported blocked on held files: 40ebcd29 t2 and 94427e64 t2. Both said "nothing changed
    yet".
  - deadlock on internal/hub/hub_test.go: 3f6f3e22 t2 and c3828389 t3.
- **Root cause:** The hub holds an item for anything unusual, including cases where the
  worker's next step is plain. R-QVRA's one automatic continue for an auto-mode refusal now
  covers the commonest case, but it was built after most of these sessions. A review turn's
  closing line asks for a report, but nothing checks that one was made before the turn ends.
- **Suggested change:**
  - when a review turn ends without a report, the hub sends one automatic "report your
    review now" before holding;
  - a worker that reports blocked only on held files is turned into an `imgr wait`;
  - the review hub line says the turn must end with `imgr report`.
- **Where:** the hub (a tool change), and the review prompt's hub line.
- **Confidence:** high.

### 3. Workers in one checkout break each other's builds

- **How often:** 11 Go build or vet failures in 7 worker sessions, in files the session had
  never named. Another worker's half-done change was in the shared tree. It cost polling
  loops, workarounds and guard blocks.
- **Cases:**
  - one worker's unfinished image fields (a field missing from a CLI flag type and from the
    chat message type) failed the builds of 35d82722 (t1 c21, c29, c46, t2 c56), 5cb6957a
    t1 c7, 676792b7 t1 c6 and c9, and f35d7396 t1 c17 and c23;
  - 35d82722 polled until the tree built again;
  - f35d7396 copied the tree to a temp folder (c18, which the guard blocked);
  - 090d4879 t1 c16 and 4c07bf68 t2 c14 hit an undefined name in retention.go;
  - in 22833c2b t2 c72, 6606172c t1 c29 and 8d5d9c11 t2 c46, a name was declared twice in
    one package (two test helpers and one kit function). This was most likely two items
    adding the same name; it wasn't checked further.
- **Root cause:** Reservations keep two workers out of the same file. They don't keep the
  shared package building, and nothing tells a worker what to do when someone else's file
  breaks the build.
- **Suggested change:**
  - worker packet: "If the build fails only in files you haven't touched, don't fix them
    or loop waiting. Vet and test your own package or files, say so in your report, and
    leave a note";
  - for tests: put new test helpers in the item's own test file, named for the feature;
  - longer term, a worktree per worker, or a hub check that names the item whose files
    break the build.
- **Where:** the worker packet, and the hub (a tool change).
- **Confidence:** medium-high. "Never named" is strict, so the true count is likely higher.

### 4. Auto-mode refusals, and what the agent did after each

7 refusals in 7 sessions: 6 workers and 1 steward. The classifier gave these reasons:
Destructive or Unwanted Actions 4, Undermining Oversight 2, no explanation 1. No agent ran
the refused command again, and none asked the owner. Each found another way or moved on.
Every worker refusal held a finished item, and the owner resumed each one without
instructions. The owner asked the steward why this kept happening (89ab72c4 t10).

| Session | What was refused (sanitized) | What the agent did next |
|---|---|---|
| fc5665a5 t1 c23 | pointing `imgr` at a scratch hub by unsetting the worker's own hub settings | ran a narrower variant, then reported done |
| 462e4d2d t1 c35 | killing `imgr` processes by name | stopped its own background task by its id, then reported done |
| 5d8baac2 t6 c16 (steward) | running a new kit conversion on the real project | ran the read-only check instead |
| 69cb1fd0 t1 c80 | deleting a git lock file and committing in a temp repository | moved on (read the test it was writing) |
| bc08c387 t2 c74 | running a newly built `imgr`'s render, land and sync on the real repository | moved on (edited the README) |
| f742246b t1 c26 | `git stash` in the shared checkout to compare test results | ran the tests without the stash |
| 88271ad1 t2 c40 | inspecting another process by PID through PowerShell | killed the scratch hub by its PID with taskkill |

- **Root cause:**
  - 4 of 7 ran new or state-changing commands against the real project or the shared
    checkout. The worker packet now says to test new commands on a copy, but gives no tool
    for making one;
  - 1 was a kill by name (since forbidden by R-8KPS, and the hub now ends what a run
    starts);
  - 2 touched process or git internals.
- **Suggested change:**
  - worker packet: "Never run git stash, checkout, reset or restore in the shared checkout:
    other workers' uncommitted work is there";
  - a hub command that makes a throwaway copy of the project for trying commands that
    change data, so the instruction to test on a copy has a tool behind it;
  - keep R-QVRA's automatic continue.
- **Where:** the worker packet, and a tool.
- **Confidence:** high on counts and next actions. Medium on root causes, since the
  classifier gives a category, not a reason.

### 5. Command-guard blocks happened only before the guard was tuned

- **How often:** 11 blocks in 8 sessions, 16 calls lost, 4 items held. All were on
  2026-11-28, before W-N438 tuned the guard (E-6CZB), which is now off by default. Rules
  that fired:
  - redirect-truncate-dynamic-path, 7 times: writing a file with `cat > "$T/x" <<EOF` in a
    folder made with mktemp;
  - show-redirect-overwrite-source, 2;
  - rm-rf-general, 1;
  - checkout-discard, 1.

  After each block the agent ran a different command 7 times, switched to the Write tool 2
  times, and ran a narrower variant 2 times. None retried the blocked command.
- **Cases:** 37544344 t1 c7, 5cb6957a t1 c15, 676792b7 t1 c10, f35d7396 t1 c18 and c19, and
  ae374099 t1 c17 and c19.
- **Root cause:** The guard wasn't tuned yet. It read every Bash command in three dialects,
  and its redirect-truncate-dynamic-path rule fired on ordinary writes into folders made
  with mktemp, whose paths it couldn't resolve. E-6CZB and W-N438 tuned exactly this.
- **Suggested change:** none beyond E-6CZB. Rerun this survey once the guard is back on.
- **Where:** —
- **Confidence:** high.

### 6. Review turns change code more often than not, and some end without a report

- **How often:** 69 review turns.
  - 43 changed code: through the Edit tool, or a script that rewrote a source file;
  - 26 changed nothing;
  - the reports' wording agrees roughly: 43 say they found something;
  - 3 review turns ended with no report (finding 2);
  - in 12 items, the audit then found something for the item itself and sent it back.
- **Cases:**
  - 26de458e: an over-broad text replacement;
  - 3f6f3e22: commit matching that took another item's commit;
  - 12141b91: a git subprocess run under the hub's lock on every page render.
- **Root cause:** first passes are often finished without a second look, and the review
  catches it. That's the review working, but it also means the done report often comes too
  early.
- **Suggested change:**
  - worker packet: before the first done report, reread your own diff and run the tests;
  - review hub line: the turn ends with `imgr report`.
- **Where:** the worker packet, and the review prompt's hub line.
- **Confidence:** medium. The changed/unchanged split depends on the edit detector.

### 7. Hub commands chained against the packet's rule

- **How often:** 301 shell calls in 70 sessions (worker 199, steward 71, review 31) ran a hub
  command chained with `;` or `&&`, piped, or after a `cd`. 129 of them start with
  `cd <project>;`. No failure in the record traces to the chaining.
- **Cases:**
  - 0bf1ca40 t1 c4 and c5: `cd <project>; imgr expect …`;
  - 5cb6957a t1 c1 and c5: a hub command chained with grep and ls;
  - fc5665a5 t1 c27: a report written to a temp file and sent in the same command.
- **Root cause:** habit. The rule doesn't say why, and nothing enforces it.
- **Suggested change:** either give the reason in the packet, or drop the rule if nothing
  depends on it. The hub could also accept a chained call and say so.
- **Where:** the worker and steward packets.
- **Confidence:** high on the count, low on its cost.

### 8. `imgr` commands that don't exist for the caller, and refusals that could be avoided

- **How often:** 9 misuses in 7 sessions and 6 hub refusals in 6 sessions.
- **Cases:**
  - workers tried commands their hub didn't have: 35d82722 t2 c61 and c63
    (`imgr continue`), 59dd703a t2 c40 (`revise-item`, `drop-item`), 93c926e0 t1 c1
    (`items`);
  - 94427e64 t1 c3: the item told it to use `imgr wait`, but the running hub was older and
    lacked it;
  - 2c2d1420 t1 c19: text given both inline and with `--file`;
  - the steward's `--question` was refused as not word-for-word, twice: 33698df1 t2 c12
    and c033e41c t16 c49;
  - two auditors ran `imgr code` and were refused with a message that reads as if the kit
    had a repository of its own: 2bcebd09 t1 c9 and 9781fc83 t1 c6.
- **Root cause:**
  - workers building hub commands try them on the installed hub;
  - a packet can describe a command the running hub predates;
  - the steward retypes its own words instead of copying them.
- **Suggested change:**
  - the hub lists in each packet only the commands it serves;
  - a work item that needs a newer hub says so;
  - `imgr capture` takes the steward's earlier reply by reference instead of quoted text;
  - clearer wording for the code-notes refusal.
- **Where:** the steward packet, the hub (tool), and the audit's refusal message.
- **Confidence:** medium.

### 9. File contention: waits, and blocked reports with nothing done

- **How often:**
  - 34 worker sessions were resumed after waiting for files;
  - 11 `imgr wait` calls;
  - 3 blocked reports with no work done (40ebcd29, 94427e64, f35d7396);
  - 2 deadlock holds on internal/hub/hub_test.go (3f6f3e22, c3828389).
- **Root cause:** Items share a few large files, chiefly hub_test.go, hub.go, web.go and
  layout.html. Estimates leave out the test file the work will need.
- **Suggested change:**
  - when writing an item, name the test file it will extend, or give it its own test file;
  - project rule: new tests go in a feature's own `_test.go` file, not hub_test.go.
- **Where:** the steward packet (writing items), and a CLAUDE.md project rule.
- **Confidence:** medium.

### 10. The steward reported item state from memory

- **How often:** 18 owner messages matched a correction phrase. Read by hand, about 9 are
  real corrections of an agent. Two are about status out of date: 620bdc15 t55 (milestone
  status) and c033e41c t13 (items reported as awaiting approval after the owner approved
  them). Others:
  - a468c6cc t10: a choice built without the owner's answer;
  - 033d36d6 t20: a chart reading misunderstood.
- **Root cause and change:** already recorded as L-YNKY. The hub now sends the steward a
  state-change block each turn (seen 22 times in the record). No new change is suggested.
  Rerun the survey to check that it holds.
- **Where:** —
- **Confidence:** medium. The correction phrases are a heuristic.

### Counted but not findings

- **Edits redone** (69: 65 re-edits of text just written, 4 files rewritten): read by hand,
  these are mostly ordinary iteration, not rework.
- **Go test failures** in two interactive build sessions: normal development.
- **Non-zero exits from grep finding nothing:** not friction.
- **Questions to the owner:** only 4 `imgr ask` calls, against 51 provisional decisions.
  Workers rarely stop to ask.

## What it changed

Nothing yet. This is a survey. The suggested changes are for the owner to take up as work
items. They would go in:
- a CLAUDE.md project rule on editing source (finding 1);
- the hub's handling of holds that need no owner input (finding 2);
- worker-packet rules for a shared checkout (findings 3 and 4);
- the review hub line (findings 2 and 6);
- `imgr` packet and command hygiene (finding 8);
- test-file layout for items (finding 9).
