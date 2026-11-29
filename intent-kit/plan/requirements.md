# Requirements

Current projection of the [vision](../intent/vision.md) into checkable statements.
Current view only: no history sections. Each item cites its source. Numbers come from
the owner's words where they gave one; where the vision is vaguer, the requirement says
so instead of inventing a number. A new requirement's identifier comes from
`python intent-kit/tools/entry.py id R` (R-K7QM), never made up. Identifiers are stable: a
requirement keeps its own when others are added or removed. Requirements are written as the consensus and name no one;
where people's intent differs, the vision's open questions say who holds each view.

**Firmness:**
- **hard:** the project fails if it doesn't meet this.
- **target:** aimed for; missing it needs a reason and the owner's agreement.
- **expectation:** the owner's expected or hoped-for outcome, explicitly not a hard line.
- **illustrative:** an example the owner gave to make the idea concrete. Not a requirement;
  listed so it isn't mistaken for one.

**Status** follows each requirement: *built*, *partly built* (with what's missing), or
*not yet implemented*, so intent that runs ahead of the code reads as roadmap (I-V6FZ).
Statuses come from an audit against the code, not from what a session believes it did.

## Milestone 1: one worker, end to end

*Built, with the gaps marked below.*

Scope from the founding design, section 7 (I-VVZK, I-G4SX). It is built without stopping
for the owner's questions (I-VVZK); small choices are recorded as provisional decisions.

- **R-2JT9** (hard) The hub drives Claude Code CLI headless (`claude -p`, stream-json)
  on Windows, without a VM. (I-ANND, I-2X5C; E-BRWF)
  *Status: built.*
- **R-RCWK** (hard) The hub offers a REST API whose OpenAPI description is generated
  from the code, and agents reach it only through a thin command-line client, the hub's
  own binary `imgr`. No MCP server. (I-43D4, I-F74Q, I-9TVS; E-GNFJ)
  *Status: built.*
- **R-PNKX** (hard) Every worker runs in auto mode, checked on every turn and every resume
  (each start-up event, and any status event that reports a mode); a run that doesn't
  report auto mode is stopped and the work item held for the owner. A
  model without auto mode is not used. (I-2CS7, I-ZBMS, I-H7N9; E-E79Q)
  *Status: partly built: only the start-up event is checked; a run that never sends one, or a status event reporting another mode mid-run, isn't caught.*
- **R-SP1X** (hard) A refused tool call is a block, not an error: the hub records it and
  holds the item for the owner, and never retries on its own. (I-H7N9; E-E79Q)
  *Status: built.*
- **R-KA7S** (hard) Every worker reviews its own changes before its work item counts as
  done, using the owner's review prompt in I-25ZF word for word, and fixes what the review
  finds. The hub sends the prompt as a further turn in the same session when the worker
  first reports done, and the item ends only on the worker's report after that turn.
  (I-25ZF, I-BBGK)
  *Status: partly built: the review turn is sent, but the worker isn't told to report
  again after it, so an item can end up held with "no report" (W-H3TW).*
- **R-8C50** (hard) A worker's blocking question returns at once; the worker stops, the
  item is parked, and when the owner answers, the same session is resumed with the
  answer. (I-Z63A, I-GH7J; E-GNFJ, E-S6F4)
  *Status: built.*
- **R-XHF6** (hard) The owner's answer is recorded verbatim as an intent entry, with the
  question it answers, before the worker gets it; an answer that can't be recorded isn't
  sent. A project without intent-kit keeps answers in the hub only, with a note saying so
  (D-5J0K). (I-Z63A, I-VE32, I-HHXT; E-QF07)
  *Status: built.*
- **R-ZDAP** (target) The goal packet carries the work item, the full text of the
  requirements it cites, the project's decisions, the escalation contract, and a tool
  section generated from the client's help text, and starts with a tag marking it as
  the hub's. (I-4XFH; E-S6F4, E-QF07)
  *Status: built; past 30,000 characters the decisions go in as a list of files to read (provisional, D-PM95).*
- **R-N5Z8** (hard) Which escalation a choice gets depends on the choice: one others
  will build on, or one that destroys data, stops the worker; small internal choices are
  decided provisionally and listed for the owner to confirm. (I-4XFH; E-S6F4)
  *Status: built.*
- **R-Y7YQ** (hard) Work items are held by a worker, an identity that takes one item and
  ends with it; file reservations are advisory, held by workers, kept while a worker is
  parked or interrupted, and released when its item ends. (I-MW5P, I-8BN4, I-A25N,
  I-GH7J)
  *Status: built.*
- **R-G0KR** (target) A worker's token is cleared when its work item ends, so the hub no
  longer accepts it; a worker whose item had already ended when the hub starts has its
  token cleared too. (I-NAQ0, I-A25N)
  *Status: not yet implemented: an ended worker's token stays in the hub's state and
  is still accepted, across restarts.*
- **R-G9EB** (target) A work item waiting for a file reserved by another worker shows as
  blocked, not running, with the file, who holds it and that holder's own state, so a
  deadlock or a held item sitting on a needed file can be seen. (I-79DD)
  *Status: not yet implemented: the hub doesn't know when a worker is waiting for a
  file, and the item shows as running.*
- **R-TSNS** (hard) Before doing anything, and before reserving any file, a work item
  records an estimate of the files it expects to touch. If those overlap another running
  item's expected or reserved files, or any current reservation, it waits for those items
  to complete before starting; the first approved goes first. "Complete" means ended
  (done, stopped or failed), and a held or parked item's expected files still count. A file
  found later outside the estimate is added if no one else expects or holds it; otherwise
  the item waits only if that makes no cycle, and is held for the owner if it would.
  An item still waiting to start claims nothing: its expected files don't count against a
  running item's claim. When what it waits for ends, it checks the claims again and
  starts only if none of its files are claimed or expected by a running item; otherwise
  it waits for those too. (I-76GF, I-CRHT, I-F97Q)
  *Status: not yet implemented: items reserve files as they go, with no estimate.*
- **R-CVHE** (target) The owner can do everything from the command line or from a basic
  web UI on the same API: add a work item and approve its acceptance checks, read the
  inbox, answer, review the digest of provisional decisions, follow a run, and read the
  report. The UI does only what the command line does. (I-G4SX, I-NY4J)
  *Status: partly built: the UI follows a run live, while `imgr run` shows it once.*
- **R-FQ25** (target) The web UI has a light mode and a dark mode, and every part of it
  is readable in both. A switch in the UI chooses light, dark or the operating system's
  setting, overriding the system, and the browser remembers the choice. The switch's
  choices are icons: ☀️ light, 🌙 dark, 🖥️ follow the system. (I-7XDT, I-1PDX, I-Z5K4)
  *Status: partly built: the switch exists but its choices are the words Light, Dark and Follow system; an earlier audit found some status labels keeping their light-mode colours in dark mode, not rechecked since.*
- **R-N8PX** (target) Every page of the web UI shows whether any Claude run (a worker's or
  the steward's) is going on, so the owner can tell whether the hub is safe to stop and
  restart. (I-HCAP)
  *Status: not yet implemented: runs show only on each item's page and the chat.*
- **R-BRE9** (target) The web UI's navigation stays on screen however far a page is
  scrolled, so the owner can move between the steward chat, the inbox and work items and
  the other pages without scrolling back to the top. (I-QHX4)
  *Status: not yet implemented: the navigation is at the top of each page and scrolls
  away with it.*
- **R-5NJS** (target) A work item is created only through the steward: the inbox and
  work page has no form for adding one, and the hub offers no other way to add one.
  (I-VEWZ)
  *Status: not yet implemented: the inbox and work page has an "Add a work item" form,
  and the hub's API has an owner route for adding an item.*
- **R-36CG** (target) Each worker's transcript is copied into the project's private
  record after every run, including runs the hub ended. (I-QJMJ; E-QF07)
  *Status: built.*
- **R-57QK** (expectation) The hub listens on localhost only and needs no login. (I-PKWE,
  founding design 4.10 and section 7)
  *Status: built.*
- **R-SK68** (target) UI pages update live while the owner is typing: an update shows
  without waiting for the owner to finish, and leaves the text being typed, the cursor
  and attached images as they were. If the number of open tabs would degrade the UI,
  the UI warns the owner to close some rather than degrading silently. (I-5JSM)
  *Status: partly built: while any text box holds text the page doesn't update and shows "Updated. Reload", and reloading loses the draft and its images.*
- **R-G1CD** (hard) The owner's authority reaches the browser through a link the hub
  prints when it starts; opening it sets a cookie, and no password or token is typed.
  The hub writes the owner's token to no file, so an agent on the machine can't read it
  and act as the owner. Agents reading the browser's cookie store, console output or the
  hub process are out of scope. (I-FEZJ, I-1RZ7)
  *Status: not yet implemented: the owner's token is written to hub.json in the data folder, and the UI's forms take no token.*
- **R-25QW** (hard) The hub's state doesn't grow indefinitely: a work item that has
  ended is deleted from it, with its runs, questions, decisions and history, a set time
  after it ends, unless decisions made in it still wait for the owner to confirm them
  (D-5J0K). The time is the owner's to set; the default is a provisional choice (D-5J0K). (I-HHXT)
  *Status: partly built: ended work items are deleted, but chat messages, steward runs and their logs never are.*
- **R-M5ZB** (target) In addition to the automatic expiry (R-25QW), the UI shows what the
  hub keeps (chats, steward turns, ended work items, run logs, pasted images) with each
  one's size and date and the total, and the owner can purge selected entries one by one
  or everything of a kind older than a chosen date. Nothing in use is purged, and the
  private record is never touched. A warning icon at the upper right shows while the
  total is over a threshold, which defaults to 200 MB. (I-M0Y9)
  *Status: not yet implemented.*
- **R-QQZ1** (target) The owner can archive an ended work item (done, stopped, failed or
  otherwise ended). Archived items are hidden from the work item lists unless a checkbox
  to show them is ticked. Archiving changes nothing else about the item. The archive
  control fits the list without making its rows taller. (I-XCM4, I-2JJ7)
  *Status: partly built: archiving works, but the Archive and Unarchive buttons are full
  size and make their rows taller than the others.*
- **R-X38C** (target) When the hub has only one project, the table of work items shows no
  project column; with two or more projects it shows it. (I-PRM8)
  *Status: not yet implemented.*
- **R-53Y1** (hard) The worker model is a setting the owner can change from the command
  line or the UI, for the hub and per work item. (I-HHXT, I-ZBMS)
  *Status: built.*
- **R-99RZ** (target) A stop toggle at the upper right of every page (🛑). While it is on,
  no new run starts except the steward's turns, and runs already going are left to
  finish; turning it off lets waiting runs start again. The stopped state is kept across
  a hub restart: a hub stopped before it was ended comes back up stopped. It covers every
  project, and the runs it holds include commits and resumes after the owner answers or
  replies. Its tooltip says, in either state, what clicking it will do. (I-07X2, I-GS0B)
  *Status: not yet implemented.*
- **R-Y3DA** (target) The limit on how many runs go at once is a setting the owner can
  change on the settings page while the hub runs. It only gates new runs starting:
  raising it lets waiting items start at once, and lowering it stops no run already
  going. (I-AVA3)
  *Status: not yet implemented: the limit is set only by `imgr serve --max-workers`, at startup.*
- **R-3B5K** (target) The UI shows the steward chat on the left, always visible, and on
  the right a panel that switches between Inbox & work, Decided for you, and Projects &
  settings. The halves start about evenly split, scroll independently, and the owner can
  drag the divider between them to change the split. When the window is too narrow for
  both, tabs switch between the steward and the others. (I-G0WG, I-KYDV)
  *Status: not yet implemented: each is a separate tab.*
- **R-4KRE** (target) Workers use Git Bash as their shell, the hub's client is allowed by a
  permission rule, and long text goes to the client in a file. (I-89JY; E-GNFJ)
  *Status: built.*

## Milestone 2: the steward chat and the command guard

*Built, with the gaps marked below; its build choices (D-5PMA, D-9H1N) wait for the
owner's confirmation.*

Scope agreed in I-5DAC: the steward chat, the command guard, and the steward handling
what workers send up, built without stopping for the owner's questions.

- **R-V2RN** (hard) The owner talks to one steward per project, in a chat in the UI and
  with `imgr chat`. (I-5DAC, I-ANND)
  *Status: built.*
- **R-CT5X** (target) The owner can start a fresh steward chat, which starts the steward
  in a new session with a fresh context. Past chats are kept in a list, each readable and
  resumable; one chat per project is current at a time. (I-GVWH) The New chat button is
  near the bottom of the steward page, in reach after a long chat without scrolling up.
  (I-MWWC)
  *Status: built but not yet committed; the New chat button is at the top of the page.*
- **R-89EY** (target) The steward can list, read and search the project's past chats on
  demand, so when the owner refers to an older feature or chat it can find what they mean.
  Past chats aren't loaded into its context automatically. (I-FEM2)
  *Status: not yet implemented: listing and reading chats is open to the owner only.*
- **R-A4XN** (target) The owner can paste images into the steward chat's text box in the
  UI, and the steward receives them with the message. (I-GY1Z)
  *Status: not yet implemented: the chat takes text only.*
- **R-PMNJ** (hard) The hub keeps each chat message exactly as the owner wrote it. An
  intent entry made from chat is written by the hub from those stored words, never
  retyped by the steward; the steward only chooses which messages state, refine or
  change intent, and which of its own words they answer. (I-5DAC, I-VE32)
  *Status: partly built: the hub side is built, but the UI's forms take no token, so an agent on the machine could post to the chat as the owner.*
- **R-5PVE** (target) The steward keeps the vision, requirements and decisions current
  and commits them through the kit's tools. It never edits an intent entry. (I-5DAC)
  *Status: partly built: never editing an intent entry rests on the steward's instructions alone, and it has no command for recording a new decision.*
- **R-B11Z** (target) A new intent entry and the updates to the vision, requirements and
  decisions made from it land in one commit, not one for the entry and another for the
  documents. (I-1XZX) The change is made in this project's copy of intent-kit and,
  independently, in intent-kit itself. (I-RMSW)
  *Status: not yet implemented: each capture commits its entry at once, and the documents follow in a second commit.*
- **R-T91M** (hard) The steward proposes work items with acceptance checks; only the
  owner approves the checks. (I-5DAC, I-NY4J)
  *Status: partly built: the API is owner-only, but the UI's approve form takes no token, so an agent on the machine could approve checks.*
- **R-YHG0** (target) Until the owner approves a proposed item's checks, the steward can
  revise its goal, checks or title, and the item's history records each revision. A
  proposed item can be dropped, by the owner from the UI or by the steward with a
  reason. Beside the approve button, a proposed item's page says to ask the steward in
  the chat to change the goal or checks. (I-2AGK)
  *Status: not yet implemented: a proposed item can only be approved.*
- **R-8T7F** (target) The inbox may show a shortened question or hold reason at first,
  so long ones don't flood the page, but the owner can expand each to its full text,
  with Markdown rendered, before answering. (I-GEZ7)
  *Status: not yet implemented: the inbox cuts long text off with no way to see the rest.*
- **R-PW58** (target) The steward handles what workers send up: a proposed follow-up
  becomes a proposed work item or is set aside with a reason; a question that repeats
  another is merged with it so one answer reaches both workers; a question can carry the
  steward's restatement in the owner's terms beside the worker's own words; and each
  answer the owner gives is passed to the steward to bring the projections up to date.
  (I-5DAC, I-Z63A)
  *Status: built.*
- **R-82AJ** (target) The steward's model is a setting, Opus by default. (I-5DAC, I-HHXT)
  *Status: built.*
- **R-9MZ5** (hard) The command guard re-implements DCG's rules inside the hub's own
  binary, with no separate program, and is installed as a PreToolUse hook on the hub's
  workers. Its rules and code stay under DCG's licence, rider included. (I-DYV8, I-GH7J,
  I-EFZ4, I-5DAC, I-NDC3, I-9VVC)
  *Status: built; about 190 of DCG's own block cases are let through (D-9H1N, provisional).*
- **R-ANHM** (hard) The guard fails closed: a command it can't analyze, or an error of its
  own, blocks the command. (I-DYV8, I-5DAC)
  *Status: partly built: no run starts without the guard, but what Claude Code does when the hook times out or can't start isn't verified.*
- **R-5YFH** (target) A switch on the UI's settings page turns the command guard on or off
  for the whole hub, every project and every running agent, taking effect at once where
  possible. (I-GEAK) Every page shows the guard's state as a padlock icon at the upper
  right, next to the robot (R-N8PX): locked 🔒 on a green background when the guard is on,
  unlocked 🔓 on a dark red background when it is off, dark red in both the light and
  dark themes. (I-R2F1, I-J843)
  *Status: built but not yet committed; the unlocked padlock's background is the theme's error red, which is light red in dark mode.*
- **R-KVHS** (hard) A guard block is a block: the agent is told which rule fired and what
  to do instead, the item is held for the owner when the run ends, and nothing is
  retried on its own. (I-H7N9, I-5DAC)
  *Status: built.*
- **R-5XFT** (target) The owner can let a held work item go on without their words being
  recorded as intent, from the command line or a button in the UI. (I-8FYT, I-D0CZ)
  *Status: not yet implemented: the only way to resume a held item is a reply, which is
  always recorded as intent.*

## Committing work

- **R-766K** (target) When a work item is done, its changes are committed, at about the
  time its reservations are released, one commit per item. Which changes are the item's
  is judged without asking the owner: the item's reservations first, and for changes
  outside them, the context of the item's work, committing only the part of a file the
  item changed where that context allows. That judgement is the worker's, made after the
  review turn when the hub says it's time, never earlier, and the worker makes the commit
  at the hub's direction. The commit is linked to the item's worker session. The hub
  checks it holds nothing reserved by another item. (I-GBXE, I-JH6P, I-FFT4, I-00FX)
  *Status: not yet implemented: nothing commits a worker's changes.*
- **R-BBA1** (target) A work item's commit turn starts as soon as the item is ready for
  it, without waiting for a free worker slot: the limit on how many workers run at once
  doesn't hold it back. (I-WGE3)
  *Status: not yet implemented: the commit turn waits for a free slot like any other run.*
- **R-8HK1** (target) Committing per item is a per-project setting, on by default. With it
  off, done items wait as done but not committed, and the owner commits them together
  from the UI; that commit lists every session that contributed to it, worked out by the
  commit task. (I-GBXE, I-JH6P)
  Whether the setting is on or off, the owner can start a commit by hand, to pick up
  changes the items' own commits missed (I-1R68), but only while no runs are working: the
  hub refuses to start a hand commit while any run is going, and the UI shows the commit
  button disabled, with the reason beside it, until none are. (I-Y0ZD)
  *Status: partly built but not yet committed: the per-project setting and the "Commit them together" button exist, but the button shows only while done items are waiting to be committed, so there's no way to commit by hand otherwise, and it can be pressed while runs are working.*

## Keeping the layers in sync

- **R-H0WT** (target) Each work item gets an audit after its review turn and before its
  commit, scoped to what the item touched: its changed files, the requirements it cites,
  and the vision and intent those rest on. It checks the layers against each other, not
  the code for mistakes. Findings within the item, such as a misread objective, go back
  to the item to be fixed before the commit; findings whose implications are for the
  project go to the steward as follow-ups. The audit is a separate run in a fresh
  session that only reads; the item's own worker fixes the item's findings in one
  further turn, and the item is then committed with no second audit. (I-7GCR, I-CE6N,
  I-V6FZ, I-W4BT)
  *Status: not yet implemented.*
- **R-7RQ2** (target) A button in the UI, and the same operation from the command line,
  starts a global audit of the whole project: a read-only run in a fresh session that
  checks the implementation against the requirements, the requirements against the
  vision and the vision against the intent, including the requirements' status lines.
  Its findings go to the steward. (I-CE6N, I-W4BT, I-V6FZ, I-G4SX)
  *Status: built (W-08ZH, not yet audited).*
- **R-HGS2** (target) Inbox & work is the main dashboard of what is running: every run the
  hub starts shows there, a global audit included, with its state and a link to its run.
  The steward's turns are the only exception. (I-9JXD)
  *Status: not yet implemented: a global audit shows only on Projects & settings and in
  the robot icon's count.*

## Quota pace

- **R-S53C** (expectation) An optional setting makes the hub hold back new runs while the
  owner's usage dashboard doesn't allow slack release, so the owner using the same
  subscription isn't starved. Off unless set; not a hard requirement. The verdict comes
  from the dashboard (`release_recommended` from its GET /slack), not from the hub's own
  tracking or from the linear pace: true means not throttled, false means throttled.
  (I-EHCG, I-QGG7) While throttled, an item's code-review turn waits like a new run.
  Commits (an item's commit turn and a commit task) are never held back, and neither is
  a worker's resume after the owner answers its question or replies to its held item.
  Runs already going are not stopped, the steward's turns are never held back, and if
  the dashboard can't be reached nothing is throttled. While the setting is on, every
  page shows the throttle's state with an icon at the upper right: 🪫 while throttled,
  🔋 while not, and hovering over either shows the quota and pace information the
  dashboard gives. With the setting off, neither icon shows. (I-FH1N, I-4NF9, I-BR2R,
  I-7EDS, I-YF83, I-HZW0, I-8P4A)
  *Status: partly built: following release_recommended and letting commits and resumes
  through are built (W-VJ97, W-NDNF, not yet audited); only 🪫 shows, and nothing shows
  while not throttled.*
