# Requirements

Current projection of the [vision](../intent/vision.md) into checkable statements.
Current view only: no history sections. Each item cites its source. Numbers come from
the owner's words where they gave one; where the vision is vaguer, the requirement says
so instead of inventing a number. A new requirement's identifier comes from
`imgr entry id R` (R-K7QM), never made up. Identifiers are stable: a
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
  *Status: built by W-91NV (audit AU-10): every event that reports a permission mode is
  checked, and a run that uses a tool before reporting one is stopped.*
- **R-SP1X** (hard) A refused tool call is a block, not an error: the hub records it and
  holds the item for the owner, and never answers a blocked worker with "try again" or
  anything that repeats the refused instruction. The one exception is R-QVRA's single
  automatic continue. (I-H7N9, I-AGV7; E-E79Q)
  *Status: built.*
- **R-QVRA** (target) Each work item has one automatic continue for its whole life,
  across its worker's turns and resumes, review, audit and commit. When a run is held
  only because Claude's auto mode refused a tool call, and the allowance is unused, the
  hub uses it: it sends the worker the same words the owner's Continue sends (the block
  stands; don't run it again or get around it; report blocked if the work can't go on
  without it), records nothing as intent, and the item goes on. Blocks by a deny rule, a
  hook or the command guard, questions to the owner and holds for any other reason are
  never continued automatically. Once the allowance is used, the next refusal holds the
  item for the owner as before. The item's history and the owner's digest say it was
  continued automatically, which call was refused and the reason given. (I-AGV7; E-E79Q)
  *Status: built by W-F7G6 (audit AU-33). An audit's refusals don't hold the item (they show on the audit's run only), so in practice the allowance is used by the worker's own turns. A run in which the worker also reported failed is never continued automatically. The automatic continue shows in the text digest and on the item's page, not under the UI inbox's Decided for you.*
- **R-8KPS** (target) Whatever a worker's run starts (servers, test builds, apps, for
  any project) is ended by the hub when the run ends, and nothing outside the run is.
  Workers are told so: they leave cleanup to the hub, or stop only processes they started
  by their own PID, and never kill processes by name. A finished item is then not held
  for a refused cleanup command. (I-SC6M, I-1R6D) An audit is part of its work item, so
  the same holds for an audit's run: the hub ends what it left running. This is a backstop
  for an agent that forgets to stop what it started. (I-BKP3)
  *Status: built by W-C4D4 (audit AU-5), audits included. Off Windows a run's processes
  are a process group, which a process can leave with setsid, and runs don't end with the
  hub. It doesn't apply to the steward's turns (R-QD62).*
- **R-QD62** (target) A server or other long-running process the steward starts during
  its turn keeps running after the turn ends. (I-3RRX) It ends when the hub stops: what
  the hub starts is part of the hub, so nothing lingers or piles up once the hub is off.
  (I-0DGK)
  *Status: built by W-ZGYF. A steward's turn is in the hub's job but has no job of its
  own, so what it starts keeps running and ends when the hub stops; the steward is told
  so, and to stop such a process by its own PID, never by name. Off Windows its processes
  don't end with the hub, and a process it leaves holding the turn's output open keeps
  the turn from ending.*
- **R-KA7S** (hard) Every worker reviews its own changes before its work item counts as
  done, using the owner's review prompt in I-25ZF word for word, and fixes what the review
  finds. The hub sends the prompt as a further turn in the same session when the worker
  first reports done, and the item ends only on the worker's report after that turn.
  (I-25ZF, I-BBGK)
  *Status: built (audit AU-1).*
- **R-8C50** (hard) A worker's blocking question returns at once; the worker stops, the
  item is parked, and when the owner answers, the same session is resumed with the
  answer. (I-Z63A, I-GH7J; E-GNFJ, E-S6F4)
  *Status: built.*
- **R-XHF6** (hard) The owner's answer to a worker's question, and their words
  overturning a provisional decision, are kept verbatim in the hub and given to the
  worker. They reach the steward like a chat message, which judges whether they are
  intent; one captured as intent carries the question or decision it answers. Nothing
  records them as intent automatically. (I-Z63A, I-VE32, I-P4RS; E-QF07)
  *Status: built by W-6488 (audit AU-6). A question whose answer failed to record before
  this change still waits, and is answered again in the new way.*
- **R-ZDAP** (target) The goal packet carries the work item, the full text of the
  requirements it cites, the project's decisions, the escalation contract, and a tool
  section generated from the client's help text, and starts with a tag marking it as
  the hub's, and the item's acceptance checks as the owner approved them. (I-4XFH,
  I-NY4J; E-S6F4, E-QF07)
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
- **R-9A73** (target) An outside Claude Code session can reserve files, but can't claim
  work items. Its reservations expire after inactivity, since the hub can't tell whether
  it is still alive. (I-A25N)
  *Status: not built. How an outside session gets a stable identity is an open question
  in the vision.*
- **R-G0KR** (target) A worker's token is cleared when its work item ends, so the hub no
  longer accepts it; a worker whose item had already ended when the hub starts has its
  token cleared too. (I-NAQ0, I-A25N)
  *Status: built (audit AU-1).*
- **R-G9EB** (target) A work item waiting for a file reserved by another worker shows as
  blocked, not running, with the file, who holds it and that holder's own state, so a
  deadlock or a held item sitting on a needed file can be seen. (I-79DD)
  *Status: built (audit AU-1).*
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
  *Status: built (audit AU-1).*
