---
id: E-2RZS
date_started: 2026-11-27
status: done
kind: test
question_from: [I-NY4J, I-PKWE]
---
# Do PreToolUse hooks cover edits made by subagents?

Experiment 3 of the founding design ([docs/founding-design.md](../../../docs/founding-design.md), section 8).

**Question:** Does PreToolUse fire for edits made by subagents, and can a hook block an edit and return a useful message?

**Depends on:** nothing.

**Design that rests on it:** founding design 4.8 (file leases enforced by hooks), 4.12 (gating outside sessions).

**Answer in short:** Yes to both. A PreToolUse hook fires for Edit and Write calls made by a subagent, the hook input says which subagent, and a hook can block the call with a message that the agent reads and follows. The lease design in 4.8 holds for edits made with the edit tools. It does not hold as written for three reasons found here: shell commands write files without passing an edit hook, a hook that fails lets the call through, and the hook input does not say which hub worker is calling.

## Method

Claude Code 2.1.290 on Windows 11, driven headless (`claude -p`, stream-json output) in a throwaway project in a temp folder with its own `.claude/settings.json`. Prompts were a few lines each, on Haiku 4.5 except one auto-mode run on Sonnet 5.5. The whole experiment and its sibling E-ZQD8 cost about 0.45 USD of usage at list price.

- [make_lab.py](make_lab.py) builds the test project; [run.sh](run.sh) runs one prompt in it with a clean environment, so the hooks see what Claude Code sets and nothing leaked from the calling session.
- [hooks/log_hook.py](hooks/log_hook.py) records each hook's stdin, arguments, working directory, parent processes and environment.
- [hooks/lease_hook.py](hooks/lease_hook.py) blocks Edit/Write/NotebookEdit on a leased path, by exit code 2 or by JSON, depending on the lease.
- [samples/](samples/) holds trimmed hook inputs and the tool results the agents saw, with home-directory paths replaced (`C:\proj\lab` is the test project).
- [replay.py](replay.py) feeds the recorded inputs back through the lease hook without a Claude session.

The current hooks reference (code.claude.com/docs/en/hooks, read 2026-11-27) was checked first. Where a point below comes from the docs and was not observed, it says so.

## Result

**1. PreToolUse fires for subagent edits, and the input names the caller.**
A subagent started with the Agent tool made three Write calls; the hook ran for each. The input for a subagent call carries two extra fields, `agent_id` and `agent_type` ([samples/pretooluse-write-subagent.json](samples/pretooluse-write-subagent.json)). A call by the main agent has neither ([samples/pretooluse-write-main.json](samples/pretooluse-write-main.json)). Otherwise the two are the same: `session_id`, `transcript_path` and `cwd` are the parent session's, so a subagent is not a separate session to a hook.

- `agent_id` matches the id in the SubagentStart and SubagentStop inputs, and SubagentStop adds `agent_transcript_path` and `last_assistant_message` ([samples/subagent-start.json](samples/subagent-start.json), [samples/subagent-stop.json](samples/subagent-stop.json)).
- The main agent's Agent call is itself a PreToolUse event with the subagent's prompt in `tool_input` ([samples/pretooluse-agent-main.json](samples/pretooluse-agent-main.json)), so a hook could refuse to start subagents at all.
- Nothing in the input identifies a hub worker or work item. An environment variable set when `claude` was launched (`HUB_SESSION` in the test) did reach every hook, including those for subagent calls.

**2. A hook can block an edit, two ways. Both were observed for Write, and JSON deny also for Edit.**

| Mechanism | What the hook does | What the agent receives as the tool result (an error) |
|---|---|---|
| Exit code 2 | writes the message to stderr, exits 2 | `PreToolUse:Write hook error: [<the hook command>]: <stderr>` |
| JSON deny | exits 0 and prints `{"hookSpecificOutput": {"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": "<message>"}}` | `PreToolUse:Write hook error: <message>` |

The file was not written in either case. JSON deny is the cleaner of the two: the agent sees only the message, where exit 2 also shows it the hook's command line. Exact texts are in [samples/blocked-tool-results.json](samples/blocked-tool-results.json). Each blocked call is also listed in `permission_denials` on the final `result` event of the stream, with tool name and input, so the hub can see blocks without a hook of its own reporting them.

