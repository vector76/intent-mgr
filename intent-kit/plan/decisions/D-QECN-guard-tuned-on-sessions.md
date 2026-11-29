---
id: D-QECN
date: 2026-11-28
status: provisional
from: [I-JP7D, R-9MZ5, R-ANHM, D-9H1N, E-6CZB]
agreed_by: []
---
# How the command guard is tuned against the recorded sessions

**Decision:** These choices came out of tuning the guard against the commands that recorded
sessions ran (W-N438). They are for the owner to confirm or overturn (I-4XFH). They refine
D-9H1N's items 3 and 6, for the hook only.

1. **The hook knows the shell.** Claude Code's Bash tool is always bash (Git Bash on
   Windows), so a Bash command is no longer also read as PowerShell and as cmd (D-9H1N item
   6). The Windows filesystem rules about cmdlets, .NET calls and cmd built-ins (Remove-Item,
   rd, del, ...) no longer apply to bash's rm (D-9H1N item 3). A PowerShell or cmd started
   from bash is still read in its own dialect. format and the Windows system rules (diskpart,
   vssadmin, ...) still apply. DCG's own test cases have no dialect, so they are still read
   all three ways. This was the largest single cause of denials.
2. **Recursive deletes inside the session's folder are allowed.** The hook passes Claude
   Code's cwd. These are allowed when every target is written out and below that folder:
   - `rm -r`;
   - `find ... -name X -exec rm -rf {} +` whose start folders are `.` (the session's folder)
     or below it;
   - PowerShell `Remove-Item -Recurse`, with `$env:TEMP` and simple quoted `$s = '...'`
     assignments followed as of the statement that deletes. A loop, a block, a compound
     assignment or the variable cmdlets make a variable unknown.

   None of them may name the folder itself, `.git`, a glob over the folder's top level
   (`rm -rf *`) or a path with `..`. A root, a drive, a home folder or one of its standard
   folders (Desktop, Documents, ...) doesn't count as a project. Deletes inside a temp
   directory after a cd there are allowed too. Deletes outside the folder, or of a variable
   the guard can't resolve, stay denied. Alternative: only paths git ignores or doesn't track.
3. **A redirection into a folder from an earlier command is judged by the file it names.**
   In `> "$SP/x.py"`, where the command never assigns SP, the target is read as `_VAR_/x.py`,
   so the rules still catch `.git/`, `.bashrc`, `.ssh/` and the like. A for loop over plain
   names written out (`for f in a b; do ... > out/$f.txt`) counts as known. These stay denied:
   - `"$F"` alone, `"$S/$F"` and `"$S/../x"`;
   - `$TMPDIR`, unless the hook knows its value;
   - variables the command itself sets in ways the guard can't follow;
   - the same redirections inside ssh or a nested shell.
4. **A script written and then run is judged.** A script that cat or tee writes and the same
   command then runs is judged in the language of what runs it: a shell, or Python, Node and
   the others the guard knows. This also holds when the script is written into a folder from
   an earlier command (`cat > "$SP/x.sh" <<EOF ... EOF; bash "$SP/x.sh"`).
5. **`git branch -d` / `--delete` without force is allowed,** because git refuses to delete
   an unmerged branch. `-D`, `-f`, `--force`, `-M` and `-C` stay denied. This lets 26 of
   DCG's own block cases through; no floor moved.
6. **`git mv` and `.git/info/exclude`:** `git mv` is not judged by mv's rule, and writes to
   `.git/info/exclude` (the ignore list) are allowed.
7. **New rule:** writing a file named `guard-settings.json`, the hub's settings file that
   installs the guard on every run, is denied (rule `guard:hub-guard-settings`). A recorded
   session overwrote it with `{}`.

**Why:** The owner wants the guard tuned so that commands real work uses aren't blocked, as
a backstop to auto mode (I-JP7D, R-9MZ5), while a command it can't analyze stays denied
(R-ANHM). Measured over 22,568 distinct commands from 1,231 transcripts:
- before, 992 of the 22,504 that ran were denied (4.4%);
- after, 313 (1.4%).

The only commands now denied that were allowed before are three Python scripts written and
then run (item 4). The rest of the tuning lets the guard follow variables further: subshells,
&& chains, cd anywhere, `NAME=x cmd`, set and export, and substitutions that only read. That
changes no policy. Experiment E-6CZB has the details.

**Alternatives considered:**
- turning whole DCG rules off: rejected, because it loses the real catches;
- for item 2, only paths git ignores or doesn't track;
- keeping DCG's reading of a Bash command as all three dialects.

**Revisit if:** the owner wants deletes in the session's folder narrowed, `git checkout --`
or `git restore` allowed (30 of the remaining denials), or a stricter guard again.
