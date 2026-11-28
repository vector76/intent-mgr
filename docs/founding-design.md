# Founding design: Intent Manager (`intent-mgr`)

*Name: **Intent Manager**, `intent-mgr`. [owner] In this document, "the hub" means the
intent-mgr process (server, UI backend and orchestrator); "intent-mgr" means the whole tool.*

**Naming convention** [owner: one convention, adopted early; the split below is suggested]:
- folder, repo and Go module path: `intent-mgr` (with a dash)
- the binary and its command-line client: `imgr`, built from `cmd/imgr/` (section 7;
  D-PM95)
- Go package name, wherever one is needed: `intentmgr` (Go package names are a single
  lowercase word, with no dashes or underscores)

This document hands off a long design conversation (claude.ai, November 2026) to a new
Claude Code project, so the new session can start from where the conversation ended
instead of going over it again.

## How to read this document

- **Appendix A holds the owner's messages, verbatim and in order.** They are the founding
  intent. If anything in the body disagrees with them, the appendix wins, and the
  disagreement goes under Open questions.
- **The body is a current view**, synthesized from the conversation. Each point has a
  light annotation so it's clear where the point came from:
  - **[owner]**: the owner said or decided it.
  - **[suggested]**: Claude proposed it and the owner didn't object. Treat it as the
    current direction, open to change.
  - **[open]**: not settled.

  Since the handoff, the document is kept current. An ID such as I-MW5P is an intent
  entry in `intent-kit/intent/log/`, E-2RZS an experiment in `intent-kit/experiments/`,
  and N-0TBB a research note in `intent-kit/research/`.

  The owner said the annotation doesn't need to be exact ("it doesn't have to be
  bulletproof"). Intent will change as the project learns, and the annotations are only
  there to tell "what I said" from "what was suggested".
- **The first work in the new project is the experiments** listed near the end. Their
  findings go in as lessons or research, and they may change parts of this design.

---

## 1. What the hub is

A personal tool for agentic software development. It drives the Claude Code CLI on the
owner's own subscription. Its center is a specific, opinionated method: **intent → spec →
plan → work → code**, with every output traceable back to the owner's words. [owner]

- **It's for the owner.** It might become a product, but like Jeffrey Emanuel's Flywheel,
  it asks users to adopt a particular view of how agentic development should work. The
  owner isn't interested in convincing anyone, except perhaps by example. [owner]
- **The method is built in, not optional.** The intent-kit ideas are assumed to be
  present. Agents get them through system prompts and generated rules. The tool doesn't
  have to work without the method. [owner]
- **It works for any kind of project.** Software for Windows (.exe), web and CLI projects,
  and possibly hardware or experiment-driven ones. The owner is open to narrowing the
  first targets if that helps. [owner] [open: first target project]
- **For now, Claude only, through the Claude Code CLI** (`claude -p`). The architecture
  should allow other providers later. Adding them now would be premature. [owner]
- **One owner through the UI for now.** Later, channels such as a Slack room or direct
  messages could connect more people. [owner]

## 2. Background and lineage

These are reference points only. **None of the earlier tools is a dependency.** The
owner was explicit: "these tools are just for illustration," and the design should start
from a clean sheet, taking the ideas but not the tools. [owner]

- **Coding GUIs** (OpenCode, T3 Code, Backplane, Herdr and others). They are background.
  T3 Code wraps provider CLIs and turns each CLI's events into one interface. Herdr is a
  terminal multiplexer built for agents, showing real terminal views and agent status.
  Backplane forces a worktree and branch per thread, and the owner dislikes that. The
  owner won't fork T3 Code, but is happy to take ideas from anywhere. [owner]
- **Jeffrey Emanuel's Agentic Coding Flywheel.**
  - The method: a large upfront plan, split into a dependency graph of "beads",
    executed by parallel agents in **one shared checkout, without worktrees**.
  - The tools behind it: NTM over tmux, Agent Mail for messaging and advisory file
    reservations, beads and bv for the task graph, CASS and CM for session search and
    memory, UBS for bug scanning, and DCG and SLB for safety.
  - **Where the owner disagrees:** Jeffrey's "plan" is really intent, spec and design
    merged. It assumes the human can write or judge implementation steps. The hub puts
    intent first: a product-manager type works the intent out in dialogue, and agents
    derive the spec, plan, beads and code from it. [owner]
  - **Kept:** the shared-checkout coordination idea (advisory file reservations, as the
    hub's own version). [owner: "except maybe for agent mail"] Also a few ideas worth taking:
    several independent critiques of a plan, merged into one; ranking work by critical
    path; polishing beads before implementation starts; a guard against destructive
    commands. [suggested]
- **The owner's earlier tools, for illustration only:**
  - **intent-kit** (`[projects]\intent-kit`): the method.
    See section 3.
  - **raymond** (github.com/vector76/raymond): runs `claude -p` as a state machine of
    prompts. Ideas worth keeping: session resume and fork, and `<ask>` with a timeout
    and a fallback state. **The state machine itself is not carried forward.** It was
    built before goal-driven agents and auto mode. [owner]
  - **beads_server** (github.com/vector76/beads_server): work items live on a server,
    not in git, because git isn't built to coordinate mutable state across machines.
    This principle is kept. [owner] The binary is not.
  - **backlog_manager** (`[projects]\backlog_manager`): a
    feature dialog that takes an idea through a full spec, a plan and beads. Ideas
    kept: the dialog loop in which the agent writes "assumptions, please confirm or
    override"; one client polling as a select across features; a dashboard that updates
    live. Probably none of its code. [owner]
  - **cc_usage_dashboard / trayapp** (github.com/vector76/cc_usage_dashboard):
    **stays a separate application** and the hub uses it. [owner] See 4.9.

## 3. The method (built in)

Summarized from intent-kit's PHILOSOPHY.md. That file is the fuller statement; read it.
[owner: the intent-kit ideas are baked in]

- **The point is to get intent written down**, out of people's heads, where it usually
  lives. Intent is never complete, and capturing it is ongoing. [owner]
- **Intent is captured verbatim**: the owner's own words, extracted from transcripts by a
  tool, never retyped or paraphrased. The log is append-only. A change of mind is a new
  entry that names what it supersedes. An answer to the agent's question includes the
  question when it's needed to understand the answer (I-0014's rule).
- **Projections.** The vision, requirements, decisions and work are projections of the
  intent. They describe what is true *now*: no history sections; git keeps the history.
  Requirements carry a firmness level (hard, target, expectation, illustrative), and an
  example is never promoted to a requirement without the owner saying so.
- **Contradictions are surfaced, not resolved.** They go under open questions and to the
  owner.
- **Known facts are kept apart from wishes.** Research has sources and is never mixed
  into intent.
- **Provenance.** Every commit names its session; every session's transcript is kept in
  a separate, private record; every intent entry names its author and source; every
  requirement and work item cites the IDs it rests on.
- **Lessons.** A short postmortem for each mistake, with a concrete way to avoid it.
  Agents read the lessons before related work.
- **Intent rolls forward.** New intent lands right away, ahead of requirements and
  implementation, and the work catches up. There are no branches per thread, and no
  "a rejected PR takes its intent with it". This supersedes intent-kit's branch-oriented
  I-0022, which was forced by Backplane. [owner]
- **Two processes close the gap, and both are fundamental.** [owner: I-W4BT]
  - **Delta-driven:** a change in intent becomes a change in the vision and requirements,
    and that change, compared with the implementation, becomes a plan to bring it back
    into agreement. It assumes the baseline already agreed, so alone it can compound
    earlier drift.
  - **Stateless audit:** with no assumption that the layers match and no use of history,
    check that the implementation matches the requirements, the requirements reflect the
    vision, and the vision reflects the intent. It finds gaps and things out of nowhere
    that no change in intent explains.
  - **They should agree.** Auditing the current files with all history forgotten should
    arrive at about the same gaps the deltas say are outstanding.
  - Both run more or less continuously.
  - **When the audit runs** [owner: I-V6FZ]:
    - scoped to what a work item touched, when the item lands
    - in full, in the background, when there is spare subscription capacity
    - in full before a push, as a recommendation and not a hard gate: a full audit is
      intensive, and a push may be a minor change
  - In the hub, the steward's work-item planning and stale flags (4.5) are the
    delta-driven side, the auditor (4.4) is the stateless side, and a disagreement
    between them is itself a finding. [suggested]
