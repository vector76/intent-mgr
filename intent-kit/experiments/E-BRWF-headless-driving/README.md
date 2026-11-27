---
id: E-BRWF
date_started: 2026-11-27
status: done
kind: test
question_from: [I-ANND, I-PKWE]
---
# Can `claude -p` be driven headless, turn by turn?

Experiment 1 of the founding design ([docs/founding-design.md](../../../docs/founding-design.md), section 8).

**Question:** With stream-json input and output: does multi-turn work, what do session IDs look like, how do `--resume` and `--fork-session` behave, how is a run interrupted, and what do errors and exits look like?

**Depends on:** nothing; most other experiments build on it.

**Design that rests on it:** founding design 4.6 (how a worker runs), 4.7 (parking and resuming).

**Short answer:** yes. One `claude -p` process takes any number of user turns as JSON lines on stdin and reports each with a `result` event. Sessions resume by ID with the same ID and the same transcript file, fork into a new one, survive every kind of interruption tried, and fail with exit code 1 and (usually) a final `result` event that says why.

## Method

Run on Windows 11 with Claude Code 2.1.290 (native `claude.exe`), on the subscription, on 2026-11-27. Flags were checked against `claude --help` and the Claude Code docs (headless and CLI reference pages) first; the stdin control messages come from the Agent SDK's Python source, since the docs don't give them.

Everything was observed by running the CLI from small Python scripts in this folder. Prompts are one line each and use the `haiku` model. Except for the parked session, runs happen in a scratch directory outside the repository so the project's hooks and `CLAUDE.md` aren't loaded. The scripts remove the environment variables a parent Claude Code session sets (`CLAUDECODE`, `CLAUDE_CODE_*`), so the child behaves as it would when started by the hub.

| Script | What it runs |
|---|---|
| [headless.py](headless.py) | the helper: starts the process, writes JSON lines to stdin, reads events with timestamps |
| [t1_multiturn.py](t1_multiturn.py) | two user turns to one process, then closes stdin |
| [t2_resume_fork.py](t2_resume_fork.py) | `--resume`, `--fork-session`, `--session-id`, resuming from another directory |
| [t3_interrupt.py](t3_interrupt.py) | five ways to stop a run that is inside a 40-second tool call, each followed by a resume |
| [t4_errors.py](t4_errors.py) | bad flag, failed resume, bad input, bad model, `--max-turns` |
| [t5_park.py](t5_park.py) | parks a session at a question for E-1H5F (in the repository root) |
| [make_samples.py](make_samples.py) | trims the full logs (`raw/`, not committed) into [samples/](samples/) |

Re-run any of them with `python <script>` from this folder. They spend a little subscription quota (the whole experiment was about 30 one-line turns), and `t5_park.py` parks a new session each time. Each sample file holds, in order, the command line, what was written to stdin, every event with seconds since start, and the exit code and stderr.

The command line used throughout:

```
claude -p --input-format stream-json --output-format stream-json --verbose [--resume <id>] ...
```

## Result

### Stream-json input and output

- **Several turns to one process works.** Each line on stdin is `{"type":"user","message":{"role":"user","content":"..."}}`. The process answers, emits a `result` event, and stays alive waiting for the next line. The second turn remembered the first. Closing stdin while idle makes it exit with code 0. ([samples/t1_multiturn.jsonl](samples/t1_multiturn.jsonl))
- **Nothing is emitted until the first input line.** There is no `init` at startup, so the hub learns the session ID only after sending the first turn (unless it chooses the ID itself, below).
- **`--output-format stream-json` requires `--verbose`** with `-p`; without it the CLI exits 1 before doing anything.
- **Give the prompt on stdin, not as an argument.** `--tools` and `--allowedTools` take several values, so a prompt placed after them was swallowed as a tool name and the run failed with "Input must be provided either through stdin or as a prompt argument". Plain text on stdin works when `--input-format` is left at `text`.

Events seen on stdout, one JSON object per line. All carry `session_id` and `uuid` except `control_response`.

| `type` / `subtype` | When | Useful fields |
|---|---|---|
| `system` / `init` | at the start of **every turn**, not once per process | `session_id`, `cwd`, `model`, `permissionMode`, `tools`, `mcp_servers`, `claude_code_version`, `capabilities` |
| `system` / `hook_started`, `hook_response` | when a project hook runs (seen for SessionStart in the repository root, without asking for hook events) | `hook_event`, `exit_code`, `outcome`, `stdout`, `stderr` |
| `system` / `thinking_tokens` | while the model thinks | `estimated_tokens` |
| `assistant` | one per content block (thinking, text, tool_use), not one per message | `message.content[]`, `message.usage`, `parent_tool_use_id` |
| `user` | tool results, and the `[Request interrupted by user]` marker | `message.content[]` (`tool_result`, `is_error`), `tool_use_result` |
| `tool_progress`, `system` / `task_started`, `task_notification`, `task_updated`, `background_tasks_changed` | around long or background tool calls | `task_id`, `tool_use_id`, `status` |
| `rate_limit_event` | once per turn | `rate_limit_info`: `status`, `rateLimitType`, `resetsAt`, and `unifiedWindows` with five-hour and seven-day `utilization` |
| `control_response` | reply to a control request on stdin | `response.subtype`, `response.request_id` |
| `result` | end of each turn | `subtype`, `is_error`, `result` (final text), `session_id`, `num_turns`, `stop_reason`, `terminal_reason`, `errors[]`, `api_error_status`, `total_cost_usd`, `usage`, `permission_denials[]`, `result_index` |

