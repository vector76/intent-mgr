---
id: E-QF07
date_started: 2026-11-27
status: done
kind: test
question_from: [I-NY4J, I-PKWE]
---
# Does the intent-kit extractor handle headless transcripts?

Experiment 5 of the founding design ([docs/founding-design.md](../../../docs/founding-design.md), section 8).

**Question:** Run intent-kit's extractor on headless and resumed transcripts. Are there new record types? (Compare intent-kit's lesson on compaction summaries.)

**Depends on:** transcripts from experiment 1 (E-BRWF). Experiment 4 (resuming parked sessions) was dropped, so the resumed and forked sessions here are E-BRWF's and new small ones made with its `headless.py`.

**Design that rests on it:** founding design 3 (verbatim capture and provenance).

**Short answer:** mostly yes, with five things that are wrong for the hub. Headless transcripts land in the same place and the same format as interactive ones, the capture hooks fire, and in ordinary cases the extractor lists exactly the turns that were sent, in order. But it lists every turn written to stdin as a human message, whoever wrote it. The hub will write most of them itself, and as installed nothing separates a goal packet from the owner's answer. It also drops a message that starts with `<`, lists the interrupt marker as a human message, loses a repeated short answer sent while the agent is working, and can't see that a fork repeats its parent. All findings are listed under [Findings for the owner](#findings-for-the-owner). Nothing in the kit was changed.

## Method

Run on Windows 11 with Claude Code 2.1.332 on 2026-11-27, with the kit as installed here (kit 1.3.0): `extract_human_messages.py`, `capture_session.py` and the hooks in `.claude/settings.json`. Two sources of evidence:

1. **A survey of what was already on this machine**: 147 transcripts from this project's sessions and from experiments E-BRWF, E-E79Q and E-GNFJ (131 headless session files, 8 from the desktop app, 8 subagent files; Claude Code 2.1.290 to 2.1.332). It includes this experiment's own cases.
2. **24 new small headless runs**, each noting exactly what it wrote to stdin, so that what the extractor lists can be compared with what was sent. Prompts are one line, the model is `haiku`, and most runs have no tools.

| Script | What it does |
|---|---|
| [lab.py](lab.py) | shared helpers; imports E-BRWF's `headless.py` and the kit's extractor as installed |
| [t1_shapes.py](t1_shapes.py) | cases `s1` to `s11`, in a scratch directory outside the repository (no hooks, no `CLAUDE.md`): text input, several turns, odd message shapes, extra fields on the stdin line, turns sent while the agent works, a chosen session ID, resume, fork, interrupt, kill, `--no-session-persistence`, `--bare`, `/compact` |
| [t2_hooks.py](t2_hooks.py) | cases `r1` to `r7`, in the repository root where the capture hooks are configured, and in a fresh clone of it |
| [t3_marks.py](t3_marks.py) | in a throwaway clone, captures two messages with the kit's tool, then lists the resumed session and its forks |
| [check_cases.py](check_cases.py) | compares sent with listed for every case; writes [samples/cases.json](samples/cases.json) |
| [survey.py](survey.py) | tallies record kinds and the shape of every record typed `user`; writes [samples/survey.json](samples/survey.json) |
| [make_samples.py](make_samples.py) | writes one trimmed example of each record that matters to [samples/records.jsonl](samples/records.jsonl) |

Re-run with `python t1_shapes.py`, `python t2_hooks.py`, `python t3_marks.py`, then `python check_cases.py`, `python survey.py` and `python make_samples.py`, from this folder. The first two spend a little subscription quota (about 45 one-line turns in all) and take a case name to run one case. `t2_hooks.py` writes into the private record, as any session started here does. Full logs go to `raw/`, which isn't committed. The samples hold structure, this experiment's own test prompts and text written by Claude Code; no text from the record.

`check_cases.py` reports 19 of 24 cases as matching. The five that don't are findings 2, 3 and 4 below and the two `--no-session-persistence` runs, which leave no transcript at all.

## Result

### Where headless transcripts land, and whether they are complete

All of them go to `~/.claude/projects/<working directory, mangled>/<session-id>.jsonl`, the same place and the same line format as an interactive session's. Records carry `entrypoint: "sdk-cli"` where the desktop app's carry `claude-desktop`.

| How the session was run | Transcript | Complete? |
|---|---|---|
| `-p`, prompt as text on stdin (`s1`) | yes | yes |
| stream-json input, five turns in one process (`s2`) | yes | every turn, in order |
| `--session-id <uuid>` chosen by the caller (`s5a`) | yes, under that ID | yes |
| `--resume <id>`, twice, with stream-json and with text input (`s5b`, `s5e`) | the same file, appended to | yes: one copy of each turn, nothing repeated, no preamble record |
| `--resume <id> --fork-session`, with and without a chosen ID (`s5c`, `s5d`) | a new file | the parent's conversation records copied in, then the new turn |
| interrupted by control request, then another turn (`s6a`) | yes | yes, plus a marker record (finding 3) |
| process killed inside a tool call, then resumed (`s6b`, `s6c`) | yes | ends at the tool call; the resume appends normally |
| `/compact` sent as a turn (`s9`) | yes | compaction works headless; the earlier records stay in the file |
| `--no-session-persistence` (`s7`, `r6`) | **none** | nothing is written, though the run succeeds and hooks still fire |
| `--bare` (`s8`) | yes | the run fails on a subscription ("Not logged in": `--bare` only accepts an API key), and the failed turn is still written |

### Does the extractor list exactly what was sent?

For plain turns, yes: text or stream-json input, a message sent as a list of text blocks, a message containing a line of `---`, a bare "yes", turns after a resume, and turns sent while the agent was working all came back once each and in order. The exceptions:

- **A message that starts with `<` is not listed** (`s2`, turn 3: `<b>Turn 3</b> starts with...`). The extractor treats any text starting with `<` as written by Claude Code. Pasted HTML, XML or a quoted tag at the start of the owner's message makes the whole message disappear from `--list`, with no sign.
- **The interrupt marker is listed as a human message** (`s6a`): `[Request interrupted by user for tool use]`, or `[Request interrupted by user]`. Claude Code writes it as a `user` record with a list of one text block and no flag. It appears whenever a run is interrupted by control request; two of E-BRWF's transcripts have one.
- **The same words sent twice can be listed once** (`s10`): "yes" as its own turn, then "yes" again while the agent was inside a tool call. The second exists only as a queued record, and the extractor drops a queued message when a `user` record anywhere in the transcript has the same text. Sent 2, listed 1.

Every stdin turn in a headless session is written twice: a `queue-operation` `enqueue` record, then a `user` record. A turn sent while the agent is working gets no `user` record: it becomes an `attachment` record of type `queued_command` and a `queue-operation` `remove` with `reason: "absorbed_mid_turn"` (`s4`). The extractor reads the `enqueue` copy for those, which is what the kit's lesson on queued messages (L-0001) built, and it works headless.

### Records typed `user` that no person wrote

From the survey ([samples/survey.json](samples/survey.json)) and the cases. "Listed" means the extractor shows it as a human message.

| What | How it is recorded | Listed? |
|---|---|---|
| tool results | list of `tool_result` blocks | no |
| compaction summary | plain text, `isCompactSummary` and `isVisibleInTranscriptOnly` | no (L-0002 holds headless) |
| `/compact` as a turn | `<command-name>`, `<local-command-caveat>` (`isMeta`), `<local-command-stdout>` | no; the `/compact` the caller sent is listed from its queued copy, which is right |
| task notification (a background command finished) | text starting `<task-notification>`, `origin.kind: "task-notification"`, `promptSource: "system"`; also queued | no, but only because the text starts with `<` |
| subagent hand-back | plain text, `isMeta`, `origin.kind: "peer"`; queued as `<agent-message ...>` | no |
| reminder notes the desktop app adds | text starting `<system-reminder>`, or extra text blocks beside the owner's | no, by the `<` rule |
| interrupt marker | list of one text block, **no flag, no origin** | **yes** |
| a turn sent with `isSynthetic: true` (`s3`) | `isMeta`, `origin.kind: "unclassified"`, text prefixed `[MESSAGE FROM NON-USER SOURCE - NOT USER INPUT]` | **yes**, through its queued copy, which has the bare text and no mark |
| the brief a desktop session gets from the session that started it | plain text, no flag, **no origin** | **yes** when it doesn't happen to start with `<` (one of this project's experiment sessions shows its brief as message 1) |
| every turn a script or the hub writes to stdin | plain text, no flag, no origin, `promptSource: "sdk"` | **yes**: all 172 in the survey, none typed by a person |

