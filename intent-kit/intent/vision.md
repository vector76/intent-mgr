# Vision

The current view of what Intent Manager is. It is a synthesis built from the
[intent log](log/). The log is the authority and this document is a reading of it.

**Rules for this document:**
- Only what is believed **now**. There are no superseded sections, strike-throughs or
  changelogs. Git holds the history.
- Rationale is kept only where a point would otherwise look wrong or strange, and
  then as a short reason ("because E-0004 showed …"), not as a story.
- Each point cites the intent entries it rests on.
- Open questions are part of the current view, so they belong here. Settled
  history does not.

**Context, not intent:** [docs/founding-design.md](../../docs/founding-design.md) is the
design worked out with an agent before this project began. Its points marked
*[suggested]* are the current direction but are not the owner's words, so this vision
doesn't repeat them. Read it for the architecture; read this for what the owner asked for.

---

## What it is

Intent Manager (`intent-mgr`) is a personal tool for agentic software development. It
drives the Claude Code CLI on the owner's subscription, and it is built around one
opinionated method: the owner's intent comes first, and agents work through spec, plan,
work items and implementation from it. (I-PM7G, I-ANND, I-NY4J, I-XG5R)

## Who it's for

- The owner. It might become a product, but it asks users to adopt a specific view of
  how agentic development should happen, and the owner isn't interested in convincing
  anyone except perhaps by example. (I-4NF9)
- One owner through the UI for now. Later a connector to a chat room, or direct messages,
  could bring in more people. (I-4NF9)
- All kinds of projects, including ones that produce Windows `.exe` applications. The
  owner is open to narrowing scope if that helps. (I-4NF9, I-2X5C)

## The method

- The aim is to get intent written down instead of leaving it in people's heads. Intent
  is never complete; capturing it is ongoing. (I-Z63A)
- Intent is primary, not the plan. A product-manager type documents the intent through
  dialogue with the agent, and the agents derive the spec, plan, work items and
  implementation from it. The person isn't assumed to understand implementation steps
  well enough to write or judge a plan. (I-PM7G)
- Intent is the what and the why of the product: what it should do, why, what problem it
  solves and why that matters. The owner directing the process ("do this task now",
  letting a worker make a commit, a reason for going on after a refusal) generally isn't
  intent. Whether words are intent is judged from what is said and its context, not from
  where they were typed. (I-VBA9, I-S9GS) How the product should work, its architecture
  and implementation included, can be intent: it may overspecify, but it matters. What's
  excluded is what has no bearing on the product at all, such as "create the task".
  (I-Q375)
  Agreeing to a product fix the steward proposes counts as intent: the agreement adopts
  the fix as wanted. (I-VWN3)
- Standing project rules are recorded, but not as intent. A rule that only concerns how
  development is managed, such as where the record lives, is a project rule. A rule that
  also applies to the product is intent: American English covers this product, intent-kit
  included, as well as the documents around it (I-TZMG). (I-S9GS) Project rules are
  recorded as decisions. (I-P4RS)
- The record of the owner's words is literal but not character-exact. It is never a
  paraphrase, summary, rewrite or interpretation. Light edits that keep the meaning are
  fine: redacting a key, a path or another private detail, and cleaning up typos and
  dictation noise. (I-VE32)
- Intent rolls forward, possibly ahead of requirements and implementation, and the work
  items are about catching up. No forced worktree and branch per thread. (I-Z63A)
- Two processes close the gap between intent and what lags behind it, and both are
  fundamental (I-W4BT):
  - **Delta-driven.** A change in intent produces a change in the vision and the
    requirements, and those changes, compared with the implementation, produce a plan to
    bring it back into agreement. This assumes the starting point was already in
    agreement, so on its own it can compound earlier drift.
  - **A stateless audit.** With no assumption that the layers match and no use of
    history: does the implementation match the requirements, do the requirements reflect
    the vision, does the vision reflect the intent? It surfaces gaps and things out of
    nowhere that no change in intent explains.
  - The two should agree: forgetting all history and auditing the current files should
    arrive at about the same gaps the deltas say are outstanding.
  - Both run more or less continuously.
  - The audit runs in three ways: scoped to what a work item touched, when the item
    lands; in full, in the background, when there is spare capacity; and in full before a
    push, as a recommendation and not a hard gate, because a full audit is intensive and
    a push may be a minor change. (I-V6FZ)
  - The audit of a work item is somewhat like the item's review, with a different scope:
    the intent, requirements and the rest related to the item, not everything. It runs
    after the review and before the item's commit, so there is a chance to fix within the
    item what it finds there, such as a misreading of the objective. Findings whose
    implications are for the project rather than the item, such as another piece of
    intent or a requirement that no longer makes sense, become follow-ups the steward
    organizes. (I-7GCR) A fresh session does the audit, and there is a single round of
    fixing. (I-CE6N)
  - A button in the UI starts a global audit of the whole project. (I-CE6N)
  - The global audit is a thorough, systematic check of intent against the vision,
    requirements and implementation, not a spot check. Item audits check work as it
    lands; the global audit catches the drift that slips through, including divergence
    at a level no single item can see. It runs only once in a while, so it may be
    expensive in tokens and time. (I-6DWW)
- While work is under way the layers are out of step. Before a push everything should
  settle, and the layers should be mutually consistent, so that what is pushed moves them
  forward in lockstep. This is the discipline of an outside submission applied to the
  owner's own work. (I-W4BT)
- Intent running ahead doesn't make a push inconsistent. What isn't built yet is marked
  "not yet implemented" on the spec, not on the intent: the gap is between the intent and
  the spec's realization, so that is where the note goes. A spec item marked this way
  reads as roadmap and reconciles cleanly. Otherwise intent racing ahead would make
  pushing impossible. (I-V6FZ)