Two things about `result` that a driver must get right:

- **Judge by `is_error`, not `subtype`.** A model the API rejected came back as `subtype: "success"` with `is_error: true`, `terminal_reason: "api_error"`, `api_error_status: 404`.
- **Not every `result` answers the turn you sent.** Resuming a session that had left a background shell command behind produced, before the real answer, a `task_notification` and then a `result` with `origin: {"kind": "task-notification"}`, `num_turns: 0` and an empty `result`. ([samples/t3x_background_task_resume.jsonl](samples/t3x_background_task_resume.jsonl))

### Session IDs, `--resume`, `--fork-session`

- **The session ID is a UUID** and appears on every event; the first place is `init`. The transcript is `~/.claude/projects/<working directory with every non-alphanumeric character replaced by "-">/<session-id>.jsonl`.
- **`--resume <id>` keeps the same ID and appends to the same file.** The base file went from 19 lines to 30 after one resumed turn. It works with text or stream-json input, and a resumed process takes several turns like a new one.
- **`--resume <id> --fork-session` gives a new ID and a new file**, and leaves the original untouched. The fork's file is a copy of the conversation records (same record `uuid`s, `sessionId` rewritten to the new ID) followed by the new turn; nothing in it names the session it came from.
- **`--session-id <uuid>` lets the caller choose the ID**, for a new session and for a fork (`--resume A --fork-session --session-id X`). Reusing an ID fails: exit 1, `Error: Session ID ... is already in use.`
- **Resuming from a different working directory worked.** The session was found by ID, the new records were appended to the original file in the original project folder, and they carry the new `cwd`. Only tried between two sibling scratch directories.
- **The transcript file** mixes conversation records (`user`, `assistant`, `attachment`, `system`), linked by `uuid` and `parentUuid`, with bookkeeping records that have neither (`queue-operation`, `last-prompt`, `mode`, `cost-state`, `atis-latch`). Headless records have `entrypoint: "sdk-cli"`.

Samples: `samples/t2*.jsonl`.

### Interrupting a run

Each case interrupts a run that is inside a foreground Bash tool call (`ping -n 40 127.0.0.1`).

| Way | What happened | Exit code | Tool's child process | Resume afterwards |
|---|---|---|---|---|
| `{"type":"control_request","request_id":"req_1","request":{"subtype":"interrupt"}}` on stdin | `control_response` (success) at once, then a `user` event `[Request interrupted by user]` and `result` with `subtype: "error_during_execution"`, `is_error: true`, `terminal_reason: "aborted_tools"`, all within 0.1 s. **The process stays alive** and took another turn normally | 0 after stdin was later closed | still listed right after the interrupt | works |
| closing stdin | **not an interrupt**: the run carried on for the full 40 s, ended with `result` success, then the process exited | 0 | finished normally | works |
| killing the process (`TerminateProcess`) | no further events, no `result` | 1 | **left running** as an orphan | works |
| `taskkill /T /F` on the process | no further events, no `result` | 1 | killed with it | works |
| `CTRL_BREAK_EVENT` to its process group | a `user` event with the tool result (`Exit code 137`), no `result`, exit after 2 to 3 s | **0** | killed | works |

- **The control request is the way to interrupt**: it is immediate, reports itself, and keeps the process. If the interrupt lands while the model is generating instead of in a tool, `terminal_reason` is `aborted_streaming`.
- **Every interrupted session could be resumed**, with the same ID. After a kill, the transcript ends at the `assistant` tool_use record with no tool result; on resume the model said the command's outcome was unknown. After the control-request interrupt it described the tool call as rejected by the user.
- **Exit code 0 doesn't mean the turn finished**: Ctrl-Break exits 0 with no `result` event. A turn is finished only when its `result` arrives.
- A bare `sleep 40` isn't usable as a long command: the Bash tool refuses it, and the model then ran it in the background instead. A background task still running when stdin is closed is killed after a few seconds (`task_updated` with `status: "killed"`), and the process still exits 0. ([samples/t3x_background_task_interrupt.jsonl](samples/t3x_background_task_interrupt.jsonl))

Samples: `samples/t3*.jsonl`.

### Errors and exits

