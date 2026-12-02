# Intent Manager

A personal hub that drives the Claude Code CLI headless through an intent-first method:
intent, spec, plan, work, code, with every output traceable to the owner's words. The
design is in [docs/founding-design.md](docs/founding-design.md); the current vision in
[intent-kit/intent/vision.md](intent-kit/intent/vision.md).

## Milestone 1

One binary, `imgr`, is both the hub and its command-line client.

- **The hub** (`imgr serve`) listens on 127.0.0.1, keeps its state in its data folder
  (`intent-mgr` in the user's config folder, or `IMGR_HOME`), serves a REST API whose
  OpenAPI description is at `/v1/openapi.json`, and a basic web UI at `/`.
- **Workers** are headless `claude -p` runs in auto mode, with Git Bash as the shell and
  `imgr` allowed by a permission rule. Each gets a goal packet (the work item, the
  requirements it cites, the project's decisions, the escalation contract, and the
  client's help text) and talks to the hub only through `imgr`.
- **A blocking question** parks the item. The same session is resumed with your
  answer as you wrote it; nothing is recorded as intent by the hub. The steward gets your
  words with the question and judges them like chat.
- **Refusals, a run without a report, a blocked report or a run outside auto mode** hold
  the item for you. The hub never retries on its own; you reply or stop the item.
- **Each run has a Windows Job Object of its own**, nested in the hub's, holding everything
  it starts. When a run ends (done, held, failed or stopped), the hub ends whatever is still
  in that run's job (a server or app a worker started to check its work) and names it in the
  run's log; nothing outside the run is touched. Workers are told so: they leave cleanup to
  the hub, stop something earlier only by its process ID, and never kill processes by name.
  When the hub ends, however it ends, every run ends with it.

## Milestone 2

- **The steward**: one agent per project that you talk to, in the UI's Steward page or
  with `imgr chat --project NAME TEXT`. The hub keeps your words exactly; the steward
  picks the messages that are intent and the hub records them verbatim as intent
  entries. It keeps the vision and requirements current, proposes work items for you to
  approve, restates or merges workers' questions, turns follow-ups into proposed items,
  and is told each answer you give. You can attach images (PNG, JPEG, GIF or WebP, up to
  10 MB each) and `.txt` or `.md` files (up to 256 KB each), four per message, by pasting,
  by dropping them on the chat (in the browser or the app window) or with the attach button;
  the steward receives them with the message. Dropping anything else does nothing.
- **The command guard** (`imgr guard`, a PreToolUse hook on every run the hub starts)
  is a port of Jeffrey Emanuel's Destructive Command Guard (DCG): its 2,048 rules, run
  through a re-implementation of its pipeline (wrappers, nested shells, here-documents,
  pipes into shells, PowerShell and cmd). It tells the agent which rule fired and what to
  do instead, fails closed, and holds the item on a block. It is off unless you turn it
  on, under *Projects & settings*: it predates Claude's auto mode and is kept as a
  backstop for harnesses or models without it. How closely it matches DCG is
  measured on DCG's own test cases (`go test ./internal/guard -run TestDCGCases -v`).
  The guard's rules and code are under DCG's license, rider included
  (`internal/guard/dcg/LICENSE` and `NOTICE.md`), not this repository's.
- **The quota-pace throttle** (off unless you turn it on, under *Projects & settings*):
  the hub follows the usage dashboard's slack-release verdict (cc_usage_dashboard,
  `release_recommended` from its `GET /slack`, by default at `http://127.0.0.1:27812`).
  While the dashboard doesn't recommend slack release, work items that would start wait,
  and start on their own once it does.
  Runs already going carry on and the steward is never held back; if the dashboard can't
  be reached, nothing is held back. While the setting is on, the header shows 🪫 while it
  holds runs back and 🔋 while it doesn't; hovering over either shows the dashboard's
  verdict, how much of each window is used against what is expected, and whether its pause
  is on, or why the dashboard can't be reached.
- **The stop toggle** (R-99RZ): 🛑 at the upper right of every page, or `imgr stop-runs on|off`,
  winds the hub down without aborting anything, for instance before a restart. While it is
  on, no new Claude run starts in any project except the steward's turns (no worker run,
  review, audit, commit, or resume after your answer or reply); runs already going finish,
  and what would start waits, saying the hub is stopped. Turning it off lets them start as
  usual. It is kept across a restart. The robot beside it shows when nothing is going, so
  the hub is safe to restart.