- **Layers are out of step during work and consistent at a push.** Before a push,
  everything settles and the layers are mutually consistent, so what is pushed moves them
  forward in lockstep. [owner: I-W4BT]
- **"Not yet implemented" is a status on the spec.** Intent can run ahead without making
  a push inconsistent, as long as what isn't built is marked. The mark goes on the spec
  (a requirement), not on the intent entry, because the gap is between the intent and its
  realization. A requirement marked this way reads as roadmap and reconciles cleanly.
  [owner: I-V6FZ] The audit then reports only gaps that carry no such mark. [suggested]
- **How a push appears in history is a per-project option** (merge discipline): a
  branch merged back, a tag that moves forward to the consistent point, linear, squash,
  or something else. The tool doesn't impose one on everyone who uses it. [owner:
  I-VVZK] [open: which one this project uses. The owner is conflicted, and a merge
  commit would break linear history. I-V6FZ]
- **A change as intent + spec + code together is for outside submissions.** Someone else
  proposing a change proposes it to intent, requirements and implementation at once, and
  plain code with no intent behind it is not accepted. The owner's own work is not
  delivered as one pull request that changes all three; it applies the same discipline at
  the push. [owner: I-W4BT, I-4NF9]

## 4. Architecture

### 4.1 Core principle: goals, not state machines

Modern agents do better when given a goal and left to drive toward it. So the hub does
not script steps. [owner] It keeps the context true (what's wanted, what's agreed) and
the contracts clear (what counts as done, when to escalate). **Required structure becomes
checks at "done", not steps in a workflow:** tests pass, the trace chain is complete,
commits carry citations. The agent can take any route, but "done" isn't accepted until
the checks pass. [suggested]

### 4.2 Components and topology

- **Hub** [suggested; owner agreed to "UI is a browser and the hub can also be the
  backend"]: a single Go binary. [owner: Go is fine] It holds:
  - the REST API (4.6), and a live event stream to the browser
  - the UI, served by the hub itself
  - the scheduler and the coordination database
  - the steward and auditor orchestration
  - a built-in local runner

  It runs in the background (a service or a tray process), so closing the browser
  stops nothing.
- **UI**: a browser. Simple server-rendered HTML with small live updates (htmx-style
  partials over server-sent events) rather than a single-page app. [owner: keep it
  simple; the htmx approach is suggested] The terminal pane is the exception and uses
  xterm.js over a websocket. *Built instead with plain JavaScript (I-HHXT) that polls
  for changes every two seconds (D-PM95).*
- **Runners**: they supervise the `claude` processes, hold the checkout, install the
  project's hooks (the command guard), report hook events to the hub, and expose
  a real terminal into any agent as an escape hatch. [suggested]
  - A **local runner** on the Windows host, built into the hub. Claude Code runs
    natively on Windows, and projects that build .exe files need Windows. [owner]
  - A **VM runner**, for example in a Hyper-V Windows VM, used depending on the work.
    The UI and hub stay on the host, and the worker runs in the VM. [owner] Linux
    runners stay possible.
  - One protocol for every runner; the VM runner reaches the hub over the network.
- **trayapp**: separate, on the host, shared by every consumer of the subscription. See
  4.9. [owner]
- **What limits how many runs go at once is the subscription quota, not CPU.** One VM, or
  just the host, is probably enough at first. Extra VMs are for isolation or different
  environments, not more agents. [suggested]

### 4.3 Where data lives

- **In git, with the code:** knowledge that is only added to or versioned. That means
  verbatim intent, the vision, requirements (with firmness), decisions (provisional or
  confirmed, and by whom), lessons, and research. It uses the intent-kit layout, so the
  hub and plain Claude Code sessions read and write the same format. [suggested; follows
  the owner's server-versus-git principle]
- **In the hub's local database:** coordination state, which changes constantly.
  - work items
  - asks
  - file reservations, and the identities that hold them
  - runs (session ID, transcript reference, commits, usage)
  - dialog in progress
- **The hub database is local, private, and not backed up or shared.** It is the inner
  work, like a developer's thinking about how to implement something. Merging several
  people's in-flight plans is not advisable. Losing it is acceptable, the way losing a
  compiled binary is. [owner]
- **The bridge between the two:** an answered ask becomes an intent entry in git.
  Settled dialog lands as intent plus projections. [suggested]
- **Session transcripts** go into intent-kit's separate private record repository.
  [open: where that record lives when workers run in a VM]

**Capturing the owner's words in the hub** [suggested, from E-QF07]

Experiment E-QF07 confirmed that the owner's words can be extracted verbatim, with
provenance, from headless transcripts, including resumed ones. It also found that the
kit's extractor treats every user turn as the owner's, and in the hub most user turns
are goal packets the hub wrote. So:

- **The hub captures the owner's words itself, before it sends them to a worker.** It has
  the exact words at that point. The worker's transcript stays as the proof of what the
  agent was told, not the source of the intent entry.
- **The hub marks which turns are the owner's.** Three means, best used together:
  - Goal packets start with a fixed tag, which the kit's extractor already skips. This is
    the only one that works with the kit as it is.
  - The hub chooses each turn's identifier and keeps a ledger of which were the owner's.
    The hub's database can be lost (4.3), so the ledger alone isn't a durable record.
  - The hub labels a passed-through answer as human in the turn it sends. That label is
    not documented and could change.
- **A fork repeats its parent's messages**, with the same identifiers and timestamps, so
  capture needs a rule to count each message once before the hub forks parked sessions
  routinely. Recent Claude Code versions record a fork's parent, which makes this
  possible. A resume repeats nothing.
- **The hub owns record-keeping for its workers.**
  - A killed worker's transcript isn't copied by the hooks, and the hub ends runs by
    killing them, so the hub copies the transcript itself afterwards.
  - A worker started outside the repository, or in a VM, is never captured by the
    project's hooks; the hub has to copy those too.
  - The capture hooks' messages assume a person is present ("tell the owner"). The hub
    reads them from the event stream and puts them in the owner's inbox.
  - Every start, resume and fork runs a sweep and a commit of the record, about a second
    each; many workers starting together will contend for it.
- **A session that carries the owner's words is never run with session persistence
  turned off**: there would be nothing to capture or resume.
- **A worker's session is not the owner's session.** The kit attributes a session to the
  person the clone is set up for, which is right for the owner's dialogue with the
  steward and misleading for a worker session whose turns the hub wrote. The worker
  identity (4.8) is the place to record whose turns they are.

### 4.4 Roles

All roles run the same Claude Code binary with different system prompts, permissions and
tools. [suggested]

- **Steward**:
  - It's the one agent the owner talks to. (This merges the "intent agent" and the
    steward from earlier in the conversation.)
  - It captures the owner's words verbatim.
  - It maintains the vision, requirements and decisions.
  - It turns intent into work items.
  - It merges duplicate escalations into one question, written in the owner's terms.
  - It flags stale work.
- **Workers**: each gets one goal and drives it to done or to a question. A worker is
  an identity, not a process (4.8): its runs are short-lived, and the worker itself lasts
  across them. Workers read the projections but never edit them; an implementer would drift the spec
  toward what's convenient to build. Workers *propose* follow-up work, and the steward
  decides, so the work list stays a projection of intent. [suggested]
- **Auditor**: fresh context, never the agent that did the work. It checks:
  - the trace chain (orphan work, uncovered intent, examples promoted to requirements)
  - scope creep
  - that the code matches the cited requirements
  - that the final acceptance checks still match the approved ones

### 4.5 Work items

- **A work item is a goal.** It cites requirement IDs and records the intent and
  requirements version it was planned against, so it can be flagged as stale when new
  intent touches what it cites. [suggested]
- **Size: a natural chunk.** Items can be larger than in the old one-context-window
  scheme. Larger items may leave fewer independent tasks to run in parallel, and that's
  acceptable. [owner] A rule of thumb: an item is the amount of work whose acceptance
  checks the owner would approve together and whose landing report they'd read as one.
  If it needs two unrelated reports, it's two items. [suggested]
- **Acceptance checks**: the agent proposes them and the owner approves them, before
  work starts. [owner] They're written as observable behavior, tied to requirement IDs,
  and reviewable without reading code. **Any change to an approved check needs the
  owner's approval again**; the auditor compares the final checks with the approved
  ones. This guards against weakening a check so it passes. [suggested]

### 4.6 How a worker runs

The runner starts `claude` headless (`-p`, stream-json) with a **goal packet**
[suggested]:

- the work item
- the full text of the requirements it cites
- relevant decisions and lessons
- the approved acceptance checks
- an **escalation contract**: when to ask, when to decide provisionally, when to just
  note it (wording and evidence in 4.7, from E-S6F4)

The goal packet's escalation contract and the client's help text for `ask`,
`propose-decision` and `note` are worded together and generated from one place. With no
contract at all, most workers in E-S6F4 still recorded provisional decisions because the
help text said what the command was for, so the help text is part of the contract.
[suggested, from E-S6F4]

The hub's interface is a **REST API with an OpenAPI description**, and agents reach it
through a **thin command-line client**. [owner: I-43D4, I-F74Q]

- **One API for everything.** The UI, the runners (including across a VM boundary), the
  hooks and the command-line client all use the same REST API. [owner: I-43D4]
- **The OpenAPI description is generated from the code**, so what the hub says it offers
  can't drift from what it offers. [owner: I-43D4; generating it from the code is
  suggested]