- For the owner's own work, a change is not delivered as one pull request that modifies
  intent, requirements and implementation at once. For an outside submission it makes
  sense: someone proposes a change to intent, to
  requirements and to implementation together, and a submission of pure code might be
  rejected. (I-W4BT, I-4NF9)
- The method is baked in. The intent-kit ideas are implicit in the tool and passed to the
  Claude instances as system prompts. They don't have to be separable: the tool can
  assume intent-kit, or something like it, is present. intent-kit stays usable from
  plain Claude Code. (I-NY4J)
- Sessions are kept for a very long time, to be mined later for good process and for
  lessons learned. Claude Code's default of deleting old sessions after about 30 days is
  unreasonably short. (I-QJMJ)
- Onboarding advises raising Claude Code's retention setting and offers to set it, at the
  user level only. Nothing is set at the project level, not even a high value as extra
  safety: it would suggest the value can be set per project, and a session in any project
  with a different value sweeps every other project's sessions, which makes the
  user-level value irrelevant. (I-XHX9)
- A project's upstream need not carry intent-kit. Putting the kit into an upstream may not
  be possible when the repository isn't under the owner's authority, so the kit can be its
  own repository inside the project folder, ignored by the upstream through
  `.git/info/exclude` (a tracked `.gitignore` would itself change the upstream). The hub
  detects which way a project keeps its kit and acts accordingly. With a separate kit,
  the code repository stays code only: commit messages describe the change without item
  or kit IDs and carry no Session lines (the hub sets no commit hook there), and workers
  put no references to intent, requirements, decisions or work items into code, comments,
  tests or docs. The link runs the other way: the kit repository notes each item's code
  commit and branch, and audits read it from there. The kit's rule that intent travels
  with its branch doesn't apply; the kit repository keeps its own history. Code is pushed
  to the upstream's remote and the kit to the owner's own; they never mix. Plain Claude
  Code in such a folder is left largely ignorant of the kit, like another person with a
  clean copy of the code repository who happens to see some extra files: no
  `CLAUDE.local.md` or other guidance is added. (I-TXT9, I-60Y1)
  Both layouts are supported, and the kit's own rules are written for the layout they're
  in, so following them never breaks either one's rules. (I-CB32)
- The kit's tools are to become part of Intent Manager instead of Python scripts in each
  project, so the kit no longer needs Python. The record's format stays as it is. The
  standalone intent-kit, usable without Intent Manager, may diverge and become
  incompatible; no parity is kept, since it is a halfway step toward what Intent Manager
  embodies and may become obsolete. Sessions are recorded and intent kept only where
  `imgr` is installed; `imgr` is the preferred way to work, not a requirement. Without
  it, an integrated kit's CLAUDE.md still points at the kit, but the chain is partly
  missing, and that must cause the agent no problems: the rules have it check for `imgr`
  and, finding none, attempt no transactions on the record, the hooks (session and
  commit) quietly do nothing, and the person is told that `imgr` is the preferred way
  to work. Reading the kit stays allowed and is a benefit, with low expectations, as
  with a separate kit, where nothing points to it but an agent may find it and judge it
  informative. How the person is told is open, as long as they are told even when
  `imgr` is missing. A repository whose kit files were written by a newer `imgr` than
  the one installed is noticed and said so, not half-worked. Existing projects set up
  with the Python kit are converted by an `imgr` command that swaps the tools and hooks
  for `imgr`; their record stays as it is. It builds on both kit layouts, integrated
  and separate. (I-GWQ9, I-AXBX, I-ANDC) The guides in the kit's folders are machinery
  too and are swapped with the tools and hooks, while the content is left untouched.
  (I-H13T)
  The reimplementation stands on its own: its tests hold it to conditions of its own, not to
  matching the old Python or a frozen copy of its output. The parity kept is in coverage:
  the new tests hold `imgr` to at least everything the parity tests held it to, and then
  the old code and old tests go. This project's own kit keeps nothing of the Python kit.
  (I-3CW2, I-HXWN)
- Onboarding a new project, integrated or separate kit, may use the kit's markdown files
  embedded in the `imgr` executable, so setup needs no external source or download. This
  is onboarding work, apart from the layout and the move from Python. (I-AXBX)
- A project added to the hub without a kit can be onboarded from within its steward, which
  is already a Claude Code session in the project's folder, rather than in a separate
  Claude Code session the owner runs. Documentation in the UI telling the owner to run
  Claude Code separately is the fallback, and seems unnecessary. (I-6DW4) The onboarding
  questions are asked and answered in the steward chat. (I-8EWP)
- Work items live on a server, not as data in the project's git repository, because git
  isn't built to coordinate that way, especially across machines. (I-4NF9)

## How it's built

- **American English.** The project's documents, code and UI use American spellings, not
  British ones, so no British convention takes hold and spreads through what agents
  write. (I-TZMG)
- **A clean sheet.** The owner's earlier tools (raymond, beads_server, backlog_manager)
  illustrate ideas; they aren't dependencies and shouldn't bias the design. The owner
  won't fork T3 Code, but will take ideas from anywhere. From Jeffrey Emanuel's Flywheel,
  perhaps only the Agent Mail idea plays a part. (I-V885, I-4NF9, I-Z2Z5)
- **Goals, not a state machine.** Modern agents do better given a goal and left to drive
  to it than stepped through a finite state machine of prompts. (I-V885)