Record kinds seen that the extractor doesn't know and doesn't need: `derived-from`, `session-owner`, `cost-state`, `tools-used`, `mode`, `last-prompt`, `atis-latch`, `api-request*`, `data-flow-records`, `system/stop_hook_summary`, `system/compact_boundary`, and `attachment` records of some twenty types. None is typed `user`. Two matter to capture: `attachment/queued_command` (a second place a mid-turn message is written) and `derived-from` (below).

Nothing the person wrote was found arriving in a record type the extractor doesn't read. The question dialog can't be used headless, so its record shape (L-ZT0N) doesn't arise.

### Resume and fork

- **A resume repeats nothing.** New records are appended to the same file under the same session ID. `--list` on a twice-resumed session shows each turn once (`s5a`, `r1` and `r2`), and a message captured before the resume keeps its `*`.
- **A fork repeats everything.** The fork's file holds copies of the parent's `user` and `assistant` records with the same `uuid` and `timestamp` and with `sessionId` rewritten to the fork's. `--list` on a fork shows the parent's messages again as the fork's own (`r3`: three inherited, one new).
- **The "already captured" mark covers that only when the words match.** `t3_marks.py` captured the parent's message 1 as typed and message 2 with a one-word redaction ([samples/marks.json](samples/marks.json)). In the parent both show `*`. In each fork message 1 shows `*` (matched by its words) and message 2 shows unmarked: an edited entry is matched by session and timestamp, and the fork has a different session ID. An agent following rule 1 ("every unmarked message needs an entry") in a fork would capture it a second time. A captured entry also records the session it was listed from, so a message captured from a fork names the fork, not the session where it was said.
- **A fork now names its parent.** Since Claude Code 2.1.332 the fork's file has a `derived-from` record: `{"sessions": [{"id": "<parent>", "via": "fork"}]}`. Compaction writes one with `via: "compact"`, and a session started by another desktop session one with `via: "launch"`. E-BRWF, on 2.1.290, found nothing in a fork naming its source. The kit doesn't read this record.
- A fork doesn't copy the parent's `queue-operation` records, so a parent message that was absorbed mid-turn is not listed in the fork. That is harmless: the parent's transcript has it.