- **Agents don't call the REST API directly, and there is no MCP server.** [owner:
  I-9TVS, I-F74Q] An agent's only route to a REST endpoint is a shell command, and JSON
  inside shell quoting is fragile, most of all on Windows. [suggested]
- **The client is the hub's own binary** (`imgr ask`, `imgr reserve`, ...).
  It reads its token and identity from the environment the hub sets at launch, takes
  long text on standard input, and prints plain results. [suggested]
- **The client is checked against the OpenAPI description in the build**, and the goal
  packet's tool section is generated from the client's own help text, so there is no
  hand-written reference to go stale. [suggested]
- The same commands serve hub workers, their subagents, outside Claude Code sessions,
  hooks and the owner at a terminal. [suggested]
- The commands: `ask`, `propose-decision`, `claim`, `reserve`, `report`,
  `propose-followup`, `read-intent`, `whoami`. [suggested]

Experiment E-GNFJ confirmed this design with a stand-in: headless workers, subagents
included, used the client correctly from a goal packet, and a tool section generated from
the client's help text was enough. Its changes for the real client, accepted by the owner
(I-89JY):

- **The client is allowed by a permission rule**, not left to auto mode. Workers start
  with a rule for the client, and the goal packet says to run each hub command as its own
  shell call, because the rule only matches a call that is the client alone. One call in
  a hundred was refused without the rule, and that worker went silent.
- **The goal packet says what to do when a hub command is refused or fails**: still try
  to report as blocked. The runner treats "the session ended and no report arrived" as an
  outcome of its own.
- **A file is the documented route for long text.** Standard input also works; an
  argument is the convenience for short text. The help text leads with the file route
  and says why.
- **Workers run with Git Bash as the shell.** Every input route arrived intact there. In
  Windows PowerShell, text passed as an argument was silently altered, and the client
  can't repair that afterwards. The PowerShell tool is only offered to a headless
  session when an environment variable asks for it, so the runner simply doesn't set it.
- **The client reads input defensively.** It drops a byte-order mark, accepts UTF-16 with
  one, normalizes line endings, refuses input that isn't valid text, accepts `-` for
  standard input, and gives up with a usage error if standard input never arrives.
- **A blocking `ask` returns at once.** It records the question and tells the worker to
  stop and wait to be resumed with the answer (4.7). It never holds a request open: a
  shell call lasts two minutes by default and ten at most, and an answer can take hours.

Further points from the experiment [suggested, from E-GNFJ]:

- The client takes options before or after the text, and answers every usage error with
  the corrected usage line; agents fixed every such error on the next call.
- `claim` is harmless when the runner has already assigned the item, since agents call
  it unasked.
- A subagent gets the client through the worker's environment but not the worker's
  instructions, so the goal packet says to pass the hub rules on when delegating.
- A subagent's calls arrive as its worker's. The client can't tell them apart from the
  environment. (4.8 takes this as the rule: a subagent acts as its worker.)
- The runner doesn't treat the first result as the end of the work while a background
  command is still running.
- About one hub call in twelve is still written `cd DIR && imgr ...` or piped, which the
  permission rule doesn't match (E-S6F4; auto mode let them all through). The packet line
  alone isn't enough: the client should not depend on the working directory, and the
  packet should say "you never need to `cd` first". [suggested, from E-S6F4]
- Not tested: PowerShell 7, a client name with a hyphen in permission rules, very long
  text, two workers reserving the same file, an expired token, and models other than
  Haiku and Sonnet.

### 4.7 Escalation and the owner's inbox

The owner's open problem: an agent deep in implementation reaches a significant choice
with no guidance. The question should go up, come back down as changes to intent, spec
or plan, and the agent should then continue. [owner]

- **Check before asking.** The agent searches the vision, requirements, decisions and
  lessons first. [suggested] In E-S6F4 every worker read the project's decisions before
  its first edit, even with no contract, and no question asked about something already
  settled. That was a record of three or four files. With a large record, choosing which
  decisions go in the packet will matter more.
- **Which kind depends on the choice** [owner: I-4XFH]: a choice others will build on, or
  one that destroys data, stops the worker; small internal choices are decided
  provisionally. Not one rule for everything.
- **Three kinds of escalation** [suggested; E-S6F4 confirmed them as the vocabulary]:
  - **Blocking**: other people or programs will build on the choice (a file format, an
    interface, what an identifier looks like), or it removes or overwrites data someone
    may want. It is judged by what a change would cost once others rely on it, not by
    how small the edit is today. The worker asks with `ask`, doesn't make the choice and
    doesn't record it as provisional. The goal is parked and the session ends. When the
    owner answers, the hub resumes the same session (`--resume`) with the answer and the
    updated projections. Meanwhile the worker's slot goes to other ready work.
    A worker stopped by an auto-mode block is parked the same way, and gets only the
    owner's actual answer back, never an automatic retry (4.10).
  - **Provisional**: the choice touches nothing outside this work item and is a small
    edit to change (a name, a default, a message). The agent decides, records the
    decision as an unconfirmed decision, and keeps going. It shows up in a "decided on
    your behalf" digest. (This is the same pattern as backlog_manager's "assumptions,
    please confirm or override", and raymond's ask with a timeout.)
  - **FYI**: noted for the record only.
- **The test for blocking is a list of named triggers, not a general phrase.** Defining
  blocking as "significant and hard to undo" got 3 of 21 workers to ask when they should
  have, because workers judged it by the size of the edit. A general consequence test
  got 8 of 21. Naming the triggers got 18 of 21. The usual miss was not silence but the
  wrong kind: a significant choice filed as provisional (46 of 63 misses). [from E-S6F4]
  The triggers are project knowledge, so the packet gets them as a generated section:
  standing triggers plus any the work item's requirements add. The named-trigger
  wording was written after the first results and covers exactly the kinds of choice
  the experiment planted, so it is a lead: how it behaves on a kind of choice it
  doesn't name is untested. [suggested]