- **Claude Code CLI on the back end**, with `claude -p` or a virtual terminal. This is of
  high importance: the subscription is only usable within Claude Code, and the token
  price is vastly different. Depending on `claude -p` is fine, because it goes through
  Claude Code and doesn't take OAuth tokens. (I-ANND, I-PKWE)
- **Claude only for now.** The architecture should allow other providers later; adding
  them now would be premature. (I-4NF9)
- **A browser UI, with the hub as its back end.** Go is fine. Between server-rendered
  HTML and a single-page app there's no strong opinion, except to keep it simple.
  (I-2X5C, I-NY4J) Plain JavaScript rather than htmx for live updates, and the UI's forms
  call the hub's operations directly rather than through the REST API. (I-HHXT)
  The web UI has a light mode and a dark mode, and a switch that overrides the operating
  system's setting, so either mode can be viewed whatever the system is set to. (I-7XDT,
  I-1PDX) The switch shows icons, ☀️ for light, 🌙 for dark and 🖥️ for following the
  system, in keeping with the other icons at the upper right. (I-Z5K4)
  The navigation stays within reach on every page, as a sidebar or a bar fixed at the
  top, so moving between the steward chat and the inbox and work items doesn't mean
  scrolling back up a long chat. (I-QHX4)
  The steward chat and the rest of the UI sit side by side, because the owner keeps
  needing the inbox while talking to the steward: the steward is always visible on the
  left, and the right side switches between Inbox & work and Projects & settings. The
  two halves start about evenly split, the owner can drag the divider to
  change the split, and each half scrolls on its own. (I-G0WG, I-KYDV) When the window is
  too narrow for both, tabs switch between the steward and the others. (I-KYDV)
  Inbox & work is the main dashboard, where the owner sees what is running: every run
  shows there, a global audit included, and only the steward's turns are the exception.
  (I-9JXD)
  Pages update live without interrupting the owner: an update doesn't wait for the owner
  to stop typing, and doesn't disturb what they're typing or the images they've
  attached. The owner doesn't expect many tabs to be open, so a held-open connection per
  tab may be fine; if too many tabs would degrade the UI, a warning to close some is
  better than poor behavior with no visible reason. (I-5JSM) An update must never
  move focus or do anything else that could turn the owner's typing into an
  unintended action, such as submitting a form. Updates are targeted, single-page style,
  instead of refreshing the page, and the owner expects the number of connections not to
  be a problem in practice (I-4R2J). They arrive over server-sent events, one stream per
  browser (I-8S19).
  An indicator in the UI, perhaps a robot icon at the upper right, shows whether any
  Claude run is going on, and so whether the hub is safe to stop and restart. (I-HCAP)
  A stop button at the upper right, perhaps 🛑, is a toggle: while it is on, runs already
  going finish, but no new runs start, except the steward's. It lets the owner restart
  the hub without interrupting any `claude -p` run, rather than waiting for a queue of
  items that wait on each other to drain, and lets the owner wind down the running
  Claude instances on any project without aborting them. The stopped state survives a
  restart: the hub comes back up still stopped, and the owner toggles it off to resume.
  (I-07X2) It covers the whole hub, every project, and holds every kind of new run
  except the steward's, commits and resumes after an answer included. Its tooltip says
  what clicking it will do in either state, stop new runs or stop holding them back, so
  someone new isn't left to read the dimmed and undimmed icon. (I-GS0B)
  The UI has no form for adding a work item: the only way a work item is created is
  through the steward. (I-VEWZ)
  The inbox can show a question shortened at first, but the owner can always expand it
  to the full text, with Markdown rendered, to answer it. (I-GEZ7)
  The inbox is split into collapsible sections by kind: questions, held items, proposals
  to approve, decisions made on the owner's behalf (Decided for you, which is part of the
  inbox rather than a tab of its own), items blocked or waiting, and done work waiting to
  be committed. Each section's header shows how many items it holds, also while
  collapsed, and an empty section isn't drawn at all, since most sections are empty most
  of the time. The owner collapses what they don't want to deal with yet; the browser
  remembers it, and a collapsed section stays collapsed when new items arrive. (I-N4R2,
  I-MDVN)
  The inbox is semantic: it holds what the owner can act on by addressing the items
  themselves. An item simply waiting its turn, on a prerequisite or on files another
  item holds, isn't in it; it stays on the work list. Nor are items held back by the
  owner's stop on new runs or by the quota throttle, which are mechanical and not
  resolved through the items. An item waiting on something that will never complete
  because of a failure (a prerequisite that failed, was stopped or was dropped, or files
  held by an item that failed) is in the inbox, since it needs the owner to resolve it,
  as is one blocked by an item that waits for the owner, and a deadlock. (I-CDHZ)
  A work item can have prerequisites: other work items, any number of them, entered by
  their identifiers in the UI. A proposed item allows adding and removing them; an item
  approved while a prerequisite isn't done waits until it is. Removing a prerequisite
  added by mistake is allowed beyond the proposed state too, for instance while the item
  waits on it. (I-DSX3) A prerequisite counts as done once its work is committed, so an
  item never starts on code that hasn't landed. Prerequisites can be added to any item
  that hasn't started yet, a waiting one included. An item waiting on a prerequisite that
  has failed, been stopped or been dropped shows in the inbox, since it would otherwise
  wait forever. A prerequisite on the item itself, on an unknown identifier or an item of another
  project, or one that makes a loop, is refused.
  The steward can set prerequisites when it proposes an item, for the owner to see before
  approving. An item's page shows what it waits for and which items wait on it, and a
  worker's brief lists the prerequisites its item came after. (I-XEWB)
  An item waiting on a prerequisite is waiting to start, like one waiting on overlapping
  files, with the reason shown; there is no separate state for it. (I-FHHV)
