---
id: N-0TBB
date: 2026-11-27
topic: Jeffrey Emanuel's Destructive Command Guard (DCG)
for: [I-DYV8, I-2CS7]
---
# Destructive Command Guard (DCG)

**Summary:** DCG is a hook for AI coding agents that blocks destructive shell commands
before they run. It is a large Rust program with a regex core, syntax-tree analysis of
embedded scripts, 104 rule packs with 2,048 rules (counted from its source at v0.17.2, D-9H1N), native Windows support and a stated
failure policy. It describes itself as a guard against honest mistakes, not a defence
against an adversary, and it does not inspect script files an agent writes and then runs.
Its license withholds all rights from OpenAI and Anthropic and their agents.

**How this was read:** by a research subagent on 2026-11-27, from the sources listed at
the end. About 60,000 characters in the middle of the README were partly summarized
instead of read in full, and several linked documents were not fetched (configuration,
custom packs, agents, the pack reference). Nothing here was checked by running DCG.

## What's known

All from the README unless another source is named.

**What it is**
- "A high-performance hook for AI coding agents that blocks destructive commands before
  they execute."
- It began as a Python script by Jeffrey Emanuel, was ported to Rust by Darin Gordon and
  then expanded by Emanuel.
- It is built with Rust (nightly toolchain, Rust 1.95 or newer).
- It supports Claude Code and more than a dozen other agents.
- For Claude Code it is a PreToolUse hook on `Bash|PowerShell|Monitor`, registered by
  absolute path. It reads the hook's JSON on stdin and answers with
  `permissionDecision: "deny"`.
- Claude Code "can silently remove the dcg hook when it rewrites the active user
  settings.json"; `dcg setup` adds a shell-startup check for that.

**How it decides**
- The core is regular expressions. Safe patterns are checked first, then destructive
  ones, and anything unrecognized is allowed.
- Commands are normalized first: absolute binary paths, `sudo`, assignments and wrappers.
- Each part of a command is classified (executed, inline code, argument, data, heredoc
  body, comment), so that a dangerous string inside data is not treated as a command.
- Embedded code goes through three tiers: a cheap trigger (heredocs, `python -c`,
  `node -e`, `ruby -e`, `bash -c`), extraction of the body, then a tree-sitter/ast-grep
  parse matched against structural patterns. Shell found inside is extracted and
  evaluated again.
- What it cannot resolve is blocked, not allowed: `eval "$(cmd)"`, `source <(cmd)`, a
  pipe into a shell from an unknown producer, `rm -rf $VAR/...` with an unknown root.
- Not covered: aliases and shell functions ("outside dcg's static view"), and script
  files: "If an agent runs `./deploy.sh`, we don't inspect what's inside the script."
  One narrow exception is a file written by a quoted heredoc and run straight away.
- File writes through an agent's own edit tools, and API calls, are not intercepted.

**Rules**
- More than fifty packs by category: git, filesystem, databases, containers, Kubernetes,
  cloud, infrastructure, system, CI/CD, secrets, Windows and others.
- With no config, only the core git and filesystem packs and `system.disk` are on, plus
  two Windows packs on native Windows. Everything else is opt-in.
- Rules have severities, and modes of deny, ask, warn and log. A broad downgrade does not
  apply to critical rules; those need a per-rule override.
- Allowlists exist per rule and per exact command, with expiry dates. A project's own
  allowlist file is inert by default, so a repository cannot switch its own guard off.
- Custom packs are YAML files.

**When it can't decide**
- A timeout (1000 ms by default) or an oversized command gives an explicit "unverified"
  result: ask where the client can ask, otherwise block. "A timeout never becomes a
  silent allow."
- A parse failure in embedded code falls back to a bounded regex scan, or blocks.
- A panic after the config loads blocks.
- Malformed hook input is allowed by default with an audit warning; `fail_closed` denies
  it.