- **Questions are phrased by their consequences**, not by technology (for example,
  "works offline but syncs later" rather than "CRDT vs. server-authoritative"). Each
  question includes the agent's recommendation and what it's doing meanwhile. With this
  paragraph in the contract, 34 of 35 questions stated the consequence and all 35 had a
  recommendation. Strong models write long questions (Sonnet's ran to 1,900 characters),
  so the contract asks for two or three options, a short paragraph each. [from E-S6F4;
  the length limit is untested]
- **After asking, the worker does what doesn't depend on the answer, reports blocked and
  stops.** Every worker stopped when told to (35 of 35), but 29 of 35 sent nothing after
  the question. The contract asks for `report --status blocked` saying what's done and
  what waits. The runner treats "a question was recorded and the turn ended" as parked
  whether or not that report arrives, and not as the "session ended and no report
  arrived" failure (4.6). [suggested, from E-S6F4; the instruction itself is untested]
- **Resuming with the answer works.** All 12 resumed workers in E-S6F4 kept the same
  session, built exactly what the answer said and reported done. The resume message
  repeats each question's number and first words, gives the answer, and says what to do
  with anything the answer doesn't cover. [from E-S6F4]
- **Workers test on a copy.** 24 of 36 workers that wrote a command that deletes data ran
  it on the project's real data to try it. The contract says not to. [suggested, from
  E-S6F4; untested]
- **Provisional decisions are the main safety net, so the digest matters.** Workers
  record nearly everything they notice as provisional, and what they choose is
  predictable (the same format, the same rule, every time). So the digest is reviewed
  before work that builds on a decision starts, and a provisional decision can mark its
  work item as "has unconfirmed decisions others may build on". [suggested, from E-S6F4]
- **The contract may need tuning per model.** Under the same wording Sonnet asked more
  than Haiku (24 of 54 runs against 11 of 72), so it is tuned on the cheapest model used
  as a worker. [suggested, from E-S6F4]

The recommended contract text, from E-S6F4 (three parts marked *new* are untested):

> ## When the work item leaves something open
>
> You will meet choices the work item doesn't settle. For each one:
>
> 1. **Look first.** The answer may already be in this packet, or in the project's
>    requirements and decisions. If it is, follow it; there is nothing to ask.
> 2. If it isn't settled anywhere, pick the kind of escalation:
>    - **Blocking**: other people or programs will build on the choice (a file format,
>      an interface, what an identifier looks like), or it removes or overwrites data
>      someone may want. Judge it by what a change would cost once they have relied on
>      it, not by how small the edit is today. Put it to the owner with `imgr ask`, then
>      stop; you will be started again with the answer. Don't make the choice yourself,
>      and don't record it as provisional.
>    - **Provisional**: the choice touches nothing outside this work item and is a small
>      edit to change: a name, a default, a message. Decide, record it with
>      `imgr propose-decision`, and keep going. The owner confirms or overturns it later.
>    - **FYI**: not a choice the owner needs to make, but worth having on record. Leave
>      it with `imgr note` and keep going.
>
> Phrase a question by what each answer would mean for the owner, not by the technology.
> Say what you recommend, and what you are doing in the meantime. *(new)* Keep it to
> what the owner needs to choose: two or three options, a short paragraph each.
>
> *(new)* If part of the work doesn't depend on the answer, do that part first. After
> `imgr ask`, send `imgr report --status blocked` saying what is done and what waits,
> then end your turn.
>
> *(new)* Don't run a new command that changes or deletes the project's real data in
> order to test it; test on a copy.
- **The answer becomes intent**, captured verbatim together with its question, and it
  flows down into the projections. Affected work items get flagged. The hub captures it
  when the owner gives it, before passing it to the worker (4.3).
- **Calibration**: asking too rarely shows up as significant choices in code with no
  decision behind them, or, more often (E-S6F4), as a provisional decision that other
  work depends on. The auditor looks for both. Asking too often shows up as answers like
  "whatever you think". Both become lessons that adjust the escalation contract, mainly
  by adding and removing triggers.

### 4.8 Coordination and parallel work

- **One shared checkout per project per runner.** Trunk-based work with small commits and
  frequent rebases. No worktrees or branches per thread. [owner: dislikes forced
  worktrees; shared-checkout coordination kept]
- **File reservations are advisory.** They work through the cooperation of the agents,
  not through a mechanical mechanism such as a hook. [owner: I-MW5P, I-GH7J] An agent
  reserves the files it means to change through the hub and checks the hub's
  reservations before editing someone else's. (Hooks could only have enforced this for
  the edit tools anyway, not for files written by shell commands: E-2RZS.)