- **The hub's interface is a REST API**, described by OpenAPI metadata that comes with
  the API so it can't get out of step with it. The hub is already a web server, and a REST
  API would allow use across a VM boundary. (I-43D4, I-F74Q)
- **Agents reach the hub through a thin command-line client**, which translates between
  the agent and the REST API. Agents don't call the REST API directly, and the hub's
  tools are not an MCP server: the owner is not keen on MCP compared with the other ways
  tools can be used. (I-9TVS, I-F74Q)
- **Runs on Windows without a VM**, with one or more VM components as the work needs: the
  UI can stay on the host while a worker runs in a Hyper-V Windows VM. (I-V885, I-2X5C,
  I-2CS7)
- **One application.** The work-item server, parts of raymond and the ideas behind
  backlog_manager roll into it, with more added. The usage monitor (trayapp) stays a
  separate application. (I-2CS7)
- **Auto mode, not skipped permissions.** Any command auto mode flags as dangerous is
  rejected. (I-2CS7) A model that doesn't support auto mode is not permitted, and that
  holds for any future model too. (I-ZBMS) The hub confirms auto mode on every turn and
  every resume, looks for blocks itself because a block doesn't show up as an error, and
  never answers a blocked worker with "try again" on its own: only the owner's actual
  answer goes back. (I-H7N9, from E-E79Q) A rare auto-mode refusal shouldn't stall a
  queue of work, so each work item gets one automatic continue in its life: the same
  "the block stands, carry on" the owner's Continue sends, used only for an auto-mode
  refusal and shown in the item's history and the digest; a second refusal goes to the
  owner as before. (I-AGV7)
  A finished item shouldn't be held by its own worker's cleanup, such as killing
  processes by name, which auto mode rightly refuses because it could end the owner's
  own programs, the hub included. (I-SC6M) The fix has to work for any project's work,
  not only for testing the hub. (I-1R6D) An audit is part of its work item, so what it
  leaves running is ended the same way, as a backstop for an agent's mistake. (I-BKP3)
  The steward is different: it can start
  long-running servers that outlive its turn (I-3RRX), but not the hub: everything the
  hub starts ends when the hub stops, so nothing lingers or piles up. (I-0DGK)
- **File reservations are advisory.** They operate through the cooperation of the agents,
  not through a mechanical mechanism such as a hook. (I-MW5P, I-GH7J)
  A work item waiting for a file another worker holds shows as blocked, not running, so
  a deadlock, or a guard-stopped item holding a file that's needed, can be seen. (I-79DD)
  To prevent deadlock, each work item first estimates which files it will touch, before
  doing anything and before reserving any file. It then has two levels of claim: files it
  expects to claim and files it has actually claimed. If its expected files overlap another
  running item's, or any current reservation, it waits for those items to complete. This
  serializes work to some degree, and that is intended. (I-76GF)
  An item that finds it needs a file outside its estimate adds it and goes on if no one
  else expects or holds it; otherwise it waits only if waiting makes no cycle, and is held
  for the owner if it would. A held or parked item's expected files keep blocking others.
  Waiting for an item to complete means waiting until it has ended (done, stopped or
  failed). (I-CRHT)
  An item that is still waiting to start holds no claim: its expected files don't stop a
  running item from claiming them, so waiting doesn't make a needless deadlock. When what
  it waits for ends, it checks the claims again before starting, and waits on whoever
  claimed its files in the meantime. (I-F97Q)
- **A destructive-command guard, re-implemented from Jeffrey Emanuel's DCG.** As much of
  DCG as possible is re-implemented and integrated into the tool, with no hybrid of a
  separate Rust program and no outside dependency. (I-GH7J) A poor version of pattern
  matching is not wanted: a guard that implies safety that isn't there can make the whole
  system less safe. (I-DYV8) DCG's license is treated as MIT. (I-EFZ4) Its rider is read as
  aimed at AI labs building DCG's ideas into their own products, not at a third party using
  Claude Code for their own tool. (I-NDC3) DCG's rules are ported, as many of its rule
  packs as fit. When the guard can't parse a command it blocks it and holds the work
  item. (I-5DAC, I-9VVC) N-0TBB describes DCG. A switch on the settings page turns the
  guard on or off for every project, taking effect immediately if possible. (I-GEAK)
  The guard is off by default. DCG was made before auto mode, for agents that either
  skipped permissions or ran in a sandbox; with Claude's auto mode as the backend it is
  mostly redundant. It is kept, switched off, for harnesses or models that have no auto
  mode or equivalent. (I-6PKP, I-DDS6) Every page shows the guard's state as a padlock at
  the upper right, next to the robot: locked on green when the guard is on (I-R2F1), and
  unlocked, plain and muted with no red, when it is off, since off is the normal state.
  (I-6PKP, I-DDS6)
  When on, it is tuned against the commands that actually appear in the project's
  recorded sessions, so commands real work uses aren't blocked; auto mode is the main
  filter and the guard a backstop for the few things auto mode might miss. (I-JP7D)
- **Session retention is assumed to be machine-wide.** It is treated as a current bug in
  Claude Code and not tested further: retention is set at the user level and never at
  the project level, and that is this tool's posture. (I-XHX9, I-GH7J)
- **A worker is the thing with an identity.** It owns the claims on work items and the
  reservations on files, and it is not exactly a session: it picks up a work item and
  works on it, possibly across several sessions. Like the named agent that claims a bead
  in beads_server, its identity is not a session, but it lasts only for one work item
  (below). "Worker" means only this; one execution of the Claude Code
  process, from launch to exit, is a "run". "Thread" was set aside: it leaves unclear whether sessions and subagents
  are inside it, and it usually means a dialogue between people. (I-MW5P, I-DYV8, I-5P52,
  I-8BN4, I-C36J)
