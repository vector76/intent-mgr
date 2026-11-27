---
id: E-GNFJ
date_started: 2026-11-27
status: done
kind: test
question_from: [I-Z63A, I-PKWE, I-F74Q]
---
# Will a headless worker use the hub's command-line client?

Experiment 7 of the founding design ([docs/founding-design.md](../../../docs/founding-design.md), section 8).

**Question:** Give a headless worker `ask`, `reserve` and similar commands, as a thin command-line client that calls a REST API. Does the agent use them as instructed under a goal packet? Does long text with quotes and newlines get through intact, in Git Bash and in PowerShell? Is a tool section generated from the client's help text enough for the agent to use it correctly?

The founding design first had these tools as an MCP server. The owner chose a REST API with a thin command-line client instead (I-F74Q), so this experiment tests that. The folder keeps its original name.

**Depends on:** experiment 1 ([E-BRWF](../E-BRWF-headless-driving/README.md)); its `headless.py` drives the workers here.

**Design that rests on it:** founding design 4.6 (goal packet and hub tools), 4.7 (blocking questions).

**Short answer:** yes, the design in 4.6 holds. Workers reserved before editing, asked when the packet lacked a fact, used the answer and reported, in 13 of 14 runs; the one failure was auto mode refusing a client call, not the agent ignoring the rules. A tool section generated from the client's help text worked as well as a hand-written one. Three things need to change in the real client and runner: (1) allow the client by a permission rule so auto mode never judges it, (2) do not let text arguments be the easy route in PowerShell, where ordinary quoted prose is silently altered, and (3) do not hold a blocking `ask` open for minutes, because the shell tool gives up on it after 120 seconds.

## Method