- **R-CVHE** (target) The owner can do everything from the command line or from a basic
  web UI on the same API: approve a work item's acceptance checks (work items are
  created through the steward, R-5NJS), read the
  inbox, answer, review the digest of provisional decisions, follow a run, and read the
  report. The UI does only what the command line does. (I-G4SX, I-NY4J) Following a run
  from the command line means `imgr run` showing it once and returning; it doesn't stay
  open sending the run turn by turn, while the UI follows it live. (I-8N1W)
  *Status: built.*
- **R-FQ25** (target) The web UI has a light mode and a dark mode, and every part of it
  is readable in both. A switch in the UI chooses light, dark or the operating system's
  setting, overriding the system, and the browser remembers the choice. The switch's
  choices are icons: ☀️ light, 🌙 dark, 🖥️ follow the system. (I-7XDT, I-1PDX, I-Z5K4)
  *Status: built by W-KMAY (audit AU-7): every page was rechecked in both modes and in follow-the-system; every status label takes its colors from palettes complete in both modes, the Storage date field is themed, archived rows are set apart by muted text instead of a fade, and internal/hub/theme_test.go guards the palettes, the badges, faded text and contrast in both modes.*
- **R-N8PX** (target) Every page of the web UI shows whether any Claude run (a worker's or
  the steward's) is going on, so the owner can tell whether the hub is safe to stop and
  restart. (I-HCAP)
  *Status: built (audit AU-1).*
- **R-BRE9** (target) The web UI's navigation stays on screen however far a page is
  scrolled, so the owner can move between the steward chat, the inbox and work items and
  the other pages without scrolling back to the top. (I-QHX4)
  *Status: built (audit AU-1).*
- **R-5NJS** (target) A work item is created only through the steward: the inbox and
  work page has no form for adding one, and the hub offers no other way to add one.
  (I-VEWZ)
  *Status: built (audit AU-1).*
- **R-36CG** (target) Each worker's transcript is copied into the project's private
  record after every run, including runs the hub ended. (I-QJMJ; E-QF07)
  *Status: built.*
- **R-57QK** (expectation) The hub listens on localhost only, and the owner types no login:
  their authority comes through the startup link or the tray (R-G1CD). (I-VWN3, I-FEZJ)
  *Status: built.*
- **R-SK68** (target) UI pages update live while the owner is typing: an update shows
  without waiting for the owner to finish, and leaves the text being typed, the cursor
  and attached images as they were. If the number of open tabs would degrade the UI,
  the UI warns the owner to close some rather than degrading silently. An update changes
  only the part of the page it is about, never replaces or moves a form the owner is
  using, and never moves focus or submits anything. Updates arrive over server-sent
  events, one stream per browser shared by its tabs (D-GQQK). (I-5JSM, I-4R2J, I-8S19)
  *Status: built by W-WY2B (audit AU-9): one tab per browser holds the event stream and
  passes events to the others; updates change only the parts that changed, and a form in
  use stays as it is, with a notice beside it if what it belongs to changed; a warning
  shows past four streams when a browser can't share one. Limits: run progress is tested
  on the hub's side only, not in the browser test; the hub still checks the header's run
  and quota state every two seconds on its own side of each stream; and the stream needs
  no token, since it says only that something changed (provisional, in
  internal/hub/events.go).*
- **R-G1CD** (hard) The owner's authority reaches the browser through a link the hub
  prints when it starts, or in tray mode through the tray's open item (R-53W3); opening it sets a cookie, and no password or token is typed.
  The hub writes the owner's token to no file, so an agent on the machine can't read it
  and act as the owner. Agents reading the browser's cookie store, console output or the
  hub process are out of scope. (I-FEZJ, I-1RZ7, I-JYAQ)
  *Status: built (audit AU-1).*
- **R-DM4W** (target) The repository has two Windows batch files, both described in the
  README: one that rebuilds `imgr` and the tray build and restarts the tray app, and a
  plain one that starts the tray app with no arguments, for a double-click or a shortcut.
  (I-K5K0)
  *Status: built by W-R9MX (audit AU-4); the README's build steps now install `imgr` with
  `go install`, as build-run.bat does.*
- **R-53W3** (target) On Windows the hub has a tray mode, chosen by its own option
  beside the console mode, which stays as it is. In tray mode the hub has no window or
  console, and the programs it starts (workers, the steward, git, go and the like) open
  no console windows either. The tray menu's Open shows the UI in the app window (R-C3ME);
  its "Open in browser", and Open when the app window can't start, open the owner's browser
  signed in as the owner through a query parameter, a temporary key that expires quickly
  (I-A9AE), with no token shown and nothing put on the clipboard (D-T2VB: a fresh sign-in
  key per click). The tray gives no token for owner commands, and quits the hub, warning
  first while runs are going (R-TKJG). Hovering the icon says how many workers run and
  whether something waits for the owner, and a popup says when the owner is needed,
  showing the item's page in the app window when clicked. Errors go to a log file. The hub is not started
  at sign-in. (I-JYAQ) The icon is a square cut into three horizontal layers stacked
  vertically with small gaps, like stacked flat boxes, in a medium-dark green, drawn so
  each layer's color can be set on its own. (I-HSJ5) The top layer shows the inbox in
  tiers of severity: red while something waits that brings a popup (a question, a held
  item, a parked item); otherwise yellow while anything else waits in the inbox (a
  proposal to approve, Decided for you, an item blocked or waiting, one waiting to be
  committed; R-ZYGD); green when it is empty. (I-PAP8) The middle layer shows the steward: yellow
  while a steward turn runs, green otherwise. The bottom layer shows the workers: yellow
  while any agent other than the steward runs (worker runs, reviews, audits, global
  audits), green when none does, and gray instead of green when none runs only because
  the owner's stop on new runs or the quota throttle holds back work that would
  otherwise run. The top and middle layers never turn gray. (I-SHR9, I-WGPA, I-XC3W)
  *Status: built by W-FABV (audit AU-36) as `imgr tray`; the tray menu also has a Status item. The layers' colors are built by W-72MD (audit AU-39), and the top layer's tiers by W-S7Z8 (audit AU-40).*
- **R-25QW** (hard) The hub's state doesn't grow indefinitely without the owner knowing.
  A work item that has ended is deleted automatically, with its runs, questions,
  decisions and history, a set time after it ends, unless decisions made in it still
  wait for the owner to confirm them (D-5XGE). The time is the owner's to set; the
  default is a provisional choice (D-5XGE). Chats, steward turns and their logs are kept
  until the owner purges them, since the steward looks things up in past chats (R-89EY).
  What the hub keeps, and how much space it takes, is always shown on the Storage page,
  and a warning shows once the total passes the threshold (R-M5ZB). (I-HHXT, I-MDBJ)
  *Status: built.*
- **R-M5ZB** (target) In addition to the automatic expiry (R-25QW), the UI shows what the
  hub keeps (chats, steward turns, ended work items, run logs, pasted images) with each
  one's size and date and the total, and the owner can purge selected entries one by one
  or everything of a kind older than a chosen date. Nothing in use is purged, and the
  private record is never touched. A warning icon at the upper right shows while the
  total is over a threshold, which defaults to 200 MB. (I-M0Y9)
  *Status: built (audit AU-1).*
- **R-QQZ1** (target) The owner can archive an ended work item (done, stopped, failed or
  otherwise ended). Archived items are hidden from the work item lists unless a checkbox
  to show them is ticked. Archiving changes nothing else about the item. The archive
  control fits the list without making its rows taller. (I-XCM4, I-2JJ7)
  *Status: built: the Archive and Unarchive buttons are small and centered in their cell,
  no taller than a line of text (internal/hub/ui/layout.html, button.small and
  td.row-action).*
- **R-X38C** (target) When the hub has only one project, the table of work items shows no
  project column; with two or more projects it shows it. (I-PRM8)
  *Status: built (audit AU-1).*
- **R-70NW** (target) The owner can hide or show each project with a control on its row
  of the project list in Projects & settings; the setting belongs to the hub, not the
  browser, and survives a restart. A hidden project is left out of the steward
  drop-down, and its ended work items (done, stopped, failed and so on) are left out of
  the work item lists, whether or not archived items are shown. A hidden project that
  has active work items or inbox items still appears in the drop-down, and those items
  still show in the work and inbox lists. Hiding the project whose steward chat is open
  leaves that chat open. For R-X38C, only projects that are shown count, a hidden
  project with active items counting as shown, so with one such project the column is
  left out. "Archive all ended" archives only the ended items the list shows, never a
  hidden project's, and its count is of those items alone: archived or not may mark
  something the owner still has to review, and hiding a project mustn't disturb that.
  (I-54Q1, I-FGJM, I-PA82)
  *Status: built by W-5Z74; "Archive all ended" leaves hidden projects alone since
  W-2CGP (checked by global audit AU-9).*
- **R-53Y1** (hard) The worker model is a setting the owner can change from the command
  line or the UI, for the hub and per work item. (I-HHXT, I-ZBMS)
  *Status: built.*
- **R-99RZ** (target) A stop toggle at the upper right of every page (🛑). While it is on,
  no new run starts except the steward's turns, and runs already going are left to
  finish; turning it off lets waiting runs start again. The stopped state is kept across
  a hub restart: a hub stopped before it was ended comes back up stopped. It covers every
  project, and the runs it holds include commits and resumes after the owner answers or
  replies. Its tooltip says, in either state, what clicking it will do. (I-07X2, I-GS0B)
  *Status: built (audit AU-1).*
- **R-Y3DA** (target) The limit on how many runs go at once is a setting the owner can
  change on the settings page while the hub runs. It only gates new runs starting:
  raising it lets waiting items start at once, and lowering it stops no run already
  going. (I-AVA3)
  *Status: built (audit AU-1).*
- **R-3B5K** (target) The UI shows the steward chat on the left, always visible, and on
  the right a panel that switches between Inbox & work and Projects & settings. The
  halves start about evenly split, scroll independently, and the owner can
  drag the divider between them to change the split. When the window is too narrow for
  both, tabs switch between the steward and the others. (I-G0WG, I-KYDV)
  *Status: built by W-8EW3 and W-MG0P (audits AU-4, AU-18); the chosen split is
  remembered per browser.*
- **R-HFT2** (target) A work item can have any number of prerequisites, other work items
  of the same project named by their identifiers. The owner adds and removes them in the
  UI on a proposed item and on any item that hasn't started yet, a waiting one included;
  removing one is allowed while the item waits on it. The steward can give prerequisites
  when it proposes an item (and change them while it is proposed), and the owner sees them
  before approving. A prerequisite on the item itself, on an unknown identifier or one of
  another project, or one that would make a loop, is refused. (I-DSX3, I-XEWB)
  *Status: built by W-Q88S (audit AU-19).*
- **R-CETB** (target) An approved item with a prerequisite whose work isn't committed yet
  doesn't start; it is waiting to start, the same state as an item waiting on
  overlapping files, and says which prerequisites it waits for and how each stands. It
  starts once all are committed (and nothing else holds it back). If a prerequisite
  fails, is stopped or is dropped, the waiting item shows in the inbox under Blocked or
  waiting, naming it, so the owner can remove the prerequisite or stop the item. An
  item's page shows its prerequisites and the items that wait on it, and a worker's brief
  lists the prerequisites its item came after. (I-DSX3, I-XEWB, I-FHHV)
  *Status: built by W-Q88S (audit AU-19).*
- **R-ZYGD** (target) The inbox on Inbox & work is split into collapsible sections, in
  this order: Questions, Held items, Proposals to approve, Decided for you, Blocked or
  waiting, Waiting to be committed. Decided for you, the decisions made on the owner's
  behalf, is one of these sections, not a tab. Each section's header shows the number of
  items in it, collapsed or not. A section with no items isn't drawn. Each starts open;
  what the owner collapses is remembered per browser, and a collapsed section stays
  collapsed when new items arrive in it. (I-N4R2, I-MDVN)
  *Status: built by W-MG0P (audit AU-18).*
- **R-R7KW** (target) The inbox's Blocked or waiting section holds only items the owner
  can act on: a deadlock; an item blocked on files held by an item that waits for the
  owner; an item waiting on a prerequisite that failed, was stopped or was dropped; and
  an item waiting on files held by an item that failed or was stopped, so they'll never
  be released without the owner. An item waiting on a prerequisite that is still on its
  way, or on files a live item holds, isn't in the inbox, and neither is one held back
  only by the owner's stop on new runs or by the quota throttle; they show on the work
  list as before. (I-CDHZ, I-XEWB)
  *Status: built by W-7G49 (audit AU-31).*
- **R-4KRE** (target) Workers use Git Bash as their shell, the hub's client is allowed by a
  permission rule, and long text goes to the client in a file. (D-SRRW; E-GNFJ)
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
  in the fixed "Steward of" bar (R-G9BB), in reach after a long chat without scrolling.
  (I-MWWC, I-50AR)
  *Status: built (audit AU-1); New chat moved into the bar by W-B3DK (audit AU-2).*
- **R-G9BB** (target) The steward side has a bar fixed at its top, the same height as the
  bar on the right that switches between Inbox & work and Projects & settings, so it
  stays visible however far the chat scrolls. It reads "Steward of" with a drop-down to
  pick the project, and a second drop-down listing that project's past chats, which
  replaces the collapsible past-chats section. (I-SCHQ) The New chat button sits in the
  bar as well, made smaller if need be so the bar keeps its height and the layout isn't
  disturbed. (I-50AR)
  *Status: built by W-NEPZ and W-B3DK (audits AU-1, AU-2); checked by the owner in the
  browser, in the narrow layout and in both color modes.*
- **R-89EY** (target) The steward can list, read and search the project's past chats on
  demand, so when the owner refers to an older feature or chat it can find what they mean.
  Past chats aren't loaded into its context automatically. (I-FEM2)
  *Status: built (audit AU-1).*
- **R-A4XN** (target) The owner can paste images into the steward chat's text box in the
  UI, and the steward receives them with the message. (I-GY1Z)
  *Status: built (audit AU-1).*
- **R-YASY** (target) Besides pasting, the owner can attach images and .txt or .md files to a
  steward chat message by dropping them on the chat, in the browser and in the app window,
  and through the attach button; the steward receives them with the message. Dropping any
  other file, or dropping anywhere but the chat, does nothing: no window opens and the page
  doesn't change. (I-GY1Z, I-V90G)
  *Status: built by W-9KRS (audit AU-22). The owner has dropped an image and a .md file
  on the chat in the app window, and both reached the steward.*
- **R-AR5Q** (target) Clicking an attached image or text file in the steward chat, before
  or after sending, shows it in a view over the whole UI, covering both halves, in the
  app window and in the browser; nothing opens in another browser, window or tab. An image
  is shown as large as fits; a text file's text is shown in a scrollable panel. Clicking
  anywhere outside the view closes it. (I-7BP6)
  *Status: not yet implemented; today a click opens the file in the default browser.*
- **R-MV1P** (target) In the steward chat's text box, Enter sends the message and
  Shift+Enter adds a new line, as in other chat tools, so the owner's habits carry between
  them. A setting switches it to Enter adding a new line and Ctrl+Enter sending. (I-GGZZ)
  *Status: built (audit AU-13).*
- **R-BD56** (target) When the owner sends a chat message, the UI acknowledges it at
  once, before the hub responds: the message appears in the chat marked as sending and
  the box shows it was sent. If the hub refuses it or can't be reached, the mark says so
  and the owner's text is back in the box, unlost. (I-WYNM)
  *Status: built by W-SV9P.*
- **R-4M8D** (target) Clicking "Approve checks" on a proposed item shows at once that the
  approval is under way, until the hub accepts or refuses it, and the hub's side is quick:
  the item moves to the work list without a noticeable wait. A refusal is shown and the
  item stays proposed. (I-2TWY)
  *Status: built by W-0SBP (audit AU-13).*
- **R-PMNJ** (hard) The hub keeps each chat message exactly as the owner wrote it. An
  intent entry made from chat is written by the hub from those stored words, never
  retyped by the steward; the steward only chooses which messages state, refine or
  change intent, and which of its own words they answer. (I-5DAC, I-VE32)
  *Status: built (audit AU-1).*
- **R-5PVE** (target) The steward keeps the vision, requirements and decisions current
  and commits them through the kit's tools. It never edits an intent entry. (I-5DAC)
  The hub holds to this rather than leaving it to instructions: a commit it makes or
  inspects that changes or deletes a committed intent entry, or adds one that didn't come
  from capture, is refused or held for the owner, and the kit's check flags any committed
  entry that differs from its first commit. This catches accidents, not an agent set on
  getting round it. (I-F3WJ) That includes a worker's commit that adds an entry the hub
  didn't write. (I-QG29)
  *Status: built by W-CFCZ and W-XDYH (audits AU-14, AU-15): the hub refuses the
  steward's commits (commit-docs, end of turn) that change, delete, rename or hand-add an
  intent entry, holds workers' commits that change, delete or rename one or add one the
  hub didn't write, and `imgr kit check` flags a committed entry that differs from its
  first commit; the steward records decisions with `imgr decide`.*
- **R-B11Z** (target) A new intent entry and the updates to the vision, requirements and
  decisions made from it land in one commit, not one for the entry and another for the
  documents. (I-1XZX)
  *Status: built (audit AU-1).*
- **R-T91M** (hard) The steward proposes work items with acceptance checks; only the
  owner approves the checks. (I-5DAC, I-NY4J)
  *Status: built (audit AU-1).*
- **R-YHG0** (target) Until the owner approves a proposed item's checks, the steward can
  revise its goal, checks or title, and the item's history records each revision. A
  proposed item can be dropped, by the owner from the UI or by the steward with a
  reason. Beside the approve button, a proposed item's page says to ask the steward in
  the chat to change the goal or checks. (I-2AGK)
  *Status: built (audit AU-1).*
- **R-SP29** (target) Near the top of a work item's page, a progress line shows the whole
  process as a row of dots (proposed, approved, files checked, work, review, audit with
  its fix turn, commit, done) and where the item is: steps passed, the current one, and
  any pause at that step (waiting, blocked, parked, held) with its reason, marked by
  whether it carries on by itself or needs the owner. Steps the item's project or kind
  skips (no commit turn when committing by hand) are left out, and an item that ended
  failed, stopped or dropped shows where it ended. The inbox doesn't show it. (I-VYT7)
  *Status: built by W-EWEG (audit AU-35).*
- **R-8T7F** (target) The inbox may show a shortened question or hold reason at first,
  so long ones don't flood the page, but the owner can expand each to its full text,
  with Markdown rendered, before answering. (I-GEZ7)
  *Status: built (audit AU-1).*
- **R-PW58** (target) The steward handles what workers send up: a proposed follow-up
  becomes a proposed work item or is set aside with a reason; a question that repeats
  another is merged with it so one answer reaches both workers; a question can carry the
  steward's restatement in the owner's terms beside the worker's own words; and each
  answer the owner gives is passed to the steward to bring the projections up to date.
  (I-5DAC, I-Z63A)
  *Status: built.*
- **R-WP0R** (target) A steward's turn, in the hub's message that carries it and before
  the owner's messages, lists each work item whose state changed since the steward's
  previous turn in that chat, one short line each: the time, the item, its title and
  its latest state (with the commit for a committed item, and a few words on why for a
  failed or stopped one), only the latest change per item. A state change alone doesn't
  start a turn. The first turn of a new chat carries no such list. (I-BDR1)
  *Status: built by W-Z61R (audit AU-24).*
- **R-82AJ** (target) The steward's model is a setting, Opus by default. (I-5DAC)
  *Status: built.*
- **R-ZK40** (target) The steward can flag a work item that new intent touches, saying
  how, and the flag shows on the item. A worker can leave a note on its item for the
  record. (I-KDY8)
  *Status: built (`imgr flag-item`, `POST /v1/notes`).*
- **R-9MZ5** (hard) The command guard re-implements DCG's rules inside the hub's own
  binary, with no separate program, and is installed as a PreToolUse hook on the hub's
  workers. Its rules and code stay under DCG's license, rider included. (I-DYV8, I-GH7J,
  I-EFZ4, I-5DAC, I-NDC3, I-9VVC)
  The guard is tuned against the commands that appear in the project's recorded
  sessions, so that commands real work uses aren't blocked; it is a backstop to auto
  mode. (I-JP7D) It is kept for harnesses or models without auto mode, and is off unless
  the owner turns it on (R-5YFH). (I-6PKP)
  *Status: built and tuned against the recorded sessions (W-N438, E-6CZB, D-QECN
  provisional): about 1.4% of the commands that ran are still denied, each listed in
  E-6CZB. About 190 of DCG's own block cases are let through (D-9H1N, provisional), and
  26 more since the tuning (E-6CZB). It is off by default (R-5YFH).*