- **A worker takes one work item and ends with it**, when the item is done or given up. A
  later attempt at the same item is a new worker, so the history shows both: each starts
  with a fresh context, and a lasting name would suggest a memory that isn't there.
  (I-A25N)
  A worker's token is cleared when its item ends. (I-NAQ0)
- **Every worker reviews its own work** as part of its process, with the owner's own
  prompt: check the code for mistakes or a better way, without inventing problems, and
  fix what it finds. (I-25ZF) When a worker reports done, the hub sends that prompt, word
  for word, as a further turn in the same session; the item counts as done once the worker
  reports done after it. (I-BBGK)
- **A parked worker keeps its work item and its reservations**, shown as parked, because
  it may have uncommitted edits in the shared checkout. The steward or the owner can
  release them. A crashed worker is treated the same way, shown as interrupted, until
  the hub resumes it or the owner releases it. (I-A25N)
- **An outside Claude Code session can reserve files but not claim work items**, since
  code changes outside the hub aren't meant to happen. Its reservations expire after
  inactivity, because the hub can't see whether it is still alive. (I-A25N)
- **The hub listens only on localhost.** (I-VWN3)
- **The hub's database is local**, not kept in git or shared. It is inner work, like a
  developer's thinking about how to implement something; merging several people's
  in-flight plans is not advisable. Losing it is acceptable, like losing a compiled
  binary. (I-PKWE) A JSON state file is fine for it. It must not grow indefinitely: work
  items that are retired are deleted after some time goes by. (I-HHXT)
  Alongside that expiry, not replacing it, the UI lets the owner see what the hub keeps
  and trim it by hand, by date or item by item, because what falls within the expiry
  window may still be large, or the owner may want to trim before it expires. A warning
  icon shows when the size passes a threshold set large enough, perhaps 200 MB, that it
  isn't triggered often. (I-M0Y9) What matters is that storage doesn't grow
  indefinitely without the owner knowing: chats, steward turns and their logs are kept
  until the owner trims them, and the warning is what keeps their growth from being
  silent. (I-MDBJ)
  The list of work items doesn't grow without end on screen either: an ended item (done,
  stopped, failed and so on) can be archived, and a checkbox shows or hides archived
  items. (I-XCM4) The archive control fits the table without making its rows taller.
  (I-2JJ7) When the hub has only one project, the work item table has no project
  column. (I-PRM8)
  The project list may grow large, so each project can be shown or hidden. A hidden
  project is left out of the list of stewards to pick from, and its ended work items
  are left out of the work item lists, archived or not, so they needn't be archived to
  get them out of the way. Hiding only clears clutter: a hidden project's active work
  items and inbox items still show, and while it has any it stays in the steward list.
  The switch is a selection on the project's row; hiding the project whose chat is open
  leaves the chat open; and one shown project counts as one project for leaving out
  the project column. (I-54Q1, I-FGJM) "Archive all ended" is a convenience for clearing
  the current view, so it archives only the ended items shown and counts only those:
  whether an item is archived may mean it still needs review, and a hidden project's
  items are left as they are. (I-PA82)
- **The worker model is an option the tool provides**, not fixed; Sonnet by default.
  (I-HHXT)
- **How many runs go at once is a setting** on the settings page, changed while the hub
  runs. It only gates new runs starting: raising it can let waiting items start, and
  lowering it doesn't stop runs already going. (I-AVA3)
- **Workers don't decide when to commit.** (I-HHXT, I-FFT4) They don't commit eagerly,
  since the hub directs a final independent review first. When the hub decides it's time,
  it directs the worker to commit, and the worker makes the commit. (I-FFT4)
- **The hub commits each work item's files when the item is done**, perhaps at the moment
  its reservations are released, since the reservations say which files are the item's.
  Committing per item is an option the owner can turn off, so that several items are
  grouped and committed by hand from the UI. A commit that spans several items and
  sessions lists every session that contributed to it, worked out by the commit task.
  (I-GBXE) Committing per item is on by default and set per project. (I-JH6P)
  Whether it's on or off, the owner can start a commit by hand, to pick up files the
  items' own commits missed (I-1R68), but only while no runs are working, because files
  could change in the middle of the commit. While runs are working, the UI shows the
  commit button disabled with the reason beside it. (I-Y0ZD)
  The commit makes its own judgment about changes outside the item's reservations
  rather than asking the owner, who isn't in a position to judge: where the context is
  there, it can commit just the part of a file the item changed. (I-JH6P)
  An item's commit runs as soon as the item is ready for it, not after the other runs
  going at the time, because those may change the files meanwhile: it isn't held back by
  the limit on how many workers run at once. (I-WGE3)
  It doesn't need to wait for other runs, because it is aware of the reservations and
  commits mostly only the files its item reserved. (I-Y0ZD)
- **Named with a dash**: `intent-mgr` for the folder and the tool. One convention,
  adopted early. (I-XG5R, I-XD7S)

## The owner's part

- **The owner's authority.** The browser gets it from a link the hub prints when it
  starts, held as a cookie, with no extra password or token to type (I-FEZJ). The hub
  writes the owner's token to no file, so an agent on the machine can't pick it up and
  act as the owner. That is protection enough: the hub doesn't guard against agents
  reading the browser's cookie store, captured console output or the hub process, and
  doesn't run agents as another user or add command-guard rules for it. (I-1RZ7)
