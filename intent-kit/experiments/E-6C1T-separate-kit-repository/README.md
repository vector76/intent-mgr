---
id: E-6C1T
date_started: 2026-11-28
status: done
kind: test
question_from: [R-ZA6B, I-TXT9, I-60Y1]
---
# Do the kit's tools work when the kit is its own repository inside the project folder?

**Question:** R-ZA6B asks that, with a separate kit, the kit's tools commit intent entries,
the vision, requirements, decisions and the session record into the kit's own repository,
never the code repository, and that `kit.py check` passes there (I-TXT9, I-60Y1). The tools
find their repository by asking git from their own folder; inside a separate kit that is the
kit folder itself, not a project that holds `intent-kit/`. What breaks, and what does it take
to make it work while today's layout (the kit tracked inside the project) stays exactly as it
is?

## Method

W-QDD3, 2026-11-28. Two scripts in this folder, run from Git Bash outside the repository:

- `make.sh SRC_KIT DEST LAYOUT` builds a scratch project from a kit folder: a code repository
  with `main.go` and a `CLAUDE.md`, and an `intent-kit/` holding the tools, the commit hook,
  the config, a vision and a requirements file. With `separate`, `intent-kit/` is excluded
  from the code repository through `.git/info/exclude` and is its own repository
  (`core.hooksPath githooks`). The project's `CLAUDE.md` is the upstream's own, without the
  kit's import (R-K2X9), and the capture hooks are in `.claude/settings.local.json`, also
  excluded, so the code repository tracks nothing of the kit's (R-P0TK). With `tracked`, the
  kit is a folder the project tracks, `CLAUDE.md` imports the rules and the hooks are in
  `.claude/settings.json`, as in this project.
- `run.sh PROJECT` runs from the project folder, as the hub and agents do, with a home
  folder of its own (so a made-up session transcript sits where Claude Code would file it, and
  nothing touches the real one): `kit.py record` (the record nested at `intent-kit/record/`),
  `capture_session.py --all --commit`, `extract_human_messages.py --list`, `entry.py intent`
  with and without `--no-commit`, `entry.py docs -m ... --entry <the waiting entry>` (as
  commit-docs runs it), `entry.py docs --entries-only` (as the hub commits waiting entries),
  `entry.py decision`, `entry.py id R` and `kit.py check`, then prints the code, kit and record
  repositories' logs.

By hand, in the separate lab, also: the SessionStart, Stop and SessionEnd hooks fed on
standard input, a capture with `extract_human_messages.py --slug --msg`, and the `Session:`
trailer.

## Result

**Before (the tools as they were before W-QDD3), separate layout:**

- The session sweep found no transcripts and `extract_human_messages.py` couldn't find the
  session: transcript folders were looked for under the kit repository's path, but Claude
  Code runs in the project folder and files its sessions under that.
- Paths came out as `./intent/log/...`: the kit folder relative to its repository is `.`.
  Writing and committing an entry at once worked, but `entry.py docs --entries-only` refused
  its own waiting entry (`intent/log/I-...md isn't an intent entry (./intent/log/...)`), and
  `docs --entry intent-kit/intent/log/...`, a path as read from the project folder, was
  refused too. So both ways the hub commits waiting entries failed.
- `kit.py check` failed: it wanted `core.hooksPath ./githooks`, looked for `CLAUDE.md` and
  `.claude/settings.json` inside the kit repository, and found the rules stale because they
  were rendered with `./` for the kit folder.
- Nothing landed in the code repository: every commit that succeeded went to the kit's.

**What changed** (`kitlib.py`, `entry.py`, `kit.py`):

- `kitlib.py` tells the two layouts apart (`SEPARATE`: the kit folder is its repository's
  top) and knows the project folder (`PROJECT`: the kit folder's parent then, the repository
  otherwise). Repo-relative paths in the kit (`kp`) have no `./`; paths as read from the
  project folder (`pp`, `shown`) name `intent-kit/`; `TOOLS_REL`, in messages and the hook
  command, is `intent-kit/tools` in both layouts, and `TOOLS_DIR` is its repo-relative twin.
  Transcript folders include the project folder's and the code repository's checkouts'.
  `CLAUDE.md` isn't one of the documents `entry.py docs` commits when the kit is separate: it
  belongs to the code repository.
- `entry.py` prints the paths it writes and commits as read from the project folder (as it
  always has in today's layout, where the two are the same), and takes `--entry` either way.
- `kit.py` looks for `.claude/` in the project folder and renders the rules with `intent-kit/`.
  With a separate kit, it neither writes nor requires the import in the project's `CLAUDE.md`
  (R-K2X9: no edit to it). It accepts the capture hooks in `.claude/settings.local.json` as
  well as `.claude/settings.json` (render, check and uninstall alike), so they needn't change
  a file the code repository tracks. Where the fix belongs in the kit's repository, it tells
  people to run git there (`git -C intent-kit config core.hooksPath githooks`), in `check`'s
  messages and in the rendered rules alike. A rule that said `git config core.hooksPath
  intent-kit/githooks`, run from the project folder, would put the kit's commit hook on the
  code repository (found by audit AU-17). The lab renders its own rules and checks that every
  `git` command in them that changes git config names the kit's repository.

**After, separate layout:** every step succeeds, and `kit.py render` leaves the project's
`CLAUDE.md` as it was. Entries, the documents and the decision are
committed in the kit repository; the sessions in the record repository (with the hooks as
well as by hand); the `Session:` trailer is added by the kit's commit hook; the code
repository's `git status` stays clean and its `git log` stays at its single commit. `kit.py
check` passes. Its only note is the transcript-retention one, which comes from the lab's
empty home folder, not the layout.

**After, today's layout:** the tracked lab run with the old tools and with the new gives the
same output and the same commits (files and subjects) once identifiers and hashes are masked.
In this project, the rules render byte for byte as committed, `CLAUDE.md`'s import is
unchanged, and `kit.py check` passes. The hub's tests pass on a clean copy of the tree, with
and without the change.

## Not covered (steps 2 and 3)

- The hub: it runs `intent-kit/tools/...` from the project folder, which works as tested, but
  how it detects a separate kit, which repository its commit messages and checks read, and
  what worker briefs say, are step 2.
- The generated rules' wording assumes a tracked kit ("imported by CLAUDE.md", "`CLAUDE.md`
  ... commit with `entry.py docs`", "ignored by this one"). With a separate kit, nothing
  imports them (R-K2X9), and how agents the hub starts are given them is step 2's.
- How the capture hooks reach sessions in a separate kit (a local settings file, as in the
  lab, or the hub's own settings) isn't settled. The kit only accepts either file.
- The code repository's worktrees don't contain the excluded kit at all. In the separate lab,
  `sync.py` on main and `kit.py uninstall` (a dry run) work; `land.py` and branches weren't
  exercised.

## What it changed

R-ZA6B's tool side is built: the kit's tools work in their own repository. No intent changed.