### Do the capture hooks fire in headless runs?

Yes, in a session started in the repository root (`r1` to `r5`; hook events in [samples/cases.json](samples/cases.json)):

- **SessionStart** fires on a new session, a resume and a fork. It took 0.7 to 1.2 s here: it sweeps every transcript folder and commits the record.
- **Stop** fires after every turn, about 0.15 s. It copies the transcript; the record copy had the same number of lines as the live file after every case.
- **SessionEnd** fires when the process exits normally. It doesn't show in the event stream, even with `--include-hook-events`, but the record has its `session <id>` commit for each case.
- Each session reached `intent-kit/record/sessions/` with an author note and a commit. The author note names the person this clone is set up for.
- **A killed process fires neither Stop nor SessionEnd** (`r4`). After the kill the record had no copy at all: SessionStart ran before the transcript file existed and nothing ran after. The next session to start in the repository swept it up, complete (28 of 28 lines).
- **`--no-session-persistence`** (`r6`): the hooks fire, but there is no transcript, so nothing reaches the record, and a user-level hook that reads the transcript reported an error.
- **A session started anywhere else is not captured.** The experiments' scratch-directory sessions (about 120 of them) never reached the record: the hooks are this project's settings, and the kit only looks in the transcript folders of the main checkout, its worktrees, and folders its hooks have seen. `extract_human_messages.py <id> --list` answers `transcript not found` for them.
- A headless SessionStart overwrites `intent-kit/.state/current-session`. Commit trailers use `CLAUDE_CODE_SESSION_ID` first, so this only matters for a commit made outside any Claude session, which would be tagged with the last worker's ID.