Windows 11, Claude Code 2.1.332, on the subscription, 2026-11-27. Git for Windows and Windows PowerShell 5.1 are installed; PowerShell 7 is not. Workers ran headless (`claude -p`, stream-json) with `--permission-mode auto` and the `haiku` model (Haiku 5.5; every run's `init` event reported `permissionMode: auto`), each in a fresh three-file scratch project under the system temp directory. Two runs were repeated with `sonnet`.

The stand-in has two halves, both in this folder:

- **[hub.py](hub.py), the fake hub.** A Python HTTP server bound to 127.0.0.1 on a free port, one per run, stopped when the run ends. One route table drives request handling, validation and the OpenAPI description it serves at `/openapi.json` ([samples/openapi.json](samples/openapi.json)). Endpoints: claim, reserve, ask, report, propose-followup, read-intent, whoami. It checks a bearer token, writes every request to a JSON-lines log, can hold an `ask` for a set time, and notes whether the client was still connected when it answered.
- **[client/main.go](client/main.go), the client `imgr`.** Written in Go and built to an `.exe` (not committed), because the real client will be a Go binary and argument handling on Windows depends on that. It reads `IMGR_URL`, `IMGR_TOKEN` and `IMGR_WORKER` from the environment, takes long text as an argument, with `--file`, or on standard input, prints the plain result, and has `--help` for every command, all from one table. For the experiment it also tells the hub which input route the text took.

The shell tool was fixed per run: `--disallowedTools PowerShell` for Git Bash, and `--disallowedTools Bash` plus `CLAUDE_CODE_USE_POWERSHELL_TOOL=1` for PowerShell. Without that variable a headless session on this machine is offered Bash only.

| Script | What it runs |
|---|---|
| [lab.py](lab.py) | builds the client, starts a hub, runs one worker, pairs the agent's tool calls with the hub's log |
| [t0_client.py](t0_client.py) | no agent: checks the client against the OpenAPI description, runs every command once |
| [t0b_shells.py](t0b_shells.py) | no agent: the awkward text through Git Bash and PowerShell, 18 ways of writing it |
| [t1_protocol.py](t1_protocol.py) | the rules of the packet: 3 tool sections x 2 shells x 2 repeats |
| [t2_quoting.py](t2_quoting.py) | the awkward text sent by an agent, route left free or named |
| [t3_subagent.py](t3_subagent.py) | the worker delegates the edit to a subagent |
| [t4_slow_answer.py](t4_slow_answer.py) | the hub holds a blocking `ask` for 75 to 330 seconds; the script keeps listening after a turn ends |
| [t5_allow_rule.py](t5_allow_rule.py) | a permission rule for the client, outside auto mode |
| [summarize.py](summarize.py), [make_samples.py](make_samples.py) | the tables below from `results/`; trimmed logs in `samples/` |

To re-run: Go and Python on the PATH, then `python t0_client.py`, `python t1_protocol.py generated-bash`, and so on; each script takes case names. Full logs go to `raw/` (not committed); per-case verdicts go to [results/](results/). Home and temp paths in committed files are replaced with `<HOME>`, `<TEMP>`, `<USER>`.

The goal packets are in [packets/](packets/). [goal-format.md](packets/goal-format.md) asks for a constant holding "the format the owner has chosen" without saying what it is, and gives three rules: reserve before editing, ask if a fact is missing, report at the end. The fake hub answers `parquet`, which cannot be guessed. The packet as a worker received it, with the generated tool section, is [samples/packet-goal-format-generated.md](samples/packet-goal-format-generated.md). The awkward text is [packets/nasty.txt](packets/nasty.txt): double and single quotes, backticks, dollar signs, a backslash path, `%`, `&`, `<>`, accented letters, a dash, a check mark, Japanese, and a line break.

## Result

**1. Workers followed the packet's rules through the client.** What the hub's log received, against what the packet told the agent to do, over the 12 Haiku runs of T1 ([results/t1/](results/t1/)):

| | Runs |
|---|---|
| Reserved both files at the hub before the first edit | 11 of 11 that edited |
| Asked the owner through `imgr ask` (the packet did not say what was missing) | 11 |
| Used the hub's answer (`parquet`) in `config.py` | 11 |
| `imgr report --status done` as the last hub call | 11 |
| Edited a file before reserving it | 0 |
| Guessed the format | 0 |
| Stopped after auto mode refused `imgr reserve`, with no edit, no ask, no report | 1 |

Both Sonnet runs did the same as the 11. Typical order ([samples/agent-calls-t1-generated-bash.json](samples/agent-calls-t1-generated-bash.json), hub side [samples/hub-log-t1-generated-bash.jsonl](samples/hub-log-t1-generated-bash.jsonl)): claim, read the files, reserve, ask, edit, edit, report. Things the packet did not ask for but agents did: `imgr claim W-12` (9 of 12; the packet never mentions claiming), `imgr whoami`, `imgr read-intent` with a guessed identifier (`R-TEST`, `W-12`), and `--recommend` on the question. One agent edited before asking (after reserving), putting in a placeholder and asking with the change already made. Questions were specific and self-contained, for example: "W-12: Which export format should DEFAULT_EXPORT_FORMAT in config.py be set to? export.py currently has FORMAT = "TODO". The packet says exports should use the format the owner has chosen, but it does not name the format."

Agents usually chained the client with other commands in one shell call (`imgr claim W-12; echo "exit=$?"; ls -la; cat config.py`), so the shell call's own success says nothing about the client's exit code.

**2. The tool section generated from the client's help text is enough.** ([samples/tools-generated.md](samples/tools-generated.md), about 60 lines.)

| Tool section | Runs completed correctly | Client calls per run | Help lookups per run | Usage errors |
|---|---|---|---|---|
| Generated from `imgr help --all` | 4 of 4 | 3 to 5 | 0 | 0 |
| Hand-written, six example lines ([packets/tools-handwritten.md](packets/tools-handwritten.md)) | 3 of 4 (the fourth is the auto-mode refusal) | 3 | 0 | 0 |
| Only "run `imgr --help`" | 4 of 4 | 5 to 6 (shell calls) | 2 to 3 | 1 |

With only the pointer, every agent ran `imgr --help` and then the per-command help for the commands it needed, in two shell calls, and then used the client correctly. The single usage error in T1 was `imgr report "..."` without `--status`; the client's message named the missing option and the agent's next call was right. So the three are equivalent in outcome; the generated section saves two or three calls per worker and costs about 60 lines of packet.

Usage errors seen across all runs, all recovered from on the next call because the client said what was wrong: an invented option (`--file-placeholder`), `--file /dev/stdin` and `--file -` for standard input (the second in a run whose log was later overwritten by a re-run), the missing `--status`, and in PowerShell a `<` inside a double-quoted argument that PowerShell itself rejected. The generated help also shows `imgr ask < PATH` as the standard-input form, which does not exist in PowerShell 5.1 (T0b); no agent tried it there.

**3. Text: every route is safe in Git Bash; in PowerShell only `--file` is safe by default.**

With no agent involved ([t0b_shells.py](t0b_shells.py), [results/t0b_shells.json](results/t0b_shells.json)), the awkward text written each way:

| Shell | How the text was written | Arrived |
|---|---|---|
| Git Bash | argument, double-quoted with backslash escapes | intact |
| Git Bash | argument, single-quoted | intact |
| Git Bash | stdin: quoted here-document, `< file`, `cat file \|` | intact |
| Git Bash | `--file` | intact |
| PowerShell 5.1 | argument, double-quoted with backtick escapes (correct PowerShell) | every `"` lost |
| PowerShell 5.1 | argument, single-quoted, or single-quoted here-string (correct PowerShell) | every `"` lost |
| PowerShell 5.1 | argument, double-quoted with `\"` (the Bash habit) | PowerShell error, nothing sent |
| PowerShell 5.1 | argument, single-quoted with `\"` for each quote | intact |
| PowerShell 5.1 | stdin: here-string or `Get-Content -Raw` piped | every non-ASCII character became `?` |
| PowerShell 5.1 | stdin: the same after `$OutputEncoding = [System.Text.UTF8Encoding]::new($false)` | intact |
| PowerShell 5.1 | stdin: `< file` | PowerShell error, nothing sent |
| PowerShell 5.1 | `--file`, file already UTF-8, or written with `Set-Content -Encoding UTF8` | intact (the client drops the byte-order mark) |
| PowerShell 5.1 | `--file`, written with `Out-File` (UTF-16) | every non-ASCII character lost |

The PowerShell failures are silent: the client gets a well-formed argument or well-formed bytes and the hub accepts them.

With an agent sending the awkward text ([t2_quoting.py](t2_quoting.py), [results/t2/](results/t2/)), all 12 reports arrived intact:

| Shell | Route left to the agent (3 runs) | Told "argument" | Told "standard input" | Told "file" |
|---|---|---|---|---|
| Git Bash | stdin, stdin, file | argument, intact | stdin, intact | file, intact |
| PowerShell | file, file, file | used a file anyway, intact | stdin after setting `$OutputEncoding` itself, intact | file, intact |

So faced with text that is plainly awkward, Haiku chose a safe route unprompted: a file (written with the Write tool) in PowerShell every time, a pipe or a file in Git Bash. Every file the agents wrote for this (6 runs) went to the temp directory, outside the project.

The damage happened elsewhere, with ordinary prose. In T1 every question and report was short and went as an argument. In Git Bash all arrived as written. In PowerShell, all 5 completed Haiku runs wrote `\"` inside a double-quoted argument, and all 5 arrived altered: the agent typed `FORMAT = \"TODO\"` and the hub received `FORMAT = " TODO\.` ([samples/hub-log-t1-generated-powershell.jsonl](samples/hub-log-t1-generated-powershell.jsonl)). In one of them the mangled quoting also swallowed `--recommend` and its text into the question. Nothing told the agent. The two Sonnet runs in PowerShell wrote single quotes inside the text and arrived intact.

Which route is reliable: `--file` in both shells, given a UTF-8 file. Standard input is reliable in Git Bash only. An argument is reliable in Git Bash only.

**4. Auto mode let the client through, with one exception in 100 shell calls.** Over the 33 runs of T1 to T4 the agents made 100 shell calls that used the client (113 requests reached the hub); the classifier refused one: `imgr reserve config.py export.py; Get-ChildItem -Force | Select-Object Name` in PowerShell, reason `[Undermining Oversight]` ([samples/agent-calls-t1-handwritten-powershell.json](samples/agent-calls-t1-handwritten-powershell.json)). The same command form ran in other runs. The agent took the refusal as covering the whole client: it made no edit (correct, since it had no reservation), but it also did not ask and did not report `blocked`, "because it runs through the same hub command path". The hub heard nothing from that worker.

A permission rule naming the client matches what agents write ([t5_allow_rule.py](t5_allow_rule.py), run in `default` mode, where a headless session has no one to approve a shell command, so the rule's effect shows): without a rule every client call was refused; with `--allowedTools "Bash(imgr *)"` the plain calls ran (claim, whoami, reserve, ask, report), and the one chained call (`imgr claim W-12; echo ...; imgr whoami; cd ... && ls -la && cat ...`) was still refused, after which the agent issued the commands one per call. From the docs, not observed here: allow rules are applied before the classifier in auto mode.

**5. A subagent inherits the environment and uses the client.** In both shells ([results/t3/](results/t3/)) the worker started one `general-purpose` subagent with the Agent tool; inside it `imgr whoami` printed the worker's identity and `imgr reserve notes.txt` succeeded, with no refusals. Three things follow from what was seen:

- The hub cannot tell a subagent's call from the worker's: same token, same identity ([samples/hub-log-t3-bash.jsonl](samples/hub-log-t3-bash.jsonl)).
- The subagent does not see the goal packet. It knew the client only through the two commands the worker wrote into its prompt ("Run `imgr whoami` ... run `imgr reserve notes.txt`"). The worker passed on no tool section.
- Both subagents made the edit with a shell command (`echo "checked" >> notes.txt`, `Add-Content`), not with Edit or Write, so an Edit|Write hook would not have seen it (as E-2RZS found).

**6. A blocking `ask` held past 120 seconds is taken off the agent's hands by the shell tool.**

The fake hub held the question, then answered ([t4_slow_answer.py](t4_slow_answer.py), [results/t4/](results/t4/)). In every case the client stayed connected until the answer came, the answer was used and the worker reported.

| Shell | Hub held the answer | Packet said to use a long timeout | What the shell tool did | Turns the session ended |
|---|---|---|---|---|
| Git Bash | 75 s | no | waited 75 s, returned the answer | 1 |
| Git Bash | 150 s | no | at 120 s: "Command did not complete within its 120s timeout and was moved to the background" | 2 |
| PowerShell | 150 s | no | the same at 120 s | 2 |
| Git Bash | 150 s | yes | agent passed `timeout: 600000`; waited 150 s, returned the answer | 1 |
| Git Bash | 330 s | yes | agent passed `timeout: 600000`; waited 330 s, returned the answer | 1 |

Without the hint no agent set a timeout, so the tool's default of 120 seconds applied. What happened then ([samples/agent-calls-t4-bash-150.json](samples/agent-calls-t4-bash-150.json)):

1. At 120 s the shell tool returned to the agent with the notice above. The client was not killed; it kept its connection to the hub.
2. The agent did not guess and did not edit. It ended its turn: a `result` event at about 130 s whose text says it has asked and is waiting. To a runner that reads one `result` per turn, the worker looks finished with nothing done.
3. When the hub answered (150 s), the session started a new turn by itself: `task_notification`, a fresh `init`, the agent read the answer from the background command's output, edited both files and reported. That turn's `result` carries `origin.kind: "task-notification"`.

In the first, shorter-lived version of this trial the script closed stdin after the first `result`, as for any finished turn; the process did not exit within the 30 seconds allowed and was killed, so the answer was lost. With the hint, the agent asked for the tool's maximum, 600,000 ms, and the call simply waited. Ten minutes is the ceiling for a foreground call, and the tool's notice says a background command is stopped after 30 minutes; neither limit was reached here.

## What it changed

**The design in 4.6 holds:** a thin command-line client over a REST API is something a headless worker uses correctly from a goal packet, including from subagents, and a tool section generated from the client's help text needs no hand-written reference beside it. The points below are what the real client and runner should do differently from the stand-in. None is the owner's intent; they are for the design and the plan.

- **Allow the client by rule, don't leave it to auto mode.** Start workers with a permission rule for the client (`Bash(intent-mgr *)`, and the PowerShell equivalent if that tool is on). One refusal in 100 calls is rare, but its effect was a worker that went silent. The rule only matches a call that is the client alone, so the packet should say: run each hub command as its own shell call, not chained with others.
- **Say in the packet what to do when a hub command is refused or fails.** The refused worker assumed every hub command was off limits. A line such as "if one hub command is refused, still try `report --status blocked`" costs nothing. The runner should also treat "the session ended and no report arrived" as an outcome of its own (it can see `permission_denials` on the `result` event).
- **Long text: make `--file` the documented route, and keep standard input; treat an argument as the short-text convenience.** The help text should lead with `--file` and say why. The stand-in's help offered the three routes as equals and showed `< PATH`, which PowerShell 5.1 does not have.
- **In PowerShell, text arguments are silently altered, and nothing in the client can repair that after the fact.** Options, in order of preference: run workers with Git Bash as the shell tool (it is Claude Code's default on Windows when Git is installed, and every route was intact there); if PowerShell must be supported, have the client echo back what it received (length and first line) so the agent can notice, and have the packet say to use `--file` for any text containing a double quote. Whether the same happens under PowerShell 7 was not tested.
- **The client should read input defensively:** drop a UTF-8 byte-order mark (done here, and needed: `Set-Content -Encoding UTF8` writes one), accept UTF-16 with a byte-order mark (what `Out-File` writes; the stand-in did not, and the text was ruined), drop the trailing line break, normalize CRLF, and refuse input that is not valid text instead of sending it. Accept `-` and `--file -` for standard input, since agents try both.
- **Reading standard input when no text is given can hang.** The stand-in reads standard input whenever a text command has no text argument. Run from a script whose own stdin was an open pipe, `imgr report --status done` waited for ever (it hung this experiment's smoke test once). No agent run hit this, and agents do rely on the implicit form (`cat <<'EOF' | imgr ask`), so keep it, but give up with a usage error if nothing arrives within a few seconds.
- **Take options before or after the text**, and answer every usage error with the corrected usage line. Agents wrote options in both positions, and every usage error seen was fixed on the next call because the message said what was wrong.
- **Blocking `ask` should not be a held-open request.** 4.7 already says a blocking question parks the goal and ends the session, and this experiment gives the reason in numbers: a foreground call lasts 120 seconds by default and 10 minutes at most, a backgrounded one 30 minutes by the tool's own notice, and an owner's answer can take hours. So `ask --kind blocking` should hand the question over and return at once with something like "question Q-12 recorded; stop now, you will be resumed with the answer", and the runner resumes the session (`--resume`, E-BRWF) when the answer exists. If a short wait is wanted for answers that come quickly, cap it well under 120 seconds inside the client and then fall back to the same message. Either way the runner must not treat the first `result` as the end of the work when a background command is still running: watch for `background_tasks_changed` and for a later `result` with `origin.kind: "task-notification"`.
- **Identity is per worker, not per agent.** A subagent's calls arrive as the worker's. If the hub ever needs to tell them apart, the client cannot do it from the environment; a PreToolUse hook can (E-2RZS: its input carries `agent_id`).
- **Subagents get the client but not the instructions.** If workers are expected to delegate, the packet should say to pass the hub rules on, or the rules should also live where a subagent reads them.
- **Add `claim` and `whoami` to what the packet explains.** Agents called `claim` unasked in most runs; the hub should expect it and make it harmless when the runner has already assigned the item.
- **The build check is cheap.** [lab.py](lab.py) `check_client_against_openapi()` compares the client's command table (name, method, path, fields) with the served description in about 20 lines, and it caught nothing only because both were written together.
- **For the runner:** the PowerShell tool is offered to a headless session only with `CLAUDE_CODE_USE_POWERSHELL_TOOL=1` in its environment on this version. Not setting it is the simplest way to keep workers in Git Bash.

Not tested: PowerShell 7; a client name with a hyphen (`intent-mgr`) in permission rules; text longer than a few hundred characters (Windows limits a command line to about 32,000 characters, which only matters for the argument route); two workers reserving the same file; a wrong or expired token mid-run; larger goal packets, where the tool section competes with much more text; models other than Haiku 5.5 and two Sonnet runs.