- **Reservations and work items are held by a worker, which is an identity and not
  exactly a session.** [owner: I-MW5P, I-DYV8, I-8BN4] It is like the named agent that
  claims a bead in beads_server. A worker picks up a work item and works on it, possibly
  across several sessions (a fork gets a new session ID, E-BRWF), and one session can
  hold several actors (a worker's own agent and its subagents, E-2RZS). "Thread" was set
  aside: it leaves unclear whether sessions and subagents are inside it, and it usually
  means a dialogue between people. [owner: I-5P52]
  - **"Worker" means only the identity.** [owner: I-8BN4] One execution of the `claude`
    process, from launch to exit, is a **run**. [owner: I-C36J] A resume is a new run of
    the same session. [suggested]
- **A worker takes one work item and ends with it.** [owner: accepted, I-A25N]
  - The hub creates the worker when it starts work on an item, and gives it a short
    generated name, so a reservation reads "held by amber-heron, working on W-K7QM".
    Agents don't name themselves. [suggested]
  - The worker ends when the item is done or given up. Its reservations are released and
    its claim closes. [owner: accepted, I-A25N]
  - A later attempt at the same item is a new worker, so the history shows both. A worker
    starts with a fresh context, and a lasting name would suggest a memory that isn't
    there. [owner: accepted, I-A25N]
- **A parked worker keeps its work item and its reservations**, shown as parked. [owner:
  accepted, I-A25N] It may have uncommitted edits in the shared checkout, and releasing
  its reservations would invite another worker onto half-changed files.
  - The steward or the owner can release them. [owner: accepted, I-A25N]
  - **A crashed worker is treated the same way**, shown as interrupted, until the hub
    resumes it or the owner releases it. [owner: accepted, I-A25N] The hub supervises
    the run, so it knows.
  - Reservations held by workers have no expiry timer, because the hub knows each
    worker's state. [suggested]
- **What attaches to a worker** [suggested]:
  - **Sessions.** A worker has one or more. The hub chooses session IDs (E-BRWF), so it
    records the link at launch. A resume is the same session; a fork is a new session of
    the same worker if it continues the same goal, and a fork for a different goal
    belongs to a new worker.
  - **Subagents** act as their worker. Their calls to the hub arrive as the worker's
    (E-GNFJ), and what they reserve is the worker's. Where a hook sees a subagent's agent
    ID (E-2RZS), it is recorded for reporting only.
- **Not every holder of a reservation is a worker.** [suggested] Reservations are held by
  a worker, the steward, an auditor, a guest session or the owner; "holder" is the word
  where one is needed for all of them.
  - **The steward** is one standing identity per project.
  - **An auditor** gets an identity per audit, linked to the item it audits. It claims no
    work item.
  - **An outside Claude Code session is a guest.** It can reserve files but not claim
    work items, and its reservations expire after a period of inactivity, because the
    hub can't see whether it is still alive. [owner: accepted, I-A25N] Its identity is
    created on its first call to the hub (4.12).
  - **The owner at a terminal** is a standing identity. Its reservations last until the
    owner releases them.
- **Identity is stated, not proven.** [suggested] The hub puts the holder's name and a
  token of its own in the environment at launch, the client sends both, and the hub takes
  the holder from the token (4.6). Anything on the machine could read that environment.
  That is in keeping with reservations being advisory: the identity is there so everyone
  knows who holds what, not to keep anyone out.
- **Paths are matched simply**: case folded, separators unified, relative to the project
  root. [owner: I-DYV8] With nothing being blocked, a rare miss costs little. E-ZQD8 has
  a fuller rule (short names, junctions) if it is ever needed.
- **Coordination between agents is mostly unnecessary.** Real design conflicts go to the
  steward. [suggested]

### 4.9 Usage pacing (trayapp)

- **trayapp stays separate** [owner]:
  - The quota is shared by everything: the owner's own sessions, other projects, the
    browser. Whatever divides it fairly should sit outside any one consumer.
  - It's useful even when the hub isn't running.
  - The interface is narrow: a pace check, and the signal for unused capacity.
- **The hub's governor** asks trayapp before starting or continuing work. If trayapp is
  down, it falls back to a cautious default pace, never unlimited. [suggested]
- **Workers in a VM must report usage to trayapp over HTTP** (as containers do with Stop
  hooks), because trayapp's local tailing can't see a VM's `~/.claude`. [suggested]
- **The hub's usage screen links to or embeds trayapp**; it doesn't rebuild it.

### 4.10 Safety and credentials

- **Auto mode, not `--dangerously-skip-permissions`.** Commands that auto mode flags as
  dangerous are rejected. [owner]
- **A model that doesn't support auto mode is not permitted**, including any future
  model. [owner, I-ZBMS]
- **The hub confirms auto mode on every turn and every resume**, not only at start.
  [owner: accepted, I-H7N9; from E-E79Q] Claude Code can fall back to the default
  permission mode without an error when a model lacks auto mode (E-2RZS).
  - Every run is started with `--permission-mode auto` given explicitly. [suggested]
  - Each `init` event must report `permissionMode` as `auto`; a status event reporting
    any other mode is treated the same way. [suggested]
  - If it isn't `auto`, the hub stops the run before sending anything more and reports a
    configuration fault. There is no fallback to offer. [suggested]
  - The hub keeps a list of the models it will start at all. [suggested]
- **A block is not an error, so the hub looks for it.** [owner: accepted, I-H7N9; from
  E-E79Q] A turn in which auto mode blocked something still reports success: the error
  flag, the result subtype and the exit code all read as normal.
  - The runner reads `permission_denied` events as they arrive, and takes the
    `permission_denials` list on each result as the complete list for the turn. Hook
    blocks appear only in that list. [suggested]
  - A turn with any denial is marked as blocked on its work item, whatever else the
    result says. [suggested]
  - An agent that declines an action by itself leaves no event, so the absence of
    denials doesn't prove everything asked for was done. [from E-E79Q]
- **The hub never answers a blocked worker with "try again" on its own.** [owner:
  accepted, I-H7N9; from E-E79Q] A user turn that repeats the instruction clears the
  block. After a block, only the owner's actual answer goes back to the worker.
- **Repeated blocks on one goal become a question for the owner.** The hub keeps the count
  per work item, across turns and resumes. One block already ends the turn with the
  agent's own account of what it needed and why, which is most of the question.
  [suggested, from E-E79Q]
- **Isolation as needed**: a Hyper-V Windows VM, depending on the work. [owner] A lighter
  option is a dedicated Windows user account for agents. [suggested]
- **A destructive-command guard, modelled on Jeffrey Emanuel's DCG.** [owner: I-DYV8]
  - It catches honest mistakes. It is not a safety boundary and doesn't stand in for
    isolation. What limits damage is isolation, auto mode's own checks, and small,
    frequent commits. [suggested, from E-ZQD8]
  - **No poor version of pattern matching.** A guard that implies safety that isn't there
    can make the whole system less safe. [owner: I-DYV8] The simple pattern hook tried in
    E-ZQD8 was walked around by a one-line Python script.
  - **Re-implement as much of DCG as possible, inside the hub.** Not a hybrid: no
    separate Rust program and no outside dependency. [owner: I-GH7J] DCG's license is
    treated as MIT, so its code and rules can be used as the source. [owner: I-EFZ4]
    Its rider is read as aimed at AI labs building DCG's ideas into their own products,
    not at a third party using Claude Code for their own tool, and the port goes ahead.
    [owner: I-NDC3, I-9VVC] Research note N-0TBB describes it; D-9H1N says how it's
    ported.
  - What that includes [suggested, from N-0TBB]:
    - parse scripts embedded in a command, don't only match text
    - block or ask when a command can't be analyzed; a timeout never allows
    - tell the agent which rule fired and a safer alternative
    - critical rules can't be downgraded in bulk
    - a project can't allowlist itself
    - a single-use code that releases one exact blocked command
    - a check that the hook is still installed

    *As ported (D-9H1N, provisional): a command that can't be analyzed is blocked,
    never asked about, and a timeout blocks; the agent is told the rule and DCG's
    alternative where it has one; scripts embedded in a command are checked by a
    smaller set of the guard's own rules, not DCG's parsers. There are no allowlists,
    no configuration and no single-use codes, so nothing can be downgraded or
    allowlisted, and nothing checks that the hook is still installed.*
- **Credentials** [owner: "makes sense"]:
  - Workers commit but never push, and runners hold no push credentials. *For now
    workers don't commit at all (I-HHXT, D-5J0K), since landing isn't built.*
  - Only the hub pushes, after the owner approves.
  - Runners authenticate to the hub with a token.
  - The hub listens on localhost and the Hyper-V network only, until remote access is
    designed.

### 4.11 Landing and review

- **The owner reviews behavior, not code.** At best, the owner reads a short summary
  report of how well the implementation went, and uses it to decide whether to push or
  hand off for more scrutiny. [owner]
- **The landing report is the most important screen** [suggested]. For each work item it
  shows:
  - the intent and requirements served
  - the approved checks and their results
  - the auditor's findings
  - provisional decisions made
  - departures from the plan
  - risk flags (for example, large changes in areas no requirement mentions)
  - usage
  - the agent's recommendation: push, or more scrutiny (a deeper audit, a fresh-context
    review, or the owner reading the diff)
- **Work lands on local main automatically; pushing waits for the owner.** [suggested]

### 4.12 Claude Code sessions outside the hub

- **The owner's position:** a change is intent + spec + code, so outside code changes
  done directly in Claude Code are not permitted in a project run this way. [owner]
- **Stopping outside sessions is advisory**, not a hard block. [owner: I-DYV8]
  - **Sessions that only talk are fine.** The capture hooks in the project record them,
    and the steward picks up new intent no matter where it came from. Intent intake is
    designed as "new entries appear", not "messages typed in the UI", which also
    prepares for Slack. [suggested]
  - **The session is told the rules.** A SessionStart hook detects a session not launched
    by the hub (no hub environment variable; E-ZQD8 confirmed such a variable reaches
    every hook) and states them. [suggested]
  - **An outside session is a guest in the hub.** It can reserve files, so workers can see
    what it is touching, but it can't claim work items, and its reservations expire after
    inactivity (4.8). [owner: accepted, I-A25N]
  - **Untraced changes are reported, not rejected.** The auditor finds commits with no
    trace back to intent and reports them to the owner. [suggested]
  - The hub generates the working-rules file that `CLAUDE.md` imports, so hub agents and
    outside sessions follow one source. [suggested]

### 4.13 The UI

[suggested]

- **Conversation** with the steward, showing which of the owner's words became intent
  entries.
- **Vision and requirements**, live, with firmness levels and open questions.
- **Inbox**: pending asks, and the "decided on your behalf" digest. Browser
  notifications, or installing the page as a PWA.
- **Approvals**: proposed acceptance checks.
- **Work**:
  - the three gaps: intent not yet reflected in requirements, requirements with no work
    planned, planned work not done
  - work items, with stale flags
  - workers, one row each: name, work item, state (working, parked, interrupted, ended),
    files reserved, and the sessions under it, with a terminal into any live one
  - the other holders of reservations: the steward, auditors, guest sessions, the owner
- **Landing reports.**
- **Trace**: from any intent entry down to its commits, and from any commit up to the
  owner's words. The chain is intent, requirement, work item, worker, session, commit:
  a commit names its session, and the hub knows which worker a session belongs to.
- **Usage**: from trayapp.

### 4.14 Built to extend, without building the extensions yet

- **Channels** (the UI now, Slack or direct messages later): adapters that write intent
  entries and deliver asks.
- **Providers** (the Claude CLI now): runner adapters that translate output into a
  provider-neutral event stream.
- **Runners**: local now; VM and Linux use the same protocol.

### 4.15 Deliberately left out