**What it says about its own limits**
- "This hook assumes the AI agent is well-intentioned but fallible. It's designed to
  catch honest mistakes, not adversarial attacks."
- "A determined attacker can bypass this hook."
- "This hook is one layer of protection."
- On Codex: the model "can still write scripts to disk to bypass hook-based blocking", so
  treat it "as a guardrail rather than a complete enforcement boundary."

**Windows** (docs/windows.md)
- It runs natively on Windows (x86_64 and aarch64).
- Default packs cover `del /s`, `rd /s`, `format`, `Remove-Item -Recurse` and its
  aliases, `Clear-Content`, `[System.IO.Directory]::Delete`, shadow-copy and backup
  deletion, and disk tools. Patterns are case-insensitive.
- Opt-in packs cover the registry, users, services, scheduled tasks and `robocopy /MIR`.
- Cmd words built at run time from `%VAR%` or `!VAR!` cannot be fully resolved.
- The docs do not describe a real PowerShell or cmd grammar; the Windows rules are
  patterns.

**What the agent sees on a block**
- The reason, the rule id (for example `core.git:reset-hard`), the command, and a tip
  with a safer alternative.
- Overrides: `DCG_BYPASS=1` for one invocation; `dcg allow-once <code>`, where a six-digit
  code printed in the block message allows that exact command once within 24 hours; and
  permanent allowlist entries. Whether a person must be the one to enter the code is not
  stated.

**License** (LICENSE file)
- Titled "MIT License (with OpenAI/Anthropic Rider)".
- The rider names OpenAI and Anthropic, their affiliates and agents as "Restricted
  Parties" and says "no rights are granted to any Restricted Party." It defines use to
  include executing, testing and analyzing.

**SLB:** not mentioned in any source read, so how the two tools divide the work is not
known.

## What it might mean here

Interpretation, not fact.

- **It is still pattern matching at its core.** DCG is far more thorough than the hook in
  experiment E-ZQD8, but it has the same boundary: it reads the command text. E-ZQD8's
  bypass was `python -c` with `shutil.rmtree`; DCG's embedded-code tier is built for that
  case. A script written to disk and then run gets past both.
- **Its honesty about its limits is the part most worth taking.** The owner's concern is
  a guard that implies safety that isn't there (I-DYV8). DCG states its threat model
  (mistakes, not attacks), blocks what it can't analyze instead of passing it, and shows
  the agent which rule fired and what to do instead.
- **Using DCG itself is an option**, since it supports Claude Code and Windows natively.
  It would be a dependency on a prior tool, which the owner has so far avoided (I-V885).
- **The license needs the owner's reading before anything is copied or run.** This
  project's agents are Claude. Whether the rider's "agents" of Anthropic reaches a Claude
  session working for the owner is a legal question this note can't answer. Ideas and
  design approaches are a different matter from code, rule files or text.
- **Design ideas that carry over whatever is decided about the code:** safe patterns
  before destructive ones; context classification so data isn't mistaken for a command;
  unresolvable commands block or ask; a timeout never allows; severity levels where
  critical rules can't be downgraded in bulk; a project can't allowlist itself; a
  single-use code for a person to release one exact command; a check that the hook is
  still installed.

## Open

- What the unread parts say: the middle of the README, the configuration and custom-pack
  documents, the pack reference.
- How DCG behaves in practice on this machine: false positives, latency, and whether it
  catches the six commands tried in E-ZQD8.
- Whether the outer shell command is parsed with a real shell grammar or only lexed.
- What SLB adds.
- The license question above.

## Sources

- README: https://raw.githubusercontent.com/Dicklesworthstone/destructive_command_guard/main/README.md
- Windows: https://raw.githubusercontent.com/Dicklesworthstone/destructive_command_guard/main/docs/windows.md
- Heredoc scanning: https://raw.githubusercontent.com/Dicklesworthstone/destructive_command_guard/main/docs/security.md
- License: https://raw.githubusercontent.com/Dicklesworthstone/destructive_command_guard/main/LICENSE