- **Tray mode on Windows.** Besides the console mode, the hub can run as a tray app with no
  window or console, modeled on the usage dashboard's tray app. Its "open" menu item
  shows the UI in the app window (below); opening the owner's browser instead, by choice
  or when the window can't start, signs the owner in through a query parameter, a
  temporary key that expires quickly (I-A9AE, I-PETH), so the owner never
  sees a token and nothing touches the clipboard; the owner works in the UI, not the
  command line, so tray mode gives no token for owner commands. Popups can say when the
  owner is needed. It is started on demand, not at sign-in: unlike the usage dashboard,
  which tracks quota all the time, Intent Manager runs when it is used. (I-JYAQ) Two batch
  files in the repository, described in the README, make that easy: one rebuilds and
  restarts the tray app, and a plain one starts it, for a double-click or a shortcut with
  no arguments. (I-K5K0) The icon
  is a square cut into three horizontal layers with small gaps, like stacked flat boxes, in
  a medium-dark green. (I-HSJ5) The top layer shows the inbox, the middle the steward and
  the bottom the workers: the top has tiers of severity, red for what brings a popup
  (a question, a held or parked item), yellow when what waits brings no popup (proposals,
  decisions made on the owner's behalf, items blocked or waiting to be committed), and
  green when nothing waits (I-PAP8); the middle is yellow while the steward runs; the bottom is
  yellow while any agent other than the steward runs, audits included, and green when none
  does, or gray when none runs only because the owner's stop or the quota throttle holds
  back work that would otherwise run; the middle layer is green while the steward is
  idle, and only the bottom layer turns gray. (I-SHR9, I-WGPA, I-XC3W)
- **An app window.** The UI gets a normal application window in place of a browser tab,
  using the platform's own web view (WebView2 on Windows, as Tauri does) rather than
  shipping a browser of its own as Electron does. The same code should carry over to
  Linux and Mac applications with a few minor platform-dependent tweaks, or none. A
  platform-native rewrite of the UI is not on the table, and the hub doesn't become a
  Tauri application: Tauri is only a point of comparison. (I-H6GE) The window's platform
  calls are written in the project rather than taken from a library or framework, if
  each platform's share is a few hundred lines as Windows' is expected to be; "no outside
  dependencies" isn't a hard rule, but here the alternative isn't too painful. (I-5VH0)
  Like the Windows Task Manager, clicking X quits the application, and the tray menu
  offers Quit too; either one, while runs are going, warns the owner and offers to keep
  running or to quit anyway and end the runs. A setting, "close when minimized", makes
  minimizing hide the window from the task bar so it shows only in the tray; with it off,
  a minimized window stays in the task bar like any other application. (I-H6GE, I-5VH0)
  Windows comes first (I-PETH). There the window starts WebView2 through the runtime's own
  loader entry point, undocumented but needing no extra file, rather than shipping
  Microsoft's loader DLL; when WebView2 can't be started (the runtime missing, or that entry
  point failing), the hub falls back to opening the owner's browser with a message; and the
  quit warning is a standard Windows dialog, as the tray's Quit already uses. (I-PETH, E-VA59,
  N-FQSC)
- **Escalation.** When an agent deep in implementation reaches a significant choice with
  no guidance from the plan, spec or intent, there is a path to escalate to the owner's
  inbox. The answer flows back down as changes to intent, spec and plan, and the agent
  continues on its work item. (I-Z63A) The answer, like an overturn of a provisional
  decision, is judged like a chat message: it is intent only when it says something
  about the product, not when it is a mundane, mechanical answer. (I-P4RS) Whether the agent stops depends on the choice: one
  that others will build on, or that destroys data, stops it until the owner answers;
  small internal choices are decided provisionally, for the owner to confirm later.
  (I-4XFH)
- **Letting held work go on.** When a work item is held, for instance by the command
  guard, the owner lets it go on from one box with one button; leaving the box empty is
  the same as continuing with no instructions. (I-8FYT, I-D0CZ, I-S9GS) What the owner
  writes there is like their words to the steward: not intent by default, and almost
  never worth recording as intent. The steward judges it from what is said and its
  context, and the box doesn't say the words are recorded as intent. (I-S9GS)
- **Reviewing behavior, not code.** In the best case the owner only reviews behavior:
  reading a short summary report of how well the implementation went, and using it to
  decide whether to push or hand off to more scrutiny. (I-NY4J)
- **Acceptance checks.** The agent poses them and only the owner approves them. (I-NY4J,
  I-5DAC)
  Before approving, the owner gets a proposed item changed by asking the steward in the
  chat: the steward can revise its goal, checks or title until it's approved, and the
  item's history records each revision. A proposed item that isn't wanted can be
  dropped, from the UI or by the steward with a reason. The item page says, beside the
  approve button, that changes are asked for in the chat. (I-2AGK)
  Near the top of an item's page, a progress line shows where the item is in the whole
  process, like a delivery tracker: proposed, approved, files checked, work, review, audit,
  commit, done, with a pause or an ending shown at the step it happened. It stays off the
  inbox, where it would be clutter. (I-VYT7)