**What the session-start message does to a headless agent.** When the hook has nothing to report it prints nothing and nothing is added: asked, the `r1` agent said it was given no hook message, only the project instructions. In a fresh clone (`r7`) the record isn't set up, the hook prints `intent-kit WARNING: this session is NOT being recorded: ... Tell the owner and run ...`, and the agent quoted it back as part of its context. It is stored as an `attachment` of type `hook_success`, not as a `user` record, so the extractor ignores it. The text addresses an agent with a person beside it. A hub worker has nobody to tell, and the hook's other messages ("ask the person what to call them", "the record holds possible secrets, tell the owner") assume the same. The Stop hook's secrets notice goes to `systemMessage`, which nobody reads in a headless run.

### Subagents, the worker's own prompts, and telling the hub's turns from the owner's

- **A subagent's transcript is not mistaken for the owner's words.** It is a separate file under `<session-id>/subagents/`. Every record in it has `isSidechain`, including the prompt the worker wrote for the subagent, and the extractor listed nothing from any of the 8 subagent files. The hand-back in the parent is `isMeta` with `origin.kind: "peer"`. The capture hook copies the subagent folder into the record with its parent.
- **The worker's own prompt is.** In a headless session the turn that starts the work is a plain `user` record, and the extractor lists it. All 172 such turns in the survey were written by a script, and each is listed as a human message with the session attributed to the clone's owner. In the hub those turns will be goal packets. The same happens today in the desktop app: a session started by another session lists its brief as message 1.

What was observed that would let a tool tell them apart (`s3`, `s11`; trimmed records in [samples/records.jsonl](samples/records.jsonl)):

| What the hub does on the stdin line | What the transcript keeps |
|---|---|
| nothing extra | no `origin`; `promptSource: "sdk"`, `turnOrigin: "sdk"` |
| adds `"origin": {"kind": "human"}` | `origin.kind: "human"` and `turnOrigin: "human"` on the `user` record. On a turn absorbed mid-work, the `queued_command` attachment keeps `origin` and gains `humanTurn: true`. This is what the desktop app writes for words the owner typed; its own notes have no origin |
| adds `"uuid": "<its own>"` | kept as the `user` record's `uuid`, or as `source_uuid` and `commandUuid` on a turn absorbed mid-work |
| adds `"isSynthetic": true` | `isMeta: true`, `origin.kind: "unclassified"`, `turnOrigin: "host_synthetic"`, and the agent sees the text prefixed `[MESSAGE FROM NON-USER SOURCE - NOT USER INPUT]` |
| adds `"isMeta": true`, `"promptSource"`, `"priority"` or a field of its own | dropped |

So three means exist, and they can be combined:

1. **Label the owner's words on the way in.** The hub sends an answer it is passing through with `origin: {"kind": "human"}` and its goal packets without. A tool then takes only `origin.kind == "human"`. This is the hub's claim, not proof, and the field is not in the documentation that was checked for E-BRWF; it could change.
2. **Keep a ledger by `uuid`.** The hub chooses the `uuid` of every turn it sends and records which were the owner's. This doesn't depend on an undocumented label, but the hub's database is meant to be losable (I-PKWE), so the ledger alone is not a durable record.
3. **Mark the hub's own text.** A goal packet that starts with a fixed tag (`<goal-packet>`, say) is skipped today by both the `user` record and its queued copy, and `not_human_prefixes` in the kit's config takes other prefixes. This is the only one that works with the kit as installed, and it rests on the shape of the text.

`isSynthetic` is not a fourth: the queued copy is unmarked, so the extractor still lists the turn, and it changes what the agent is told about the message. Whether that prefix makes a worker give a goal packet less weight wasn't tested.

A simpler separation is available from the design itself: if the owner only ever talks in dialogue sessions and workers only ever get goal packets and passed-through answers, then in a worker session everything is the hub's except the turns the hub labeled.

## Findings for the owner

Things the kit's tools get wrong on headless transcripts, or would need for the hub. None was changed here.

**Wrong today**