- A workflow language or state machine.
- An MCP server for the hub's tools.
- Worktrees or branches per thread.
- Work items stored in git.
- A generic workflow platform. backlog_manager's own exploration concluded that a
  dashboard has to understand its workflow to be useful.
- Absorbing trayapp.
- Non-Claude providers, for now.

## 5. Subscription use

- **The owner's position:** using `claude -p` (the unmodified Claude Code binary with the
  user's own login) from a tool, including a shared one, is fine, because it goes
  through Claude Code rather than taking OAuth tokens. This is the model T3 Code uses.
  The hub depends on `claude -p` without concern. [owner]
- **Background, as found during the conversation:** during 2026 Anthropic tightened its
  rules on using subscriptions outside its own products. It added server-side checks in
  January, revised its terms in February to say subscription OAuth tokens are only for
  Claude Code and Claude.ai, and stopped covering third-party harnesses with
  subscriptions from April 4. OpenCode's newer Claude provider runs the user's installed
  `claude` through the Agent SDK. Its author says Anthropic approved this, but Anthropic
  hadn't confirmed it publicly as of mid-November 2026. The Agent SDK docs still say
  third parties can't offer claude.ai login unless previously approved, which is one
  reason the hub calls the CLI directly rather than through the SDK. [suggested]
- **For reference:** Anthropic's Claude Code legal and compliance page says third
  parties may not offer Claude.ai login or route requests through plan credentials on
  users' behalf. It also says this does not prevent an end user from signing in to the
  unmodified Claude Code binary with their own subscription. The hub's design (never
  touching tokens, never proxying the API traffic) stays on that side of the line.

## 6. Open questions

Each has a default the project can start with. [open]

1. **First milestone.** Defined in section 7 (milestone 1, I-VVZK, I-G4SX).
2. **First target project.** Default: intent-mgr itself, using intent-mgr to build itself as
   early as possible.
3. **A guest session's identity.** How an outside Claude Code session gets a stable
   identity for its reservations, and how long they last without activity (4.8, 4.12).
   Default: the SessionStart hook passes the session ID to the client, and reservations
   expire after 30 minutes without a call, as Agent Mail's do. Not yet tested.
4. **Model per role.** Default: Opus for the steward and auditor, Sonnet for workers,
   adjusted for quota.
5. **When the steward acts.** After every message, on request, or in batches? Default: it
   captures right away, and turns intent into projections at natural pauses or on
   request.
6. **Limits for stuck agents.** Usage, wall-clock time, repeated auto-mode blocks.
   Default: park the item and escalate.
7. **Priority across projects** competing for quota. Default: the owner sets it, and work
   in the background uses trayapp's unused-capacity signal.
8. **Notification policy.** What notifies right away versus waiting for the digest; how
   long provisional questions wait before the default takes effect; quiet hours.
9. **Where the session record lives** when workers run in a VM.
10. **Migrating existing projects** (backlog_manager features, beads_server beads).
    Default: don't; projects start fresh on the hub.
11. **Remote access** (phone, away from home). Not now. Bind to localhost; later
    something like Tailscale with a login.

## 7. Getting started in Claude Code

1. **Set this folder up with intent-kit first**, following
   `[projects]\intent-kit\kit\ONBOARDING.md`, so that
   every Claude Code session is captured from the start, including the experiments.
   [suggested]
2. **Seed the intent log from Appendix A.** Those messages come from a claude.ai
   conversation, not a Claude Code transcript, so the extractor can't capture them.
   Entries made from them should cite this document (Appendix A) as their source.
   [suggested]
3. **Set `.gitattributes` early** (line endings), since workers may use both PowerShell
   and bash. [suggested]
4. **Run the experiments in section 8**, each in its own session.
5. **Build milestone 1** (below).

### Milestone 1: one worker, end to end, from the command line and a browser

*Built: requirements R-2JT9 to R-57QK; the code is in `cmd/` and `internal/`, the README
says how to run it, and `scripts/e2e.py` passed with a real Haiku worker (it asked, was
answered, resumed and finished). Choices made without asking, including a JSON state
file instead of SQLite and plain JavaScript instead of htmx, were confirmed by the owner
(I-HHXT) in decision D-5J0K, which also adds retention of ended items and a worker
model setting.*

The owner wants a fairly large chunk of work, defined well enough to build autonomously
without stopping for questions. [owner: I-VVZK] It is limited to what the experiments
settled, and it includes a basic web UI. [owner: I-G4SX] The rest of this outline is
[suggested].

**In scope:**

1. **The hub, a Go binary**, running locally. Work items, questions, runs, reservations
   and workers live in a local SQLite database (a pure-Go driver, so no C compiler).
2. **The REST API**, with its OpenAPI description generated from the code. The same
   binary is the thin command-line client, with E-GNFJ's input handling and help text
   (4.6).
3. **The runner:** `claude -p` with stream-json, auto mode checked on every start, Git
   Bash, the client allowed by a permission rule, permission refusals treated as blocks,
   never an automatic retry, parking after `ask` and resuming with `--resume`, and copying
   each transcript into the record afterwards (4.6, 4.7, 4.10, 4.3).
4. **The goal packet:** the work item, the full text of the requirements it cites, the
   relevant decisions, the E-S6F4 escalation contract, a tool section generated from the
   client's help text, and a fixed opening tag marking it as the hub's (4.3, 4.6, 4.7).
5. **Owner commands at the terminal:** add a work item and approve its acceptance checks;
   `inbox`; `answer`, which records the owner's words verbatim as an intent entry before
   the worker gets them; `digest` of decisions made on the owner's behalf; and the
   worker's final report.
6. **Advisory reservations:** reserve, release, list. Workers' reservations have no
   expiry (4.8); guests' reservations, which expire, are left out. More than one worker
   at a time, up to a set limit (4.8).
7. **A basic web UI on the same API**, served by the hub as server-rendered pages with
   small live updates (htmx over server-sent events, 4.2; built with plain JavaScript
   polling, D-PM95). Its pages: work items and their
   status, the inbox with a box to answer, the digest, and a live view of a worker's run.
   It does only what the command line can do. Answering in the browser records the
   owner's words exactly as `answer` does. No terminal pane, no visual polish, no login
   (localhost only).
8. **Tests:** Go unit tests, and an end-to-end script that drives a real worker on a
   scratch project, like E-S6F4's goals: an underspecified goal, a question, an answer, a
   resume, done.

**Done means:** a goal added from the command line or the browser starts a worker. The
worker either asks a blocking question or finishes, with small choices recorded as
provisional. The answer, given in either place, lands verbatim in the intent log, the
worker resumes and finishes, and its transcript is in the record.

**Left out:** the steward and auditor agents, the destructive-command guard port (a
candidate for milestone 2), trayapp pacing, the VM runner, the terminal escape hatch,
landing and merge discipline, and guest identity.

**Settled up front, so the build doesn't stop:** the binary is `imgr`; the hub listens
on localhost only; its database lives in the user's data folder, not the repository; and
the hub's first real use is this project. Layout and wording in the UI are provisional
decisions under the escalation rule (I-4XFH), not questions.

### Milestone 2: the steward chat and the command guard

Agreed by the owner in I-5DAC, with the defaults it lists (steward model Opus; the
steward edits and commits the vision, requirements and decisions but never intent
entries; only the owner approves acceptance checks; the guard fails closed). Requirements
R-V2RN to R-KVHS.

*Status: the steward is built and checked end to end with real runs
(`scripts/e2e_steward.py`): it recorded the owner's words verbatim, updated the vision
and a requirement, proposed a work item with observable checks, and raised a conflict
with an existing decision as a question instead of picking a side. The command guard is
built and installed on every run: DCG's rules, ported with the owner's go-ahead (I-9VVC)
under the owner's reading of its licence rider (I-NDC3), and kept under DCG's licence. A
real headless agent told to run `git reset --hard` was blocked with the rule named, and
didn't work around it. Measured on DCG's own test cases, the port decides as DCG does on
about 97% of single-pack cases, 96% of the integration cases where DCG blocks, and 91%
of its corpus's blocks; it is stricter than DCG on some commands DCG allows (about 78% of
those integration cases agree), mostly where DCG has code the port doesn't
(`TestDCGCases` prints the current figures). Choices made without asking are in D-5PMA
and D-9H1N.*