- **R-ANHM** (hard) While the guard is on, it fails closed: a command it can't analyze, or
  an error of its own, blocks the command. (I-5DAC; on only by choice, I-6PKP)
  *Status: partly built: while the guard is on, no run starts without it (guardhook.go); while
  it is off, the default, runs start without it, as intended. What Claude Code does when
  the hook times out or can't start isn't verified.*
- **R-5YFH** (target) A switch on the UI's settings page turns the command guard on or off
  for the whole hub, every project and every running agent, taking effect at once where
  possible. (I-GEAK) The guard is off unless the owner has turned it on; a hub that was
  never told otherwise runs with it off. (I-6PKP) Every page shows the guard's state as a
  padlock icon at the upper right, next to the robot (R-N8PX): locked 🔒 on a green
  background when the guard is on (I-R2F1), unlocked 🔓, plain and muted with no red, in
  both the light and dark themes when it is off, the normal state. (I-6PKP, I-DDS6)
  *Status: built by W-55B7 (audit AU-16), on the switch and padlock from audit AU-1.*
- **R-KVHS** (hard) A guard block is a block: the agent is told which rule fired and what
  to do instead, the item is held for the owner when the run ends, and nothing is
  retried on its own. (I-H7N9, I-5DAC)
  *Status: built.*