1. **Every stdin turn is listed as a human message and attributed to the clone's owner**, whoever wrote it. Scripts wrote all 172 headless turns in the survey. For the hub this is the main gap: the extractor needs a way to list only the owner's words (see the three means above).
2. **A message starting with `<` is silently dropped.** The check is on the first character of the text. It errs toward "nothing to look at", which L-0004 says a completeness check never should.
3. **`[Request interrupted by user]` and `[Request interrupted by user for tool use]` are listed as human messages.** The hub interrupts by control request, so its transcripts will have them.
4. **A message sent while the agent is working is dropped when a `user` record anywhere in the transcript has the same text.** The second "yes" is lost. The queued copy and the `user` record of one message could be paired by `uuid` (`commandUuid`, `source_uuid`) or by time instead of by text.
5. **A turn sent as synthetic is listed anyway**, through its queued copy. The same goes for any `enqueue` record: the extractor trusts all of them as typed by a person unless the text starts with `<`.
6. **In a fork, an inherited message shows as uncaptured when its entry was edited or redacted**, and a capture made from a fork cites the fork as the session. The inherited records keep their `uuid` and `timestamp`, and `derived-from` names the parent, so a tool could mark or hide them. The hub forks sessions as a matter of course (E-BRWF, point 7).
7. **The desktop app's session-to-session brief is listed as message 1** of the session it starts when it doesn't begin with `<`. It has no `origin`, where the owner's typed messages have `origin.kind: "human"`.

**Needed for the hub**

8. **A killed worker isn't in the record until some later session starts in the repository.** The hub ends processes by killing them (E-BRWF, point 2). It would need to run `capture_session.py --all --commit` itself after a kill, or copy on its own schedule.
9. **Workers started outside the repository and its worktrees are never captured**, and the hooks don't run there. A worker in a VM writes its transcript on the VM. Capture for those has to be the hub's job, or the record has to be reachable from where the worker runs.
10. **`--no-session-persistence` must never be used for a session that carries the owner's words**: there is nothing to capture from.
11. **The hooks' messages assume a person is present.** "Tell the owner", "ask the person what to call them" and the secrets reminder reach a headless worker's context as instructions it can't follow, or go to a `systemMessage` nobody sees. The hub would need to catch these conditions itself (it sees `hook_response` events with the text) and put them in the owner's inbox.
12. **Every worker start runs a full sweep and a record commit** (about a second, more as transcripts accumulate), and every start, resume and fork does it again. Many workers starting together will contend for the record's git index; the hook retries on the lock and gives up after 20 tries, leaving the copy for the next commit.
13. **A session's author is the person the clone is set up for.** That is right for the owner's dialogue session and misleading for a worker session whose turns the hub wrote.

## What it changed

Founding design 3 holds: the owner's words can be extracted verbatim from headless transcripts with provenance, and the lesson on compaction summaries (L-0002) and the one on queued messages (L-0001) both hold in headless runs. No intent changes.

What it adds for the design:

1. **The hub has to say which turns are the owner's.** Section 3's "extracted from transcripts by a tool" assumes a `user` turn is the person's. In the hub most `user` turns are goal packets. The hub can label the owner's with `origin: {"kind": "human"}` and choose each turn's `uuid`; the extractor then needs to honor that, which is a change to the kit or a hub-side extractor. This bears on 4.6 (how a worker runs) and on the open question of who holds work (a worker session is not the owner's session).
2. **Capture owner words at the hub, not only from worker transcripts.** The hub has the owner's exact words before it sends them. Taking them there avoids findings 1 to 6 for answers passed to workers, and leaves the transcript as the proof of what the agent was told.
3. **Forks need a dedupe rule**, by record `uuid` or through `derived-from`, before the hub forks parked sessions routinely (4.7).
4. **The hub owns record-keeping for its workers**: copy after a kill, copy from other directories and machines, and surface the hooks' warnings to the owner.

### Not tested

Automatic compaction of a long headless session (only `/compact`); whether a fork copies the parent's `queued_command` attachments; `--continue`; a worker in a git worktree or in a VM; many sessions starting at once against the record; `--forward-subagent-text`; whether the `isSynthetic` prefix changes how a worker treats a goal packet; whether `origin` on the stdin line is a supported part of the stream-json input format.