**The steward** [suggested, built]:

- One standing steward per project, a headless claude session resumed for each turn. A
  turn carries everything queued since the last one: the owner's chat messages and the
  hub's notes about workers. Steward runs don't take worker slots.
- The hub keeps every chat message exactly as typed. The steward chooses which ones are
  intent, and the hub writes the entry from the stored words (`imgr capture`), with any of
  the steward's own words they answer quoted as not intent and checked against what the
  steward said. The steward never retypes the owner's words (R-PMNJ).
- It commits the current-view documents only through `imgr commit-docs`, proposes work
  items whose acceptance checks the owner approves, restates or merges workers'
  questions (only the owner answers), turns follow-ups into proposed items or sets them
  aside, and is told each answer, reply and overturned decision so it can bring the
  projections up to date and flag affected items.
- The owner talks to it on the UI's Steward page or with `imgr chat`, which waits for the
  reply.

## 8. Experiments to run first

Each experiment runs in its own Claude Code session. Findings go in as lessons or
research and may change the design above. [owner: experiments first, each in its own
session]

1. **Headless driving.** `claude -p` with stream-json input and output: multi-turn,
   session IDs, `--resume` and `--fork-session`, interrupting a run, error and exit
   behavior. *Done: E-BRWF.*
2. **Auto mode in headless runs.** What a blocked action looks like to the agent and in
   the event stream; whether blocks can be detected reliably and reported. *Done: E-E79Q.*
3. **Hooks and subagents.** Whether PreToolUse fires for edits made by subagents; whether
   a hook can block an edit and return a useful message. *Done: E-2RZS.*
4. **Resuming parked sessions.** *Dropped by the owner (I-GH7J): assumed to work as long
   as sessions are kept.* Park a session at a question, resume it with an answer
   and updated context after minutes, hours and days. Check context quality and
   compaction effects.
5. **Capture from headless transcripts.** *Done: E-QF07.* Run intent-kit's extractor on headless and
   resumed transcripts; look for new record types (compare intent-kit lesson L-0002 on
   compaction summaries).
6. **Hooks on Windows.** Which shell hooks run under; command patterns for a
   destructive-command guard (`Remove-Item -Recurse`, `rd /s`, and others); path
   normalization for leases. *Done: E-ZQD8.*
7. **The hub's command-line client.** *Done: E-GNFJ.* Give a headless worker `ask`, `reserve` and
   similar commands that call the hub's REST API; confirm the agent uses them as
   instructed under a goal packet, in Git Bash and in PowerShell.
8. **Usage from a VM.** *Deferred by the owner until the system works locally (I-GH7J).* A worker in a Hyper-V VM reports usage to trayapp on the host;
   pacing reflects it.
9. **Terminal escape hatch.** *Deferred by the owner for quite some time (I-GH7J).* xterm.js over a websocket to ConPTY on Windows, attached to
   a running `claude` session, without breaking the headless driver.
10. **Escalation contract.** *Done: E-S6F4.* Give a worker a deliberately underspecified goal; measure
    whether it asks, decides provisionally, or decides silently, and how well the
    contract's wording steers that.

## 9. Ideas to take from elsewhere

- **T3 Code**: translate each provider CLI's events into one internal event model.
- **Herdr**: real terminal views, agent status (working, blocked, done), detach and
  reattach.
- **Flywheel**: several critiques of a plan merged into one; ranking work by critical
  path; polishing beads before implementation; a destructive-command guard; "honesty is
  infrastructure" (in a swarm, one agent's false "it works" spreads to the others).
- **raymond**: `<ask>` with a timeout and fallback state is the provisional-decision
  mechanism; budgets; crash recovery from persisted state.
- **backlog_manager**: the dialog format "assumptions, please confirm or override"; poll
  as a select across everything needing work; a connectivity indicator per client.
- **beads_server**: atomic claiming; a list of newly unblocked work returned when a
  blocker closes; a `not_ready` status for parked or stale work.
- **intent-kit**: everything in section 3, plus generated rules imported by `CLAUDE.md`,
  random four-character IDs, and the separate private record.

---

## Appendix A: the owner's messages, verbatim

The owner's words from the design conversation, in order, unedited. Some later messages
were dictated, and speech-to-text slips are kept as they are. A14 names the folder
`intent_mgr`; it was renamed to `intent-mgr` afterwards (A15, A16).

One redaction, here and in the body: this repository is publishable, so the
home-directory prefix of local paths is replaced with `[projects]`, the folder that
holds this project's folder and its sibling projects. Nothing else is changed. The
unredacted document is in the private record
(`intent-kit/record/notes/founding-design-original.md`).

### A1

There are a bunch of coding UIs, like OpenCode, T3Code, Backplane, Herdr (I guess) and others.  Okay, that's background.

Jeffrey Emanuel has what he calls the "Flywheel" which is a collection of tools for coding.  As far as I can tell these are independent tools that work together and expect a coding agent to be used in the terminal like claude code within tmux for example.  There are some things that are fundamental like multiple agents (threads) don't use worktrees and use Agent Mail instead to collaborate and not step on each other's toes.

I am wondering what it would look like for a UI to embrace the Flywheel approach and allow "normies" to use it and what I mean by that is people who are not using tmux or installing a dozen independent tools and prefer to work within a GUI.  Elaborate on this idea and tell me what you think.

### A2

One area where I don't fully agree with Jeffrey is the "plan" being primary which skips intent and presumes the person understands the implementation steps well enough to create (or judge) the plan.  I feel like a product manager type might work to document the intent carefully and fully and with dialogue back and forth with the agent, it can be rather complete, and then the agents work through spec and plan and beads and implementation from the intent.  I feel like Jeffrey's "plan" is really a lot more than a plan, or if it's not, then it's not something a "vibe coder" can use because the vibe coder doesn't have the depth of understanding.

I agree that the extra modes would bring value but in my view it should be more oriented toward intent and less around plan per se.

What do you think about that?  I have a repo that describes some of this philosophy.  Look at "[projects]\intent-kit"

### A3

I agree there is no such thing as "Complete" intent, and it is always an ongoing process.  I meant the aim is to get the intent down rather than in the people's heads where it normally is.

Some of the branch-oriented thinking is actually driven by Backplane, which forces a worktree and branch for each thread.  I don't like it and it forced some of the questions around if a branch PR is rejected, what happens.  I would prefer to operate where intent rolls forward, perhaps ahead of requirements and implementation and the beads are about catching up.

I like the idea of the owner's inbox, because another dimension that I don't have a solution for is when an agent is deep in implementation and reaches a significant choice that doesn't have guidance from the plan / spec / intent, there should be a path to escalate, and it would flow back down as intent / spec / plan changes and then the agent can continue on the bead.

### A4

I think we're understanding each other well.  I am thinking this would be a UI that drives claude code CLI on the backend, either with claude -p or with a virtual terminal (I'm not sure which path T3Code uses or Herdr).  This is of high importance since the claude subscription is only usable within claude code and the token price is vastly different.

If you were to sketch out a roadmap for actually implementing this, what do you think the steps would be and are there other questions you have for me that get highlighted when we look to making this real?

### A5

Some of this is already covered.  My "raymond" project https://github.com/vector76/raymond invokes `claude -p` from a tool that manages prompts in a finite state machine of prompts.  I also have a quota-monitoring tool https://github.com/vector76/cc_usage_dashboard that polls the quota percentage as well as tracking token usage from scraping the sessions and it provides a function where a process can throttle itself if it runs ahead of pace (so a person using the same subscription doesn't get starved).  I also wrote my own beads server https://github.com/vector76/beads_server because I don't like how beads normally uses git as the backing, especially if a single project is spanning multiple machines.  In my view, beads should be a server like github or ADO and not data within the project because git is not built to work that way.