- **R-5XFT** (target) The owner can let a held work item go on without their words being
  recorded as intent, from the command line or a button in the UI. (I-8FYT, I-D0CZ)
  *Status: built. In the UI it is an empty reply box (R-GJ61); on the command line,
  imgr continue.*
- **R-GJ61** (target) A held work item has one box and one button for letting it go on;
  an empty box continues it with no instructions. Words in the box go to the worker and
  reach the steward like a chat message, which judges whether they are intent; they are
  never recorded as intent automatically, and nothing in the UI, command line or API
  says they will be. (I-S9GS, I-VBA9)
  *Status: built by W-R0D0 (audit AU-5).*
- **R-0Z3B** (target) Where intent is defined (the kit's generated rules, METHOD.md, the
  intent README, in this repository and in the starter kit the tool writes, and the
  steward's and workers' prompts), intent is the what and the why of the product, and
  how it should work, architecture and implementation included, can be intent. The
  owner directing the process isn't intent, a message is judged from what it says and its
  context, and standing project rules that only concern how development is managed are
  recorded as decisions, not in the intent log. (I-VBA9, I-S9GS, I-P4RS, I-Q375)
  *Status: built by W-K7TA and W-GPJN.*

## Committing work

- **R-766K** (target) When a work item is done, its changes are committed, at about the
  time its reservations are released, one commit per item. Which changes are the item's
  is judged without asking the owner: the item's reservations first, and for changes
  outside them, the context of the item's work, committing only the part of a file the
  item changed where that context allows. That judgment is the worker's, made after the
  review turn when the hub says it's time, never earlier, and the worker makes the commit
  at the hub's direction. The commit is linked to the item's worker session. The hub
  checks it holds nothing reserved by another item. (I-GBXE, I-JH6P, I-FFT4)
  *Status: built (audit AU-1).*