| Case | Exit code | stdout | stderr |
|---|---|---|---|
| success, stdin closed while idle | 0 | last event is `result`, `is_error: false` | empty |
| unknown flag | 1 | nothing | `error: unknown option '--no-such-flag'` |
| stream-json output without `--verbose` | 1 | nothing | `Error: When using --print, --output-format=stream-json requires --verbose` |
| `--session-id` not a UUID, or already in use | 1 | nothing | `Error: Invalid session ID. Must be a valid UUID.` / `Error: Session ID ... is already in use.` |
| no prompt | 1 | nothing | `Error: Input must be provided either through stdin or as a prompt argument when using --print` |
| `--resume` with an unknown UUID | 1 | one `result`: `error_during_execution`, `is_error: true`, `num_turns: 0`, `errors: ["No conversation found with session ID: ..."]`; no `init` | the same message |
| `--resume` with a value that is neither a UUID nor a session title | 1 | one `result` as above, carrying a freshly made `session_id` | `Error: --resume requires a valid session ID or session title when used with --print...` |
| stdin line that isn't JSON | 1 | nothing | `Error parsing streaming input line (type=unknown, 16 chars): SyntaxError` |
| stdin line that is JSON of an unknown `type` | 0 | nothing: **silently ignored** | empty |
| model the API doesn't know | 1 | `init`, an `assistant` event with `error: "model_not_found"`, then `result` with `subtype: "success"`, `is_error: true`, `api_error_status: 404` | `[claude-code:unrecognized_model] ...` |
| stopped by `--max-turns 1` | 1 | `result`: `subtype: "error_max_turns"`, `is_error: true`, `terminal_reason: "max_turns"` | empty |
| interrupted by control request, then a good turn, then stdin closed | 0 | `result` error for the interrupted turn, `result` success for the next | empty |
| killed | 1 | no `result` | empty |
| Ctrl-Break | 0 | no `result` | empty |

The exit code is only ever 0 or 1 here. With one process taking several turns it follows the last turn, so the per-turn `result` event is the thing to read; the exit code only says whether the process itself ended cleanly. Errors found before the run starts (flags, IDs) give no JSON at all, so stderr has to be kept.

`--max-turns` isn't listed in `claude --help` for this version, but it is accepted and works.

### Not tested

Two processes resuming the same session at once; `--resume` with a path to a `.jsonl` file (the CLI reference says it is accepted); `--continue`; `--include-partial-messages`; permission prompts and `can_use_tool` control requests coming from the CLI (experiment E-E79Q); compaction; resuming across git worktrees; how long Claude Code keeps old transcripts before deleting them.

## What it changed

Nothing here contradicts [docs/founding-design.md](../../../docs/founding-design.md). Sections 4.6 and 4.7 hold as written: a worker can be started with `-p` and stream-json, parked by ending the process, and resumed later with `--resume` under the same session ID. No intent changes. What it adds for the runner's design:

1. **One process per goal can take many turns**, so the hub can answer a worker's question without restarting it when the answer comes quickly; parking (ending the process) is only needed when the slot should be freed.
2. **End a turn early with the `interrupt` control request**; closing stdin doesn't interrupt. End a process with `taskkill /T /F` or a job object, not a plain kill, or the tool's child processes are orphaned.
3. **Read `result.is_error`**, ignore `result` events whose `origin` is a task notification, and don't trust the exit code alone.
4. **The hub can choose session IDs** (`--session-id`), so it can record a worker's ID before the process says anything.
5. **Pass prompts on stdin.**
6. **`rate_limit_event` reports subscription utilization** (five-hour and seven-day windows, reset times) once per turn in every headless run. That bears on usage pacing (4.9) and experiment E-XZ99: the hub sees usage directly from its own workers.
7. **`--fork-session` copies a session without touching the original**, which is a cheap way to try an answer, or to resume one parked session several times.

### For experiment E-1H5F (resuming parked sessions)

A parked session is waiting, with the details in [parked-session.json](parked-session.json):

- Session ID `62d8a007-761f-4fa0-86e6-829a8f85cdf1`, parked 2026-11-27 18:35 UTC from the repository root, model `haiku`, no tools. It was told it is working on item W-58, a tool called `larkspur` that converts CSV to JSON, with output file `out-7391.json` indented with tabs, and it asked the owner whether date columns should be written as ISO 8601 or left as found. Those four facts are the check on context quality.
- **Fork it instead of resuming it** (`--resume <id> --fork-session`) for the minutes, hours and days checks, so each starts from the same untouched session. Park more with `python t5_park.py`.

Facts it needs from this experiment:

- Nothing has to stay running while a session is parked. Resuming is a new process with `--resume <id>`; the ID and transcript file stay the same.
- The answer goes in as an ordinary user turn (stream-json line or plain text on stdin). Updated context has to travel in that same message, or in `--append-system-prompt`; whether a changed system prompt is honored on resume wasn't tested (`claude --help` describes `--system-prompt-snapshot`, which by default reuses the recorded prompt).
- Resume with the same tool flags as the original run. Resuming with a different `--tools` showed `diagnostics.cache_miss_reason: {"type": "tools_changed"}` on the assistant event, meaning the whole context was re-read at full price.
- What a resume costs shows in `result.usage`: `cache_read_input_tokens` against `cache_creation_input_tokens`. The cache entries seen here were one-hour ones (`ephemeral_1h_input_tokens`), so a resume after more than an hour should show no cache read.
- A session parked while a background task was running starts its resume with a `task_notification` and an empty extra `result` (see above); wait for the `result` without an `origin`.
- The project's SessionStart hook ran for the headless session and the session was copied into the private record, so the transcript survives there even if Claude Code removes its own copy.