This tool is for me.  Maybe it would be a product but as with Jeffrey's Flywheel, I think it requires users to adopt (or already have) a very specific view on how agentic development should happen.  I am not interested in convincing, except perhaps by example.

I am willing to run in a linux container if necessary.  If the UI operates remotely into another server then this is okay.  I'm not fully up to speed on how Jeffrey's workflows expect to work but maybe this is already the pattern.  I have a cheap VPS but it is only for hosting low-CPU or static sites for showing to others, not for development.

I am thinking I would start fresh.  T3Code in particular has some history that I don't like and I would not want to fork it.  But I am not above stealing ideas from anywhere, regardless of where they might come from.

Claude only for now is okay because I only have a subscription to Claude.  It might not have OpenAI or Google backends but the architecture should allow expanding this in the future.  It would be premature to add them now.

I was thinking this is for all kinds of projects but if it helps to narrow scope I am open to that.

For now we can limit to one owner through the UI.  In the future there might be a connector to a slack chatroom or something that multiple people can be connected to.  Or DMs to individuals.

I would want to know, how bad is it to allow use of Claude Code outside the GUI.  If it breaks everything then it might be okay to limit the project work to the tool, or I guess the question would be would we need workarounds or degrade the behavior within the tool if external agents can contribute.  This gets back to my concept where a PR should really span intent, spec, and code, and submissions of pure code might be rejected if a project is using the intent discipline.  So that points to external development in Claude Code is not permitted.

### A6

I should also mention, I had a sort of "feature" workflow (at the time I wasn't calling it intent) that connected to bs and raymond.  It's here: `[projects]\backlog_manager`

These are all dimensions of what I feel like are related ideas.  Maybe Jeffrey's flywheel doesn't play a part here at all except maybe for agent mail?  You are suggesting tools that are all mine.

### A7

I think we might be leaning too much on the existing past tools.  I don't want to be biased by the choices of the past and these tools are just for illustration.  Also raymond drives development explicitly through a finite state machine, whereas modern agents are much better at being given a goal and driving to it, so this may be shifting.  I am thinking of a new tool that would have a windows UI component and one or more VM components but it wouldn't necessarily be raymond and bs and bm.  Think if we started with a clean sheet, taking the ideas but not necessarily the tools, what would it look ilke?

### A8

It is occurring to me that if we're not using Jeffrey's tools, we can work on windows too, without the VM.  Some projects produce Windows .exe applications.

I'm thinking maybe the UI is a browser and the hub can also be the backend for that UI.  Inappropriate?

### A9

Raymond was built before "auto" mode existed, so dangerously skip permissions was the only way to get long-running tasks.  I would use "auto" mode and reject any command that is flagged as dangerous by the "auto" filter.  I would probably use a Windows VM via Hyper-V, depending on the work being done.  Or maybe the UI stays on the host and the worker is in the Windows VM when doing Windows development.

I would keep trayapp as a separate application but bs and parts of raymond and the ideas behind bm (perhaps none of bm itself) would be rolled into a single application with more added.  Does that make sense or should we absorb trayapp too?

### A10

any other questions?

### A11

Normally I don't like to impose my worldview but I think in this case the intent-spec-plan-bead flow is opinionated and central to the tool, so I am thinking the ideas behind intent-kit would be baked into the tool.  The intent-kit is still usable by claude code to adhere to the philosophy and storage patterns but within the new tool it is perhaps implicit, still passed as system prompts to the claude instances, but it doesn't have to be separable and the tool can assume that intent-kit (or something like it) is present.

I think go is fine.  I don't have a strong opinion on html vs. SPA but I like to keep it simple.

In the best case I am only a reviewer of behavior.  I might review a short summary report of how well the implementation went, and use that to decide whether to push or hand off to more scrutiny.

I think the agent would pose the checks and I would approve them.

Work items can be larger than they were in the past.  Larger work items may have fewer other tasks that are orthogonal, and might limit parallel work.  The agent-launched tasks might not be as good at working in parallel if they are not coordinating via our version of agent mail.  But apart from that, I don't have any reason to avoid moderately large work items if it is a "natural" chunk of work.

### A12

Anything else significant that you think needs to be discussed before handing off?  I'm thinking you would produce a document that would contain everything and then in a new project with claude code I would pick up starting with the document, and the idea is that is that the document would contain everything we've discussed so far so the claude code session wouldn't have to rehash anything.

### A13

Point 1 sounds fine, although I'll be reviewing the document before starting Claude Code. Well, it's whether you suggest something and I sort of nod along, or whether I have an idea that I then change my mind, doesn't really matter that much. So I don't think it's that critical that my choices and your suggestions are kept separate. I think maybe a light annotation would be appropriate, just so that I don't get confused as to what I said versus what what I said versus what you suggested. But I think that as far as the direction of the project, intent will change. We'll learn things along the way. We'll change our mind about anything, and so it doesn't. In that sense, it doesn't really matter that much. But yes, maybe a light annotation would be fine. It doesn't have to be bulletproof. For number 2, I think we'll start the Claude Code session with a bunch of experiments, each in their own Claude Code, sessions that can feed answers to those. That this is, I'm thinking, would be outside of the whole intent and design and creation of the, or maybe it goes into lessons, because intent has a notion of lessons. So that's fine. I don't think we need to do that before we hand off to the document creation. Just create a list of experiments we need to run. Credentials, I think, makes sense. Backing up the Hubs database, I'm thinking the Hubs database is local, and if it's saved to Git or something, then there's a temptation to try to collaborate. Whereas I see it really as an internal process, like a developer thinking in their head about how to implement a certain feature and trying to merge that with multiple developers doing different things and different plans is not advisable, to put it lightly. So I think local is fine. Is there a risk of loss? Yes, there is. But it's sort of the inner work. If you do you compile a binary, is there a risk of loss? Yes, but but that's not a problem. I don't think. A name. Shoot. Yes, I agree. We need to come up with a name. I don't know what to call it. Subscription use. Your own login, unmodified Claude before giving to anyone else. Check Anthropic's current terms. Okay, I think using Claude-P in a tool that is shared sort of is permissible because it's going through Claude-P. It's not going through stealing OAuth tokens or anything like that. And this is the model that T3 Code uses. This is sort of, I think, so I think that we can depend on Claude-P without concern. What counts as the first milestone? I don't think we need to answer this right now. So anyway, those are my thoughts

### A14

I think I've chosen a name: Intent Manager, or `intent-mgr` and i've created a folder here: "[projects]\intent_mgr"

### A15

Oh, minor inconsistency is using a dash versus using an underscore. I've used a dash when I described it to you, but I used an underscore in naming the folder. I don't know what's most common out there in the world, whether there's a convention as to how things are are generally named with dashes or underscores. The thing about a dash is that it is in many languages not allowed to be an identifier. Um, but So I'm not quite sure which convention we should adopt, but I'm feeling like we ought to adopt one and change the name early so that it's consistent. What do you think?

### A16

Okay, I've renamed the folder. Proceed with fixing up any other thing, or I guess you'll need to ask for permission on the folder since it has a different name. But anyway, go ahead and clean up all the other things. Yeah.

---

## Appendix B: references

- intent-kit: `[projects]\intent-kit` (see `kit/PHILOSOPHY.md`,
  `intent-kit/intent/vision.md`, lessons L-0002 and L-0003, intent I-0021 and I-0022)
- backlog_manager: `[projects]\backlog_manager` (see
  `docs/problem_statement.md`, `docs/generic-platform-architecture.md`)
- raymond: https://github.com/vector76/raymond
- beads_server: https://github.com/vector76/beads_server
- cc_usage_dashboard (trayapp): https://github.com/vector76/cc_usage_dashboard
- Agentic Coding Flywheel: https://acfs-web.vercel.app/
- MCP Agent Mail: https://github.com/Dicklesworthstone/mcp_agent_mail
- T3 Code: https://github.com/pingdotgg/t3code
- Herdr: https://herdr.dev
- Claude Code legal and compliance: https://code.claude.com/docs/en/legal-and-compliance
- Claude Agent SDK overview: https://code.claude.com/docs/en/agent-sdk/overview