- **R-BBA1** (target) A work item's commit turn starts as soon as the item is ready for
  it, without waiting for a free worker slot: the limit on how many workers run at once
  doesn't hold it back. (I-WGE3)
  *Status: built (audit AU-1).*
- **R-8HK1** (target) Committing per item is a per-project setting, on by default. With it
  off, done items wait as done but not committed, and the owner commits them together
  from the UI; that commit lists every session that contributed to it, worked out by the
  commit task. (I-GBXE, I-JH6P)
  Whether the setting is on or off, the owner can start a commit by hand, to pick up
  changes the items' own commits missed (I-1R68), but only while no runs are working: the
  hub refuses to start a hand commit while any run is going, and the UI shows the commit
  button disabled, with the reason beside it, until none are. (I-Y0ZD)
  *Status: built (audit AU-1).*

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
  *Status: built (audit AU-1).*
- **R-7RQ2** (target) A button in the UI, and the same operation from the command line,
  starts a global audit of the whole project: a read-only run in a fresh session that
  checks the implementation against the requirements, the requirements against the
  vision and the vision against the intent, including the requirements' status lines.
  It is systematic, not a spot check: it gives a verdict on every requirement, every
  intent entry and every intent citation in the vision, requirements and code comments,
  splitting the work if one session can't cover it, and its report shows its coverage
  and names anything it didn't cover. Its findings go to the steward. (I-CE6N, I-W4BT,
  I-V6FZ, I-G4SX, I-6DWW)
  *Status: built by W-VDHQ (audit AU-12); not yet confirmed by a global audit run on
  the rebuilt hub.*
