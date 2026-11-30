# Onboarding a project

Instructions for the agent that brings a project into the intent-kit method, new or
existing, with `imgr`. Everything it needs is built into `imgr`: no copy of intent-kit, no
download and no Python. The owner usually starts it by saying something like *"set this
project up with the intent kit; run `imgr init --guide`"*. Run the session **in the
project's own folder** (its main checkout), so the session's transcript belongs to that
project.

What the project gets is the method, not a history: the starter documents, `METHOD.md`
(the philosophy, written into the kit folder: read it first, you'll be explaining it), a
generated `METHOD-RULES.md`, the commit hook and the capture hooks. Its intent log,
decisions and lessons start empty, and fill with its own. The kit files are `imgr`'s: the
hooks and the rules run `imgr`, and the config names the version of the kit files that
wrote them (`imgr_kit_version`), so an older `imgr` refuses to touch them.

All of it goes in **one folder**, `intent-kit/` unless the owner picks another name, so it
never mixes with the project's own files: the commit hook, the config, the intent log, the
vision and plan, any optional layers and the private record. It has its own `.gitignore`
and `.gitattributes`, which apply only inside it.

## Two layouts

- **Integrated** (the default). The project's repository tracks the kit folder. Outside
  it, `CLAUDE.md` gets one import line and `.claude/settings.json` gets the capture hooks;
  a new project also gets a `README.md`. A change's intent, spec and code land together on
  one branch.
- **Separate** (`--separate`). The kit folder is a git repository of its own inside the
  project folder, and the project's repository ignores it through `.git/info/exclude`.
  Nothing tracked by the project's repository is changed: no `CLAUDE.md` edit, the capture
  hooks go in `.claude/settings.local.json` (excluded the same way), and the commit hook is
  set in the kit's repository only. It suits a code repository that isn't the owner's to
  fill with a record, such as an upstream they contribute to. The kit folder must be
  `intent-kit/` in this layout.

## 1. Look before asking

- Is the folder empty, or an existing repository? Is it the main checkout and not a
  worktree (`git rev-parse --git-common-dir`)? Which branch is the main one?
- Is there already a `CLAUDE.md`, `.claude/settings.json`, an `intent-kit/` folder,
  `core.hooksPath` or `.git/hooks/prepare-commit-msg`? `imgr init` merges into the first
  two and stops on the rest. A dry run (step 3) lists what's in the way.
- Remotes: is any of them public? Does the project use worktrees (`git worktree list`)?
- For an existing project: are there earlier Claude sessions in this folder? They're in
  `~/.claude/projects/<folder name with every non-alphanumeric character as ->/`.
- **imgr**: `command -v imgr` (bash) or `Get-Command imgr` (PowerShell). The hooks run it;
  the person working in the project needs it on their PATH.
- **git**: `git --version`. The tools need `git merge-tree --write-tree --merge-base`,
  which came in git 2.40.
- **How long Claude Code keeps sessions.** Does the user's own `~/.claude/settings.json`
  set `cleanupPeriodDays`, and to what? Does any settings file in the project set it?
  After setup, `imgr kit retention` shows it.

## 2. Ask the owner

Ask conversationally, a few questions at a time, and say what each choice changes. Let the
owner answer in their own words: the answers are cited from the config by session and
message, so their exact words stay in the record. Don't fill answers in for them. Where
there's a default, say what it is.

| Choice | Options | What it changes |
|---|---|---|
| What to call the owner | free text; suggest the name the dry run shows | Whose sessions and intent these are. Kept in this clone's git config, not in the project (`--me`) |
| Name and a one-line summary | free text | README, CLAUDE.md, vision heading (`--name`, `--summary`) |
| Layout | **integrated** (default) or separate | Whether the project's repository tracks the record, or the kit is a repository of its own (`--separate`) |
| Visibility | **confidential** (default) or publishable | Privacy rule: confidential means no public remote and generic web queries; publishable means keeping personal details and home-directory paths out of the repo |
| Layers | any of research (N-), concepts (C-), experiments (E-) | Folders, entry kinds, and the rules that go with them (`--layers`) |
| Stances | wide-search, forward-plausibility, or none | Extra rules: don't narrow the search early; judge plausibility by enabling milestones rather than consensus (`--stances`) |
| Landing | **linear** (rebase and fast-forward, default) or merge | How `imgr land` and `imgr sync` behave (`--landing`) |
| Push on landing | **yes** (default) or no | Whether `imgr land` pushes main to every remote (`--no-push`) |
| Agents | **Claude only** (default) or any | Other agents leave no transcript; the rule says so (`--agents`) |
| Backplane | yes or **no** | Backplane-specific rules; skips its `[Backplane]` reports when extracting intent (`--backplane`) |
| Kit folder | **intent-kit** (default) | The one folder everything the kit adds goes in, integrated layout only (`--kit-dir`) |
| Record remote | **local only** (default), an existing private repo, or a new one | Whether the record ever leaves this machine (`--record-remote`). See below |

**Where the record lives.** Offer all three as equal choices, and don't steer toward a
remote:
- **Local only, no remote.** The record never leaves this machine. This is somewhat safer
  for privacy: there's no server copy to misconfigure or leak. The cost is no backup and no
  sharing unless the owner arranges that some other way. A remote can be added later.
- **An existing private repository**, on any git server, given as any URL `git` accepts.
  If it's empty, the record is pushed to it. If it already holds this project's record
  (from another machine, say), it is checked out into `intent-kit/record/`.
- **A new one.** It must be **private** and empty. Usually the owner creates it and gives
  you the URL. If they'd like you to create it, and it's a plain git location you can
  reach, use plain git once they've said yes to that exact location (`git init --bare
  <path>`). Don't use a hosting service's own tool or API unless the owner asks for it.

Whoever creates the remote, ask the owner to confirm it's private: that can't be checked
in a way that works on every host. Given a URL, `imgr init` checks it can reach it before
writing anything.

**What to call the owner.** Ask "What shall I call you?" and offer the suggestion the dry
run shows as "recorded as": Claude Code's name for the signed-in account, else git's
`user.name`, never an email address. It isn't proof of identity; it's there so that, when
intent from several people conflicts, they know whom to talk to.

**How long Claude Code keeps sessions.** Not a project choice, but raise it. Claude Code
deletes its own copy of each session's transcript after `cleanupPeriodDays`, 30 days by
default, and a deleted session can't be resumed. If the user's settings leave it unset or
short, tell the owner, suggest 9999 days and, only with their yes, run `imgr kit retention
--set 9999` after setup. It changes the user's own settings, which apply to every project
on the machine; say so. **Never set it in the project's settings**: a project's value
overrides the user's for every project's cleanup.

Some things are fixed, not choices; say so if they come up: the record is always a separate
private git repository (`intent-kit/record/`, ignored); everything the record keeps travels
with its branch; identifiers are random (I-K7QM) and checked against every branch the tools
can see.

## 3. Dry run, then init

```
imgr init [<project folder>] --name "..." --summary "..." [--separate] \
    [--visibility publishable] [--layers research,experiments] [--stances wide-search] \
    [--landing merge] [--no-push] [--agents any] [--backplane] [--main-branch NAME] \
    [--kit-dir <folder>] [--record-remote <private url>] [--me "<what to call the owner>"] --dry-run
```

Show the owner the list of what will be added and merged. Then run it again without
`--dry-run`.
- **Integrated, new folder:** it runs `git init`, writes everything, creates the record as
  its own repository, sets `core.hooksPath` and commits the scaffold on main.
- **Integrated, existing repository:** it writes and merges but doesn't commit. `CLAUDE.md`
  keeps everything it had, plus a short section ending in `@intent-kit/METHOD-RULES.md`.
  Show `git status`. With the owner's OK, commit the scaffold on the main branch. Or, with
  `--commit`, it commits exactly what it wrote itself; it then refuses to start if changes
  are already staged, or if `CLAUDE.md` or the settings file it merges into has changes of
  the owner's not yet committed.
- **Separate:** it makes `intent-kit/` a repository of its own and commits the scaffold
  there; the project's repository gets only the two lines in `.git/info/exclude`.

The hooks take effect from the **next** session in this folder. This session's transcript
is still picked up: the next session's start, or a sweep, copies it.

## 4. Record the answers in the config, not the intent log

Setting the project up isn't intent about the project, so the onboarding answers don't
become intent entries. The config cites them instead:

```
imgr capture-session --all --commit            # this and any earlier sessions into the record
imgr extract <this session id> --list
imgr kit cite <this session id> --msg 3 --keys visibility
imgr kit cite <this session id> --msg 4 5 --keys layers,landing
```

The session id is in the `CLAUDE_CODE_SESSION_ID` environment variable. `cite` records each
message's session and timestamp under `"sources"` in `intent-kit/config.json`, and `--list`
then marks those messages `c`.

When the project is onboarded from its steward's chat in Intent Manager's hub, the owner's
words reach the steward as hub messages (M-5), not as messages of a Claude Code session:
the steward cites them with `imgr cite-setup M-5 --keys visibility` and captures intent with
`imgr capture M-6 --slug ...`, and `imgr kit cite` and `imgr extract` don't apply.

The project's intent log starts with **the owner's first words about the project itself**.
If they've already said what it is in this session, capture those messages
(`imgr extract <this session id> --slug first-braindump --msg 6 7`). If they haven't, ask
for their first braindump and capture it the same way. A message that mixes setup answers
with intent about the project is intent: capture it, and cite its entry id for the setting
as well. Re-run `--list` and check that every message is marked (`*` or `c`) or isn't
intent ("go ahead", "looks good").

Then write `intent-kit/intent/vision.md` from the entries, each point citing its source and
any contradictions under *Open questions and tensions*; commit it with
`imgr entry docs -m "Vision and config from onboarding"`; and `imgr kit check` must pass.

## 5. Existing projects: history

- **Earlier sessions** were swept into the record in step 4. Offer the owner a backfill:
  list their messages (`imgr extract <session id> --list`) and let the owner pick which
  become entries. Don't capture old messages without the owner choosing them. If some
  earlier sessions were someone else's, capture from them with `--author "<their name>"`,
  only after that person confirms they were theirs.
- **Existing documents** (specs, READMEs, issue trackers) aren't intent: they're someone's
  projection of it. The vision can cite them as context. If the owner says "yes, that's
  still what I want", that statement is the intent entry.
- **Code that already exists** is an artifact. Commits made before onboarding have no
  `Session:` trailer, and that's fine.

## 6. Later

- **Changing a choice** is intent: capture it as an entry, edit `intent-kit/config.json`,
  add the entry's id under `"sources"`, run `imgr kit render` and commit with
  `imgr entry docs`. A layer turned on later also needs its folder and README: running
  `imgr init` on a scratch folder with that layer writes the current wording to copy from.
- **A fresh clone** has no `intent-kit/record/` (it's ignored) and no hooks path. Set the
  hooks path (`git config core.hooksPath intent-kit/githooks`, or `git -C intent-kit config
  core.hooksPath githooks` for a separate kit), then `imgr kit record [--remote <url>]`,
  then `imgr kit check`.
- **Another person** in their own clone is asked what to call them at their first session
  (`imgr kit whoami --set "<name>"`).
- **Secrets in the record**: `imgr record-secrets` lists them masked; scrub only when the
  owner asks.
- **Taking the kit out**: `imgr kit uninstall` shows what it would remove, `--apply` removes
  it. The kit folder, which holds the intent and the record, is left.
