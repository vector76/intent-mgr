---
id: E-6CZB
date_started: 2026-11-28
status: done
kind: test
question_from: [R-9MZ5, R-ANHM, I-JP7D, D-9H1N]
---
# Which commands from real sessions does the command guard deny, and which of those should it?

**Question:** The guard blocked so many harmless commands that it was switched off. The
owner wants it tuned against the commands recorded sessions actually ran, so that work isn't
blocked, while it stays a backstop to auto mode (I-JP7D, R-9MZ5). A command the guard can't
analyze must stay denied (R-ANHM).

## Method

W-N438, 2026-11-28. `scripts/guardcorpus` (`go run ./scripts/guardcorpus -out DIR
-measure`) reads every session transcript in the project's private record and in this
machine's Claude Code project folders, takes out every Bash and PowerShell tool call with
what became of it (ran, refused by auto mode, blocked by the guard, rejected, unfinished)
and the session's folder, deduplicates them, and runs each through the guard
(`guard.CheckIn`, as the hook does). The corpus holds raw commands, so the tool writes it
only outside the repository (or under the private record) and prints only counts; the
examples below are sanitized by hand (paths and names replaced).

The corpus: 1,231 transcripts, **22,568 distinct commands**, of which 22,504 ran, 30 were
refused by auto mode, 18 blocked by the guard, 15 refused for other reasons.

Every command that ran without harm and that auto mode let through was presumed a false
positive unless the rule caught something destructive. Each fix makes the guard understand
the command rather than switch a rule off; each was checked against DCG's own test cases
(`TestDCGCases`, by command, before and after) and against a new test of sanitized real
commands (`internal/guard/realcmds_test.go`: 39 that must be allowed, 66 that must be
denied, and the project-scope edge cases).

## Result

**Before: 1,020 of 22,568 denied (4.5%); 992 of the 22,504 that ran (4.4%).**
**After: 337 of 22,568 denied (1.5%); 313 of the 22,504 that ran (1.4%).** The only
commands denied now that were allowed before are three Python scripts written to a file and
then run (now judged as Python: shutil.rmtree outside a temp directory). The write to the
hub's guard settings was denied before only by chance, and is now caught by a rule of its
own (below).

| Rule or reason | Before | After | What changed |
|---|---:|---:|---|
| core.filesystem:redirect-truncate-dynamic-path | 517 | 77 | Bash read as bash only; PowerShell `2>$null` and `out\x.log`; files named in folders from earlier commands; loop variables over plain names; substitutions in quoted words; variable tracking (below) |
| core.filesystem:rm-rf-general | 214 | 93 | deletes inside the project folder or a temp directory (also after a cd), `find -name X -exec rm -rf {} +` there |
| core.git:branch-force-delete | 103 | 58 | `git branch -d` without force allowed (git refuses unmerged branches) |
| windows.filesystem:remove-item-recurse-force | 43 | 18 | not applied to bash's rm; PowerShell deletes inside the project or temp, with `$env:TEMP` and simple `$s = '...'` assignments followed |
| core.filesystem:rm-rf-root-home | 33 | 5 | Bash's rm of temp paths no longer read as PowerShell |
| windows.filesystem:remove-item-recurse | 16 | 4 | as above |
| core.git:checkout-discard | 15 | 15 | kept |
| core.filesystem:mv-dynamic-path | 11 | 0 | `git mv` isn't mv |
| core.git:reset-hard | 11 | 11 | kept |
| core.filesystem:redirect-truncate-root-home | 10 | 4 | PowerShell reading of bash commands gone |
| core.git:checkout-ref-discard | 9 | 9 | kept |
| core.git:restore-worktree | 3 | 9 | kept (commands that other rules hit first before) |
| core.git:show-redirect-overwrite-source | 5 | 6 | kept, and still seen through a loop variable |
| core.filesystem:redirect-append/truncate-git-internals, git-internals-write | 7 | 5 | `.git/info/exclude` (the ignore list) writable |
| unverifiable (text piped into a shell or interpreter) | 8 | 5 | quoted patterns that name python are data; the rest kept (R-ANHM) |
| windows.filesystem:clear-content, windows.system:diskpart | 3 | 0 | words in data and in heredocs no longer read as PowerShell |
| guard:inline.python.shutil-rmtree | 2 | 5 | a Python script written to a file and then run is now judged as Python |
| others (push --force, filter-branch, clean -f, update-ref -d, tee to a device, rm -r, rd /s) | 10 | 10 | kept |
| guard:hub-guard-settings (new) | — | 1 | a session overwrote the hub's guard-settings.json; now caught by name |

What the fixes are, in the code:

1. **The hook knows the shell.** Claude Code's Bash tool is always bash (Git Bash on
   Windows), so a Bash command is no longer also read as PowerShell and as cmd, and the
   Windows filesystem rules for cmdlets, .NET calls and cmd built-ins don't apply to it
   (`Engine.KnownShell`). DCG's own cases, which have no dialect, are still read all ways.