- **R-HGS2** (target) Inbox & work is the main dashboard of what is running: every run the
  hub starts shows there, a global audit included, with its state and a link to its run.
  The steward's turns are the only exception. An item's own audit shows on its item's
  row, reached through the item's page. An ended global audit is archived and deleted
  after the retention period like an ended work item (R-QQZ1, R-25QW). (I-9JXD)
  *Status: built by W-945B.*
- **R-SAN4** (target) The global audit, and an item's audit within its scope, judge each
  intent entry the vision, requirements or code cite against the definition of intent,
  and report a citation of an entry that isn't intent (process direction with no bearing
  on the product). The steward removes such citations, citing instead a real intent entry
  or decision that supports the point, and asks the owner where nothing does. (I-Q375, D-MQY9)
  *Status: built by W-GPJN (both audit scopes carry the check; citations in decisions,
  experiments and the founding design aren't findings).*
- **R-MGGJ** (target) Besides the item audit and the global audit the owner starts, the
  full audit also runs in the background when there is spare capacity, and before a push
  as a recommendation, not a hard gate. (I-V6FZ, I-W4BT)
  *Status: not built.*
- **R-KVPD** (target) The tool, the steward or the hub, reconciles what the audits find:
  findings become fixes of the vision, requirements and the rest, or work items, so the
  layers come back into step without the owner doing it by hand. (I-04J9, I-YK7Z)
  *Status: partly built: audit findings reach the steward as follow-ups, and the steward
  fixes the documents or proposes work items. How reconciliation should work is still an
  open question in the vision.*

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
  dashboard gives, broken into lines so each window's used share and its pace sit side by
  side, for every window the dashboard reports (session, weekly and fable_weekly). The pace shown beside each window's used share is the green zone's allowed pace
  (`allowed_pace` in the dashboard's report), not the linear expected pace. With the setting off, neither icon shows. The icon's
  background is green while not throttled, yellow while not throttled but nearly
  depleted, and red while throttled. Nearly depleted means, for any window the dashboard
  reports, its allowed pace minus its used share is at most 2 percentage points for
  weekly or fable_weekly, or at most 8 for session. The icon and the hover text don't
  change with the warning. (I-FH1N, I-4NF9, I-BR2R, I-7EDS, I-YF83, I-HZW0, I-8P4A,
  I-G4X0, I-N2VA, I-3MAM, I-NEAS, I-MZGP)
  *Status: built by W-XVV5 and W-CTMX (audits AU-6, AU-8). The hover shows each window the
  dashboard reports (session, weekly and fable_weekly, the last left out when the dashboard
  omits it) with its used share beside its allowed pace, falling back to the expected pace
  (labeled so) for a dashboard that doesn't report one, and while throttled the
  dashboard's time to slack release. The yellow warning and the red background while
  throttled are built by W-XFWE (audit AU-23).*

## A kit kept apart from the upstream

- **R-VBWY** (target) The hub tells apart a project whose intent-kit is part of its own
  git repository from one whose intent-kit is a separate repository inside the project
  folder, ignored by the project's repository through `.git/info/exclude`. It shows which
  in the project list, and a separate kit gets the full record (intent entries, vision,
  requirements, decisions, audits, session record), not the hub-only mode. (I-TXT9, I-60Y1)
  *Status: built by W-MTDY (audit AU-20).*
- **R-ZA6B** (target) With a separate kit, the kit's tools commit intent entries, the
  vision, requirements, decisions and the session record into the kit's own repository,
  never the code repository, and `imgr kit check` passes there. (I-TXT9, I-60Y1)
  *Status: built by W-QDD3 (audit AU-17).*
- **R-P0TK** (target) With a separate kit, commits in the code repository describe the
  change in plain words: no work item, intent, requirement or decision IDs, and no
  Session lines; the hub sets no commit hook there. Workers are told to put no references
  to the kit's entries or to work items into code, comments, tests or docs. Nothing the
  hub does changes a tracked file of the upstream to make room for the kit. (I-TXT9,
  I-60Y1)
  *Status: built by W-MTDY (audit AU-20).*
- **R-9JK7** (target) With a separate kit, the link from record to code is kept in the
  kit repository: each finished item's code commit and branch are noted there, and audits
  find an item's code through that note. (I-60Y1)
  *Status: built by W-T5BN; not yet audited.*
- **R-09A6** (target) The kit's rules (METHOD-RULES.md, rendered by `imgr kit render`) know both
  layouts and are rendered for the one the kit is in, so following them never breaks
  either. For a separate kit they say the kit repository keeps its own history, don't
  refer to importing into or editing the project's CLAUDE.md, and name
  `.claude/settings.local.json` for the hooks; the integrated layout's rules are unchanged.
  (I-CB32, I-60Y1)
  *Status: built by W-MTDY (audit AU-20).*
- **R-K2X9** (target) With a separate kit, no guidance about the kit is added for plain
  Claude Code in the project folder: no `CLAUDE.local.md`, no edit to the project's
  `CLAUDE.md`. (I-60Y1)
  *Status: built by W-MTDY (audit AU-20).*

## The kit's tools inside Intent Manager

- **R-PJP0** (target) The kit's tools are `imgr` commands, not Python scripts: entries
  and IDs, commits of the record's documents, session recording, secret scanning,
  intent capture from plain sessions, setup checks, rule rendering, landing and syncing.
  They work locally, with no hub running, in either kit layout; the hub calls the same
  code directly. Commands the hub controls in its own runs (the steward's capture,
  decide, commit-docs) still go through the hub. What they write is in the record's
  current format. The standalone Python intent-kit may diverge; no parity with it is
  kept, and the tools are held to conditions of their own (R-CB47). (I-GWQ9, I-ANDC, I-HXWN)
  *Status: built. Entries and IDs, document commits, the secret guard on entries
  and documents, and the Session line are built by W-MZ75 (audit AU-22), in both layouts,
  and the hub's capture, decide and commit-docs use them. Intent capture from plain
  sessions (`imgr extract`) is built by W-0JJR (audit AU-25). Setup checks, rule
  rendering, retention, cite, attribution, uninstall, landing and syncing are built by
  W-G740 (audit AU-26). Session recording, the secrets list and scrub, whoami and record
  setup are built by W-ZY10 (audit AU-27), and the hub's record sweep uses them.*
- **R-BY45** (target) A kit project's hooks (Claude Code's session hooks and the commit
  hook) and its rules call `imgr`. Where `imgr` isn't installed, nothing breaks: the
  hooks do nothing quietly, the rules have the agent check for `imgr` and, finding none,
  attempt no transactions on the record while still free to read it, and the person is
  told that `imgr` is the preferred way to work and that the record isn't being kept.
  (I-GWQ9, I-AXBX, I-ANDC)
  *Status: built by W-PKBN (audit AU-28).*
- **R-NWN9** (target) When a project's kit files were written by a newer `imgr` than the
  one installed, `imgr` says so and does nothing to the record, instead of half-working.
  (I-ANDC)
  *Status: built by W-PKBN (audit AU-28).*
- **R-M8ZR** (target) An `imgr` command converts a project set up with the Python kit:
  it swaps the kit's machinery for `imgr` (hooks, rules, and the guides in the kit's
  folders that name the tools) and leaves the content untouched: every intent entry,
  the vision, requirements, decisions, lessons, research, concepts, experiments and the
  private record stay as they are. (I-ANDC, I-H13T)
  *Status: built by W-NJDZ (audit AU-30) as `imgr kit convert`, listing what it would
  change before `--apply`. It leaves the Python tools' folder in place, unused.*