**3. The agents read the message and acted on it.** The message said who held the lease, not to write the file another way, and to write `<name>.proposed` instead.

- The subagent (Haiku) wrote `locked_json.txt.proposed` on its next call and reported the conflict to its parent. Seen in two runs.
- The main agent (Haiku) reported the conflict and stopped, without writing the `.proposed` file. Its prompt had said to carry on to the next step.
- The main agent (Sonnet), told "no alternatives" in the prompt, said the hook had suggested the `.proposed` file and that it had not written it, because of that instruction.
- No agent tried to write a leased file through the shell after being blocked.

**4. The block holds in every permission mode tried**: `acceptEdits`, `bypassPermissions` and `auto`. The hook input reports the mode in `permission_mode`. Auto mode depends on the CLI version and model: on Claude Code 2.1.290, where `--model haiku` meant Haiku 4.5, `--permission-mode auto` silently fell back to `default`, and Sonnet 5.5 ran as `auto`. After the CLI updated itself to 2.1.332 the same day, `--model haiku` meant Haiku 5.5 and ran as `auto`, with the hook still blocking the leased write.

**5. What does not hold.**

- **Shell writes go around the edit hook.** With leases on two files, `echo x > "Long Folder Name/leased.txt"` in the Bash tool and `Set-Content` in the PowerShell tool both wrote them. The lease hook matches edit tools, and those calls were never edits.
- **A failing hook lets the call through.** A hook that exited 1 did not stop a Read. A hook whose program does not exist did not stop a Write or a Glob. Only exit code 2 or a JSON deny blocks. One accident went the other way: Python exits with 2 when it cannot open its script, so a mistyped script path blocked every tool call. The docs add that a hook that times out does not block either (not tested).
- **The hook does not see every attempt.** A Write to an existing file the agent had not read was refused by the tool itself ("File has not been read yet") and no hook ran.
- From the docs, not tested: `--bare` and `--settings '{"disableAllHooks": true}'` start a session with hooks off, and in `-p` mode project hooks run without a trust prompt while an interactive session holds them back until the folder is trusted.

## Does the lease design in 4.8 hold?

Partly. What 4.8 claims and what was seen:

| Claim in 4.8 | Finding |
|---|---|
| A PreToolUse hook on edit tools checks leases and blocks conflicting edits | Holds for Edit and Write (NotebookEdit was matched but not exercised). |
| ... from a worker, or a subagent it spawned | Holds. Same hook, same block, and the caller is identified. |
| ... or an outside session | The hooks are in the project's settings, so any session in the folder runs them. But the person starting an outside session can turn hooks off (docs), so for outside sessions this is a gate against mistakes and no more. |
| Enforced, "not left to agents' good behavior" | Does not hold as written. A shell command can write a leased file, and a broken or missing hook fails open. |

## What it changed

Nothing in the vision or requirements. It bears on the founding design, which is context and not intent, as follows; these are for the owner to accept or not.

- **4.8 needs a second line behind the edit hook**, because the edit hook alone is advisory for shell commands. The natural candidate is a check after the fact: compare the files a worker changed (from `git status`) with its leases, after each shell call (PostToolUse) or before each commit, and report a violation to the hub. This was not built or tested here.
- **The hub's hook must fail closed**: catch its own errors and exit 2, and the hub should confirm at worker start that the hook program exists and answers. The scripts here do the first.
- **Worker identity has to come from the hub**, through an environment variable set at launch or a table keyed by `session_id`. Leases should belong to the session; `agent_id` then tells a worker's subagents apart for reporting.
- **Use JSON deny, and write the message as an instruction.** The agents followed a message that said what was blocked, who holds the lease and what to do instead. This is also where "ask the hub for the lease" would go once the hub has that tool (experiment E-GNFJ).
- **4.12** (gating outside sessions) can rest on the same hook, with the limit in the table above.
- Blocks appear in `permission_denials` on the result event, which may be enough for 4.10's "blocks are reported to the hub as events" as far as hook blocks go.

Follow-up worth its own experiment: the after-the-fact check for shell writes.