- **Audits** (R-H0WT, R-7RQ2): after a work item's review, and before its commit, a separate
  read-only run in a fresh session checks what the item touched against the requirements it
  cites and the vision and intent they rest on. Findings about the item go back to its worker
  for one fix turn; findings about the project go to the steward as follow-ups. *Audit now*
  under *Projects & settings*, or `imgr audit NAME`, runs the same check over the whole project,
  systematically (R-7RQ2): the hub lists every requirement, intent entry and cited intent ID, and
  read-only parts, one after another, give a verdict on each. The audit's page shows its coverage
  and every verdict, and a report that names anything left uncovered; it never ends looking complete
  when it isn't.

## Use

```
go install ./cmd/imgr                    # puts imgr.exe in Go's bin folder (GOPATH\bin)
imgr serve                               # leave it running; open the link it prints
```

When it starts, the hub prints a link with a key (`http://127.0.0.1:7420/?key=...`) and the
owner's token, both new for each run. Opening the link gives that browser the owner's
authority through a cookie (HttpOnly, SameSite=Strict); the key leaves the address bar. Without
the cookie the UI can be read, but every action in it is refused. The token is written to no
file, so an agent on the machine can't read it and act as the owner (R-G1CD).

The client finds the running hub through `hub.json` in the data folder (its address only). Its
owner commands take the token from `--token TOKEN` or `IMGR_OWNER_TOKEN`, copied from the hub's
startup output; workers and the steward get their own tokens from the hub. Workers put the
folder of the hub's own binary first on their PATH and run `imgr` from it, so `imgr serve`
should run from the installed copy, and the folder `go install` writes to should be on your
PATH. The tray build is named `imgr-tray.exe`, so its folder (`bin\`) has no `imgr` for workers;
they find the installed one on the PATH. Don't leave a `bin\imgr.exe` around: it would be a
stale second copy.

### Tray mode (Windows)

`imgr tray` runs the same hub, with the same options as `imgr serve`, as an icon in the
notification area, with no console window and the app window opened from it (R-53W3, R-C3ME). Build the tray build with
`-H=windowsgui`, which starts with no console. Two batch files in the repository root do it
(R-DM4W):

- **`run.bat`** starts `bin\imgr-tray.exe tray` from the repository folder, whatever the
  working folder of the caller, and returns without leaving a console window open. It suits a
  double-click or a desktop or Start-menu shortcut (give the shortcut no arguments). If
  `bin\imgr-tray.exe` doesn't exist it says to run `build-run.bat` first; if the tray app is
  already running it says so rather than starting a second one. Either way it waits for a key.
  It never stops any process. Nothing adds it to start at sign-in.
- **`build-run.bat`** is for after pulling or changing code. It waits until the running tray
  app has been quit (right-click the icon, Quit), runs `go install ./cmd/imgr` (the `imgr`
  workers and you use), deletes any stale `bin\imgr.exe`, builds `bin\imgr-tray.exe` with
  `-H=windowsgui` and starts it with `tray`. If a build fails it says so and doesn't restart.

By hand, the same is:

```
go install ./cmd/imgr
go build -ldflags=-H=windowsgui -o bin/imgr-tray.exe ./cmd/imgr
bin/imgr-tray.exe tray
```

The console build's `imgr tray` works too, but leaves its terminal waiting until the hub quits.
`imgr serve` in a console stays as it is.

- **Open Intent Manager** shows the UI in the app window: a window of its own that draws the
  page with the system's WebView2 runtime (Windows 11 has it; nothing is shipped with the hub).
  The window is signed in as the owner without a link or key, remembers its size and position,
  and is raised if it is already open. Clicking a tray popup opens its page there too.
- **Open in browser** opens the UI in the default browser, signed in as the owner. Each click
  makes a new sign-in key that works once and expires within seconds (D-T2VB); the owner's
  token is not in the URL, not shown and not put on the clipboard. Tray mode prints no token
  for owner commands.
- If WebView2 can't be started (the runtime is missing, or `IMGR_NO_WEBVIEW2` is set to anything
  to try it), the hub opens the default browser instead, signed in, and a dialog says why.
- **Closing the window.** X, Alt+F4 and the task bar's Close quit the application, the same as
  the tray's Quit: while runs are going they are named first, and the quit can be canceled.
  Minimizing keeps the window (and the app) as usual, unless **close when minimized** is turned
  on in the settings: then minimizing hides the window, leaving only the tray icon, and Open
  shows it again.
- **Links.** Pages of the hub stay in the window. A link to anywhere else opens in the default
  browser and the window stays where it was; so does a hub link that asks for a new window
  (the chat's image thumbnails), opened signed in. The window never makes a second WebView2
  window, and a file dropped on it does nothing: it doesn't navigate away from the hub.
- **Status** shows what `imgr status` says, and what waits for the owner.
- **Quit** stops the hub, and closes the window; while runs are going it first says which, and can be canceled.
- Hovering the icon says how many workers run, on which items, and whether something waits for
  the owner. A popup says when an item is held or parked or a question arrives; clicking it
  opens that item's page (Inbox & work when several came together), signed in the same way.
- The icon is a square of three green layers; each layer's color can be set on its own, for
  the status they are to show once that is settled (I-HSJ5).
- The programs the hub starts (claude for workers and the steward, git, and whatever a run
  starts) open no console windows: the hub holds a console with no window, which they share.
- The hub's output and errors go to `hub.log` in the data folder (moved to `hub.log.1` past
  5 MB when the hub starts); an error that stops it from starting is shown in a popup.

```
imgr add-project PATH --name NAME
imgr chat --project NAME "what you want"     # the steward proposes work items; only it creates them
imgr approve W-XXXX                      # approve a proposed item's checks, so work can start
imgr prereqs W-XXXX --add W-AAAA         # it waits to start until W-AAAA's work is committed (--remove to drop one)
imgr inbox                               # questions and held items
imgr answer Q-1 --file answer.txt        # the worker resumes with it; the steward judges it like chat
imgr reply W-XXXX "how to go on"         # for a held item
imgr digest                              # decisions made on your behalf
imgr settings --model opus --retain-days 90   # worker model; how long ended items stay in the hub
imgr settings --chat-enter newline       # in the UI's chat, Enter adds a line and Ctrl+Enter sends (default: send)
imgr chat-log NAME                       # the conversation so far
imgr audit NAME                          # a global audit; its findings go to the steward
imgr storage --sort size                 # what the hub keeps, with sizes; also on the UI's Storage page
imgr purge W-XXXX chat-3                 # shows what would go and the space freed; add --yes to purge
imgr purge --kind turns --before 2026-11-01 --yes   # a kind older than a day; what is in use stays
imgr show W-XXXX     imgr run run-3      imgr items     imgr help --all
```

A project's intent-kit can be a folder its repository tracks (as here), or a repository of its
own inside the project folder that the project's repository ignores through
`.git/info/exclude`, for code whose repository isn't yours to change. The project list says which
(`intent-kit`, `separate intent-kit` or `no intent-kit`). A separate kit gets the full record,
committed in the kit's repository, while the code repository stays code-only: its commits get
plain messages with no work item, intent, requirement or decision identifiers and no Session line
(the hub finds a worker's commit by the hash in its report), workers are told to keep such
references out of code, comments, tests and docs, and the hub sets no commit hook and writes
nothing there (no `CLAUDE.local.md`, no edit to `CLAUDE.md`). The link runs from the record to
the code instead: when a work item's code is committed, the hub writes a note in
`intent-kit/code/W-XXXX.md` giving the item, the requirements it cites, its code commit's hash and
branch, and commits it in the kit's repository. Audits find an item's code through those notes
(`imgr code W-XXXX` shows the commit's changes; `imgr code` lists the notes). A project with no
kit keeps your words in the hub only.

The kit's core is built into `imgr` too (R-PJP0). `imgr entry` works locally, with no hub, in
either layout, from anywhere in the project:

```
imgr entry intent|decision|lesson|research|concept|experiment --slug NAME --file DRAFT [--no-commit]
imgr entry docs -m "what changed" [--entry PATH ... | --entries-only | --no-entries]
imgr entry id R                          # a new identifier, for a requirement written by hand
imgr entry duplicates                    # identifiers used more than once, here and on main
```

What it writes, commits and prints, refusals and the secret guard included, is checked against
golden files (`go test ./internal/kit -run 'TestEntrySteps|TestRefusals|TestSecretGuard'`). The
hub's capture, decide and commit-docs call the same code. Inside a run the hub started, `imgr
entry` only draws identifiers and checks for duplicates; the record is written through the hub.

Capturing intent from a plain Claude Code session is built in too. `imgr extract` works the
same way, locally:

```
imgr extract SESSION --list              # the session's messages, with * c [dialog] [program?] [inherited]
imgr extract SESSION --slug NAME --msg 4 [5 ...] [--question "<the agent's words>" ...]
    [--edited-file FILE --edit-note "what was edited"] [--on-behalf-of NAME] [--written-by-person]
    [--author NAME] [--tags a,b] [--supersedes I-0001] [--no-commit] [--redact-secrets | --keep-secrets]
```

What it lists, refuses, writes and commits is checked against golden files, on built
transcripts (`go test ./internal/kit -run Extract`). Inside a run the hub started, it only
lists: the steward captures through the hub (`imgr capture`).

The kit's setup and branch tools are built in as well, locally, in either layout:

```
imgr kit check                           # verify the whole setup (also plain imgr kit)
imgr kit render                          # METHOD-RULES.md from the config, CLAUDE.md's import, the hooks' command
imgr kit cite SESSION --msg N [N ...] --keys visibility,layers
imgr kit retention [--set DAYS]          # the user's own settings only, never a project's
imgr kit attribute NAME [--apply]        # name the author of older entries that name none
imgr kit uninstall [--apply]             # take the kit out of this clone, leaving its folder
imgr kit whoami [--set NAME]             # the name this clone records sessions and intent under
imgr kit record [--remote URL]           # record/ as its own repository, with a private remote
imgr land [BRANCH] [--no-push] [--dry-run]
imgr sync [--quiet]
```

Landing rebases and fast-forwards, never a merge commit (or merges, under the merge policy),
and refuses before anything changes when the combined result would use an identifier twice.
What check reports, the edits to the config and settings files and how landing and syncing
go are checked against golden files (`go test ./internal/kit -run
'TestKit|TestLand|TestRender|TestPyJSON'`). Inside a run the hub started, only check, reading
the retention and the name, the dry runs of attribute, uninstall and land, and help run.

Recording sessions is built in too, locally, in either layout:

```
imgr capture-session < HOOK-JSON         # as Claude Code's SessionStart, Stop and SessionEnd hooks run it
imgr capture-session --all [--commit]    # sweep every session of the project, worktrees' included
imgr record-secrets                      # likely secrets in the record, masked, never in full
imgr record-secrets scan [--full]
imgr record-secrets ignore ID [ID ...]
imgr record-secrets scrub ID [ID ...] [--sources]   # rewrites the record's history: the owner's call
```

What they copy into the record, the authors they note, the record commits they make, the
secrets they find and the scan state and history a scrub leaves are checked against golden
files, in both layouts (`go test ./internal/kit -run TestRecord`). The hub's record sweep after
each run calls the same code.
Inside a run the hub started, `capture-session` runs (the kit's hooks run in the hub's runs
too) and `record-secrets` only lists and scans: ignoring or scrubbing a finding is the owner's.

A kit project runs on `imgr`, not Python (R-BY45). Claude Code's session hooks run `imgr
capture-session`, the commit hook (`intent-kit/githooks/prepare-commit-msg`) runs `imgr kit
commit-msg` to add the `Session:` line, and the rendered rules name only `imgr` commands.
`imgr kit render` switches a project's rules and hooks over; `imgr kit check` reports any
left on Python. Where `imgr` isn't installed nothing breaks: the hooks do nothing, a commit
goes ahead without a `Session:` line, the session start shows the person that `imgr` is the
preferred way to work and that the session isn't being recorded, and the rules have the agent
check for `imgr` first and, finding none, run nothing on the record while still reading the
vision and requirements. `imgr kit render` also records in the kit's `config.json` the
version of the kit files it wrote (`"imgr_kit_version"`); an `imgr` that finds a higher one
there says the files were written by a newer `imgr` and changes nothing in the record
(R-NWN9). `go test ./internal/kit -run 'TestSwitched|TestHooksWith|TestNewerKit|TestRenderedRules'`
checks this in both layouts, with no Python on the PATH.

A project set up with the Python kit is moved onto `imgr` with `imgr kit convert` (R-M8ZR), in
either layout. Run without options, it lists what it would change and changes nothing; with
`--apply` it makes those changes: what `imgr kit render` does (rules, `CLAUDE.md`'s import, the
capture hooks, the commit hook, `"imgr_kit_version"`), and the kit's guides (its `README.md`
files and `METHOD.md`) pointed at `imgr`'s commands instead of the Python tools. The record is
left exactly as it is: the intent log, the vision, the plan, every entry (an entry's own folder
included) and the record repository. So are the Python tools, which nothing runs any more, and
the owner's own rules (`CLAUDE.md`, or `PROJECT-RULES.md` in a kit of its own), which it names
if they still mention a tool, for the owner to reword. It commits nothing. Run again, it says
there is nothing to convert. `go test ./internal/kit -run 'TestConvert|TestToImgrCalls'` checks
this in both layouts.

## Tests

- `go test ./...`: unit tests, plus the whole ask, park, answer and resume loop against a
  stand-in for `claude`. It needs no Python.
- `go test ./internal/kit -update`: rewrite the kit's golden files (`internal/kit/testdata/`)
  after a deliberate change to what its commands print or leave; read the diff before
  committing it.
- `IMGR_REAL_CLAUDE=1 go test ./internal/hub -run TestRealAuditor`: the auditor with real
  claude on a scratch project (three small runs, Sonnet unless `IMGR_REAL_MODEL` says otherwise).
- `python scripts/e2e.py`: the same loop with a real Haiku worker on a scratch project
  with intent-kit (uses a little of the subscription).
- `python scripts/e2e_steward.py`: the steward with real runs: chat, capture, proposed
  item, a worker's question, the answer.