- **R-XJZV** (target) This project's own kit carries none of the Python kit: no Python
  tools in its folder, no Python kit's version key in its config, and nothing in the
  project (code, tests, docs, ignore files) that depends on them or names them as current.
  Past entries (intent, experiments, research) stay as they are. (I-3CW2, I-ANDC)
  *Status: built by W-FK1V (audit AU-32).*
- **R-CB47** (target) The kit's tests in `imgr` check its behavior directly, against what
  the requirements ask, not by comparing with the Python tools or with frozen snapshots of
  output. Their coverage is at least what the parity tests gave: every scenario and
  assertion those tests made is checked, and line coverage of the kit's code is no lower
  than with the parity suite. (I-HXWN, R-PJP0)
  *Status: built by W-G4PZ (audit AU-34). Line coverage of internal/kit was 85.8% with the parity suite (at ce908b1) and is 85.9% with the new tests, as the worker reports.*
- **R-2C9H** (target) Onboarding a new project, with the kit integrated or separate,
  uses the kit's files built into the `imgr` executable, so setup needs no external
  source or download. (I-AXBX)
  *Status: built by W-3HF6 (audit AU-29).*
- **R-39RH** (target) A project added to the hub without a kit can be onboarded from
  within its steward chat. The steward follows the onboarding guide, asking the owner the
  setup questions in the chat; once the owner has seen the dry run and said yes, it runs
  `imgr init` and commits the setup files. The config cites the owner's setup answers by
  their hub message IDs. The owner's words about the project said before the kit existed
  can then be captured as the project's first intent entries. (I-6DW4, I-8EWP, D-43CR)
  *Status: built by W-8TB5 (checked by global audit AU-9).*