- **The steward.** The owner talks to a top-level chat agent, the steward. (I-5DAC) It runs
  on Opus by default, changeable in settings like the worker model. It edits the vision,
  requirements and decisions directly and commits them, and never edits the owner's
  intent entries. It proposes work items and their acceptance checks. (I-5DAC)
  The hub checks that committed intent entries stay as they were, so an accidental edit
  by the steward or a worker is refused or flagged rather than left unseen. (I-F3WJ) The
  same goes for an entry added by hand: one in the steward's commits that didn't come
  from capture, or one in a worker's commit that the hub didn't write. (I-F3WJ, I-QG29)
  A new intent entry and the vision and requirements updated from it land in one commit,
  not a commit each, because they're tightly linked. (I-1XZX)
  The owner can paste images into the chat's text box, and they reach the steward.
  (I-GY1Z) Dropping an image on the chat attaches it too, and so does dropping a .txt or
  .md file, because attaching such files and talking about them will be wanted (I-V90G).
  Dropping anything else, or anywhere else, does nothing: it opens no window and doesn't
  leave the hub's page.
  Clicking an attached file shows it in a view over the whole UI, over both the steward
  and the other half, so it appears larger and easier to see, in the app window and the
  browser alike, rather than in a separate browser or application: it feels more
  integrated and self-contained. Clicking anywhere outside the view closes it, with no X
  or Close to find. (I-7BP6)
  Enter sends a chat message and Shift+Enter adds a line, as in other chat tools; a
  setting swaps that for Enter adding a line and Ctrl+Enter sending. (I-GGZZ)
  The chat acknowledges a message as soon as the owner sends it, before the hub has
  answered, so sending feels snappy even though the steward's reply takes time. (I-WYNM)
  Approving an item's checks is quick too, and shows that it is under way between the
  click and the item being accepted or refused. (I-2TWY)
  The owner can start a fresh chat with the steward, to save the steward's context. Past
  chats go to a list where they can be read and resumed. (I-GVWH)
  The steward side has a bar fixed at its top, the same height as the Inbox & work /
  Projects & settings bar on the right, so the owner can always see which project's
  steward they're talking to however long the chat gets. It says "Steward of" with a
  drop-down to pick the project, and a second drop-down of that project's past chats in
  place of the collapsible list. (I-SCHQ) The New chat button is in that bar too, so it is
  in reach after a long chat without scrolling (I-MWWC), made smaller if need be so the
  bar keeps its height and the layout isn't disturbed. (I-50AR)
  The steward can look through past chats on demand, when the owner refers to an older
  feature or chat, to see what they mean; past chats aren't loaded into its context
  automatically. (I-FEM2)
  So the steward stays current on the work, each of its turns starts with each work item's
  latest state change since its previous turn, alongside what else the hub reports. The
  first turn of a new chat has none; the steward asks for the state when it matters.
  (I-BDR1)
  The steward can flag a work item that new intent touches, saying how, and a worker can
  leave a note on its item for the record. (I-KDY8)
- **Quota pace, as an option.** The hub can be set to throttle its runs when the
  subscription's quota is being used beyond the owner's allowance, so the owner using the
  same subscription isn't starved. It's an option, not a hard requirement. (I-FH1N) The
  owner's usage dashboard already tracks the quota and offers a signal a process can use
  to throttle itself (I-4NF9). The hub asks the dashboard rather than tracking the quota
  itself, and follows the dashboard's own verdict, its slack release: "yes" means not
  throttled, "no" means new runs are held back. (I-EHCG, I-QGG7) What counts is the
  allowance the dashboard shows as its green zone, which the owner configures and which
  may allow a nonlinear amount of use, not the linear pace of its dashed line. (I-QGG7)
  While throttled, new worker runs and an item's code-review turn wait; runs already
  going finish, and the steward's turns are never held back. Commits always go through,
  because they're cheap and should be fairly eager. (I-7EDS) A worker's resume after the
  owner answers its question goes through too, as if the task were simply continuing:
  tasks aren't stopped mid-work for the quota, and a bit of overrun is expected. (I-YF83)
  So does a worker's resume after the owner replies to its held item. (I-HZW0)
  If the dashboard isn't running, nothing is throttled. An icon at the upper right shows
  the throttle's state: 🪫 when throttling is in effect, 🔋 when the quota isn't
  depleted, and hovering over it shows quota and pace information. When the throttle
  isn't configured, neither icon shows. (I-BR2R, I-8P4A)
  The hover text is broken into lines, so each window's used share and its pace sit
  side by side and read at a glance. (I-G4X0) The pace that matters is the allowed pace
  the green zone represents, not the linear expected pace (I-N2VA), and the hub uses the
  allowed pace the dashboard now reports for each window. (I-3MAM) The tooltip shows the
  fable_weekly window too, beside session and weekly. (I-NEAS)
  The icon's background warns before throttling: green while there's room, yellow when
  the quota is nearly depleted, red while throttled; the icon itself is unchanged by the
  warning. Nearly depleted means a weekly window (weekly or fable_weekly) is within 2
  percentage points of its allowed pace, or the 5-hour session window within 8. The
  tooltip stays as it is. (I-MZGP)
- **Work items can be moderately large** if each is a natural chunk of work, even though
  that may leave fewer independent tasks to run in parallel. (I-NY4J)

## Assumed and deferred

- The founding design carries the earlier conversation, so new sessions don't go over it
  again. Its light annotations only tell what the owner said from what was suggested, and
  needn't be exact: intent will change as the project learns. (I-PKWE)
- Resuming parked sessions is assumed to work as well after many days as at once,
  provided sessions are kept long enough. The terminal escape hatch is deferred for quite
  some time, and usage from a VM until the system works locally. (I-GH7J)
- Mac and Linux app windows are deferred until one of them is wanted. Without a C
  compiler they need a small outside loader library (`purego`, and a D-Bus library for a
  Linux tray); with one, cgo. Which is decided then. (I-PETH, N-FQSC)

## Keeping the record in sync with the work