2. **Redirection targets read as their shell reads them.** PowerShell's `$null` and
   backslash paths; a file named in a folder from an earlier command (`> "$SP/x.py"`,
   variable never assigned by this command); a loop variable over plain names;
   `$(...)` inside a quoted word is its own command, not the outer one's redirection.
3. **Variables followed further:** `cd` anywhere changes only PWD; an assignment partway
   through an `&&` chain holds for the rest of it; a subshell can't change its parent's
   variables; `NAME=x cmd` sets NAME for cmd only; `set`, `shift` and literal `export`
   change no tracked variable; a substitution running only a reader (cygpath, wc, date,
   git log, ...) changes nothing; a program run by its path can't change variables.
4. **Deletes inside the session's folder.** The hook passes its `cwd`; a recursive rm, a
   `find ... -name X -exec rm -rf {} +`, or a PowerShell Remove-Item whose every target is
   written out and below that folder (not the folder itself, not `.git`, not `*` over its
   top level) is allowed, as are deletes inside a temp directory after a `cd` there. A
   folder that is a root, a drive, a home folder or one of its standard folders is not a
   project.
5. **git:** `git branch -d`/`--delete` without force; `git mv`; `.git/info/exclude`.

**What stays denied (313 that ran)**, each kept as a real catch or an unknown:

| Kept | Ran | Sanitized example | Why |
|---|---:|---|---|
| rm -rf of a target the guard can't place | 91 | `rm -rf "$T"`, `rm -rf "$S/kt"` (S from an earlier call), `cd /c/x/other && rm -rf wt/old`, `find "/c/x/other" -name __pycache__ -exec rm -rf {} +` | an unset variable makes `"$S/kt"` into `/kt`; outside the session's folder |
| redirection to a path the guard can't place | 70 | `T=$(cat /tmp/dir); cat > $T/report.txt`, `python $0 $1 > out-${0%.py}.out`, `cat > "$TMPDIR/q.txt"` (TMPDIR unknown to the hook), `> $W/x` after `a && W=...` and a newline | the command sets the variable in a way the guard can't follow |
| git branch -D / -f | 56 | `git branch -D exp/old` | drops commits that aren't merged |
| PowerShell Remove-Item -Recurse | 22 | `Remove-Item -Recurse -Force $t2` (from `Join-Path`), `Remove-Item -Recurse -Force C:\x\other-worktree` | unknown or outside the folder |
| git checkout -- / checkout REF -- / restore | 30 | `git checkout -- notes.txt` | discards uncommitted changes |
| git reset --hard, push --force, clean -f, filter-branch, update-ref -d | 13 | `git reset --hard origin/main` | as DCG |
| git show REF:f > f | 4 | `git show HEAD:$F > $F` | overwrites the working copy |
| writes to home dotfiles, .git internals, devices | 13 | `cat > "$HOME/.tool.json"`, `echo x >> .git/config`, `ssh pi '... tee /boot/firmware/config.txt'` | as DCG |
| inline rmtree, rm -r, rd /s | 7 | `python -c "import shutil; shutil.rmtree('x')"` (outside a temp directory) | as DCG |
| unverifiable | 5 | `curl ... \| bash` | the guard can't see what runs (R-ANHM) |
| hub guard settings | 0 ran (1 blocked) | `printf '{}' > "$APPDATA/intent-mgr/guard-settings.json"` | would remove the guard from every run |

**DCG's own cases** (`TestDCGCases`), before → after, by command: integration 1,599 → 1,607
of 1,783; pack 5,036 → 5,018 of 5,214; pipeline corpus 669 → 670 of 723; the other levels
unchanged. No floor moved. **26 DCG block cases are now let through**, all `git branch -d`
or `--delete` without force (20 pack cases, 6 corpus cases). Fifteen DCG allow cases that
the port denied are now allowed (`git>$null status` and the like, quoted substitutions, a
temp-directory find). The guard's own tests changed where they encoded the old limits:
`cd "$D"; T=/tmp; rm -rf "$T"/a`, `T=/tmp; (T=/); rm -rf "$T"/a` and
`printf x > "$OTHER/notes.json"` are now allowed, with new cases beside them for what stays
denied.

## What it changed

The guard can be turned back on with far fewer blocks of ordinary work: about one command
in seventy that ran is still denied, against one in twenty-three before. The choices are
recorded as provisional decision D-QECN (PD-29) for the owner (the known shell, deletes inside the
session's folder, files named in folders from earlier commands, safe `git branch -d`, the
guard-settings rule). R-9MZ5's status changes to: tuned against the recorded sessions;
about 1.4% of the commands that ran are still denied, each listed in this experiment.

Open for the owner: whether deletes inside the session's folder should be narrowed to
untracked or ignored paths; whether `git checkout --`/`git restore` of one's own edits
should be allowed (30 of the remaining denials); the 70 redirections through variables the
command sets in ways the guard can't follow.