- **R-M8Z7** (target) Onboarding advises raising Claude Code's session retention and
  offers to set it, at the user level only, never in the project's settings. `imgr kit
  check` notes a retention that is unset or short. (I-XHX9, I-QJMJ)
  *Status: built (the onboarding guide, `imgr kit retention`, `imgr kit check`).*

## Writing

- **R-626F** (target) The project's documents, code, comments, UI text and commit messages
  use American spellings, not British ones. The owner's own words (intent entries and
  quotations of them) stay as written. (I-TZMG)
  *Status: built by W-MQHY (audit AU-3): documents, code, UI text and the kit's starter
  files are in American spelling. The vendored DCG code and its notice keep theirs, and
  decisions, lessons and experiments are records and keep their wording.*
- **R-C3ME** (target) The UI runs in an application window of its own that uses the
  platform's system web view (WebView2 on Windows) and ships no browser engine, with the
  tray kept. Its platform calls are the project's own code, not a library or framework,
  arranged so Linux and Mac versions need only minor platform-dependent changes; the UI
  isn't rewritten natively. Windows first: WebView2 is started through the runtime's own
  loader entry point, with no loader DLL shipped; if it can't be started, the hub opens the
  owner's browser instead and says why. Console mode and opening the owner's browser stay
  available. (I-H6GE, I-5VH0, I-PETH)
  *Status: partly built. Windows: the per-platform seam by W-KT6V; the WebView2 window,
  its cookie, the browser fallback and "Open in browser" by W-X9EV (audit AU-19); outside
  links and the new-window guard by W-23VC. The owner has used the window on screen and
  pasted and dropped files in it; the new-window guard's registration was fixed by
  W-9KRS, and dropped files no longer open a second window. Mac and Linux deferred.*
- **R-TKJG** (target) Clicking the window's X quits the application, as does Quit on the
  tray's right-click menu. While any run is going, either one first warns the owner and
  offers two choices: keep running, or quit anyway and end the runs. A setting, "close
  when minimized", when on makes a minimized window leave the task bar and show only in
  the tray; when off, a minimized window shows in the task bar like any other
  application. On Windows the warning is a standard Windows dialog. (I-H6GE, I-5VH0, I-PETH)
  *Status: built for Windows: the shared quit check and the setting by W-KT6V (audit
  AU-18); X, Alt+F4 and the task bar's Close through it, and hiding to the tray on
  minimize when the setting is on, by W-MZ7W (audit AU-20). The owner has checked on
  screen that X warns while a run goes on and keeps it running, and that minimizing
  behaves as set with the setting on and off.*