- Work done outside the tool, an imperfect recording, a misreading of what was done or
  an aborted session can each leave the vision, requirements and the rest out of step
  with what was built. A housekeeping process brings them back into sync so the steward
  can be used with everything lining up; fixing the process matters more than fixing one
  round of documents. (I-04J9, I-YK7Z)
- A marker in git saying where things were last in sync isn't enough, because drift has
  too many causes. Drift is found by an in-depth analysis of the current state against
  the documents: not exactly a code review, but an audit or validation of the content.
  Its findings are the input to a reconciliation that fixes the discrepancies. The two
  may turn out closely related. (I-YK7Z)
- The tool (the steward or the hub) is responsible for the audit and the
  reconciliation, because Claude Code on its own, or another agent or process working on
  the repository, won't have the same rigor or the same rules for what counts as
  reconciled. (I-YK7Z)
- Entries in the intent log that aren't intent (process direction with no bearing on the
  product) can't be removed, since the log is append-only, but nothing should rest on
  them. The audits find what cites them, so the citations are cleaned up on an ongoing
  basis rather than once. (I-Q375)

## Cutting over to the steward

- This project moves from plain Claude Code to working through the steward in the UI
  once reconciliation is built into the tool. (I-04J9, I-YK7Z)
- How workers' changes land doesn't need to change for the cutover: workers can keep
  working in the project folder, perhaps with a small extra step for this project, such
  as copying the executable somewhere to run it from. Branches and worktrees may come
  later, but aren't shown to be needed yet. (I-YK7Z)
- After the cutover the steward is expected to be rough at the edges and to have
  defects; using it is how they're found, and they become feedback to improve it.
  (I-YK7Z)

## Milestones

- A milestone is a fairly large chunk of work, defined well enough to build autonomously
  without stopping to ask the owner questions along the way. (I-VVZK)
- The first milestone includes a basic web UI that wraps what the command line does.
  (I-G4SX) The command line returns quickly: `imgr run` shows a run once rather than
  staying open to follow it, which the UI does live. (I-8N1W)
- The second milestone is the steward chat and the command guard, built together in one
  go. (I-5DAC)
- Their outlines are in the founding design, section 7. What is built is marked in the
  requirements, not here.

## Open questions and tensions

- **Images in the intent record.** An intent entry is the owner's words, in a repository
  meant to be publishable. When a message captured as intent carried a pasted image,
  whether the image belongs in the entry, and how, is open (I-GY1Z). The same goes for an
  attached .txt or .md file (I-V90G).
- **Intent rolling forward, against the kit's branch rule.** The intent-kit rules
  generated into this repository say a change is its intent, spec and code landed
  together, that entries travel with their branch, and that an abandoned branch takes its
  intent with it. The owner has moved away from that for their own work (I-Z63A, I-W4BT).
  The kit hasn't changed. The owner finds the kit's rules contradictory as they stand
  (under Backplane, for instance, intent goes straight to main while other work stays in
  a worktree) and expects to change the rule after more discussion of collaboration
  (I-VVZK).
- **What a push looks like in history.** This is an option of the tool, not one rule
  imposed on everyone who uses it: a branch merged back, a tag that moves forward, linear,
  squash, or something else (I-VVZK). Which one this project uses is still open, and the
  owner is conflicted (I-W4BT, I-V6FZ). A squash keeps the history simple, but many
  commits in one push may not be a big deal. A tag, or a branch merged back, could mark
  the checkpoint where everything is consistent; a merge commit would contravene the
  owner's preference for linear history. (A squash would also have to keep the link from
  commits to the sessions that made them, which is how this project keeps its record, not
  something the owner said.)
- **How people work concurrently.** Two cases need working out (I-VVZK): several people
  on separate computers, each with their own work tracking, landing as pull requests; and
  one person running several features at once. For the second, whether branches are
  recommended, or the workers share one working folder and coordinate through
  reservations, running in parallel or one after another depending on whether they touch
  the same files. The owner leans toward recommending a way of working without worktrees,
  because of how intent is handled, but called that a separate conversation.
- **Where experiment findings go.** The owner placed the experiments outside the intent
  and design work, "or maybe it goes into lessons" (I-PKWE). The experiments layer is on
  here, so the default is one experiment entry each, with a lesson where one is learned.
- **Claude Code outside the tool.** A change spans intent, spec and code, which points to
  code changes made directly in Claude Code not being accepted (I-4NF9). Stopping such
  sessions can be advisory, not a hard block (I-DYV8). What the advice consists of is
  open. This project itself is still built in plain Claude Code.
- **How the audit and reconciliation work, technically.** The two halves are settled
  (see *Keeping the record in sync with the work*); how each operates is still to be
  elaborated. (I-YK7Z)
- **First kind of project.** All kinds, or a narrower first target (I-4NF9).
- **Setting up a separate kit.** Whether the hub creates the separate kit repository
  and its exclude line when a project is added, or the owner sets it up by hand, is open.
  So is whether the hub-only mode stays for a project with no kit at all, now that a
  separate kit is the way to work on an upstream that doesn't carry one (I-TXT9).
- **Parallel work.** Agent-launched tasks might not work well in parallel without the
  tool's own version of Agent Mail (I-NY4J). Advisory file reservations are settled
  (I-MW5P, I-GH7J); whether agents also need to message each other is open.
- **A guest session's identity.** How an outside Claude Code session gets a stable
  identity for its reservations, and how long they last without activity, is open
  (I-A25N settles only that they expire). The owner isn't yet sure why an outside session
  needs an identity at all (I-VVZK).
- **Linux.** Running in a Linux container or driving a remote server is acceptable to the
  owner (I-4NF9), but not needed while the tool runs on Windows without a VM (I-2X5C).
  Whether Linux runners matter is open.
