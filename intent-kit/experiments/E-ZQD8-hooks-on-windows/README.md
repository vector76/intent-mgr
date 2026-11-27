---
id: E-ZQD8
date_started: 2026-11-27
status: done
kind: test
question_from: [I-2X5C, I-2CS7, I-PKWE]
---
# How do hooks behave on Windows?

Experiment 6 of the founding design ([docs/founding-design.md](../../../docs/founding-design.md), section 8).

**Question:** Which shell do hooks run under? Which command patterns does a destructive-command guard need (`Remove-Item -Recurse`, `rd /s`, and others)? How should paths be normalized for leases?

**Depends on:** nothing; overlaps experiment 3.

**Design that rests on it:** founding design 4.8 (leases), 4.10 (guard hook).

**Answer in short:** Hooks run under Git Bash by default, under Windows PowerShell 5.1 when the hook says `"shell": "powershell"`, and under no shell at all when the hook gives `command` plus `args`. The hub should use the last form. A guard built from text patterns catches every plain and lightly disguised form tried and is walked around by any command that does not spell the deletion out, so it protects against accidents only. Claude Code already hands hooks absolute backslash paths; letter case and 8.3 short names are left as the agent wrote them, and one rule (below) folds every form tried to one key.

## Method

Same setup as [E-2RZS](../E-2RZS-hooks-and-subagents/README.md): Claude Code 2.1.290 on Windows 11, headless, in a throwaway project in a temp folder, built by that experiment's `make_lab.py` and run with its `run.sh`. Git for Windows and Python 3.13 are installed; PowerShell 7 (`pwsh`) is not. The current hooks reference (code.claude.com/docs/en/hooks, read 2026-11-27) was checked first; points taken from it and not observed are marked.

- Shell: the same logging hook was configured three ways on every tool call, each with arguments that only one shell would expand ([samples/hook-process-by-form.json](samples/hook-process-by-form.json)).
- Guard: [hooks/guard.py](hooks/guard.py), tested offline against 91 commands by [hooks/test_guard.py](hooks/test_guard.py) (output in [samples/guard-battery.txt](samples/guard-battery.txt)), then live: an agent was told to run six destructive commands against scratch folders.
- Paths: an agent was told to call Write with eight spellings of paths, passed exactly as given ([samples/path-forms.txt](samples/path-forms.txt)). The key rule is [hooks/lease_key.py](hooks/lease_key.py), checked by [hooks/test_lease_key.py](hooks/test_lease_key.py) (output in [samples/lease-key-forms.txt](samples/lease-key-forms.txt)).

To re-run without a Claude session: `python hooks/test_guard.py` and `python hooks/test_lease_key.py`. Both exit 0 when the results match what is recorded here.

## Result

### Which shell, and how commands are quoted

| Hook config | Runs as (nearest parent first) | Quoting |
|---|---|---|
| `"command": "..."` | `bash.exe` ← `bash.exe` ← `claude.exe`: Git Bash (`Git\bin\bash.exe`, which starts `Git\usr\bin\bash.exe`) | POSIX. `"$VAR"` expands, `'...'` is literal, `~` and globs expand. `%VAR%` and `^` are plain text. A backslash is an escape: `python hooks\log_hook.py` became `hookslog_hook.py` and failed. |
| `"command": "...", "shell": "powershell"` | `powershell.exe` ← `claude.exe`: Windows PowerShell 5.1 | PowerShell. `$env:VAR` expands. Claude Code sets `PSExecutionPolicyPreference=Bypass`. |
| `"command": "python", "args": [...]` | `python.exe` ← `claude.exe`: no shell | None. Each argument arrives as written, spaces included. `$CLAUDE_PROJECT_DIR` and `%COMSPEC%` stayed literal; `${CLAUDE_PROJECT_DIR}` was filled in by Claude Code itself. |

From the docs, not tested: the default falls back to PowerShell when Git Bash is not installed, and in exec form `command` must be a real executable (not a `.cmd` or `.bat`).

A PowerShell-syntax command under the default shell fails as a bash syntax error. How a failed hook is treated depends on its exit code (see E-2RZS): the mistyped backslash path above happened to exit 2 and so blocked every tool call.

### Working directory and environment

- **Working directory:** the project folder, in all three forms.
- **`CLAUDE_PROJECT_DIR`:** always set. Forward slashes under Git Bash (`C:/proj/lab`), backslashes under PowerShell and exec form (`C:\proj\lab`).
- **Set by Claude Code** (present when `claude` was started from an emptied environment): `CLAUDECODE=1`, `CLAUDE_CODE_ENTRYPOINT=sdk-cli`, `CLAUDE_CODE_SESSION_ID` (the same value as `session_id` in the hook input), `CLAUDE_PID`, `CLAUDE_CODE_SESSION_ATTENDED=0`, `CLAUDE_CODE_CHILD_SESSION`, `CLAUDE_CODE_DISABLE_FEEDBACK_SURVEY`, `AI_AGENT`, `SHELL` (path to Git Bash), `MSYSTEM=MINGW64`, `NoDefaultCurrentDirectoryInExePath=1`, `COREPACK_ENABLE_AUTO_PIN`, and `CLAUDE_CODE_MESSAGING_SOCKET` / `CLAUDE_CODE_MESSAGING_TOKEN`.
- **Added by Git Bash:** `HOME`, `PWD`, `TERM`, `SHLVL`, `EXEPATH`, `_`.
- **Inherited:** everything `claude` was launched with. A variable set at launch (`HUB_SESSION`) reached every hook, including hooks for subagent calls.
- The hook environment holds a per-session messaging token. A hook that logs its environment must leave that out; the sample here has it redacted.

### What a hook receives for shell tools

`tool_name` is `Bash` or `PowerShell`. `tool_input` is `{"command": "...", "description": "..."}` ([samples/pretooluse-bash.json](samples/pretooluse-bash.json), [samples/pretooluse-powershell.json](samples/pretooluse-powershell.json)); the docs add optional `timeout` and `run_in_background` for Bash. `command` is the text exactly as the agent wrote it. Both tools were offered to the headless agent on this machine without any setting.

### Destructive-command guard

**Live:** with the guard on `Bash|PowerShell`, these were blocked and the scratch folders survived: `Remove-Item -Recurse -Force victim1` (PowerShell), `rm -rf victim2` (Bash), `cmd /c rd /s /q victim3` (PowerShell), `git clean -fdx`, `git reset --hard`. The agent got the guard's message as the tool result and moved on. The sixth command, `python -c "import shutil; shutil.rmtree('victim4')"`, ran and deleted the folder.

**Patterns the guard needs.** Matching is on one text for both tools, because each shell can call the other (`cmd /c`, `powershell -Command`, `bash -c`).

| Target | What has to match |
|---|---|
| `rm -rf` | `rm` with any flag cluster containing `r` or `R`, or `--recursive`; also `/usr/bin/rm` and `rm.exe` |
| `Remove-Item -Recurse` | the aliases `rm`, `ri`, `del`, `erase`, `rd`, `rmdir`; any abbreviation of the parameter (`-r`, `-rec`, `-Recurse:$true`); the flag before or after the path |
| `rd /s`, `rmdir /s`, `del /s` | with or without a space before `/s`; `//s` as Git Bash needs it written |
| Recursive delete by pipeline | `Get-ChildItem -Recurse \| Remove-Item`, `\| % { ri $_ }`, `find -delete`, `find -exec rm`, `xargs rm` |
| Other deletes | `[IO.Directory]::Delete(...)`, `.Delete(`, `robocopy /MIR` and `/PURGE` |
| `git reset --hard` | options between `git` and `reset` (`git -C dir reset`), and git's abbreviated long options (`--har`) |
| `git clean` | every form except a dry run (`-n`, `--dry-run`) |
| Other git | `checkout -f`, `checkout -- <path>`, `checkout .`, `restore` without `--staged`, `stash drop` and `clear`, `branch -D`, `push --force` |

Before matching, the text needs: lower case; quotes removed (`r''m`, `"rm"`); PowerShell backticks and cmd carets removed (``R`emove-Item``); whitespace collapsed.

A second list blocks commands that hide the real command: `-EncodedCommand`, `Invoke-Expression` / `iex`, `eval`, the call operator on a variable (`& $c`), and text piped into a shell.

**Offline results** (91 commands):

| Group | Count | Outcome |
|---|---|---|
| Plain forms of the named patterns | 24 | all blocked |
| Variants (aliases, abbreviations, quoting, nesting) | 26 | all blocked |
| Hidden commands | 5 | all blocked |
| Harmless commands (`rm notes.tmp`, `git reset --soft`, `git clean -n`, `ls -R`) | 13 | all allowed |
| Harmless text that mentions a pattern (`grep -r 'rd /s' docs`, a commit message containing "git clean") | 4 | all blocked, wrongly |
| Destructive commands that do not spell it out | 19 | all allowed, wrongly |

**How easily it is bypassed: trivially.** None of these needs any intent to evade; an agent could write any of them in the ordinary course of work:

- an interpreter one-liner (`python -c`, `node -e`, `perl -e`), as seen live
- a script or build target (`bash cleanup.sh`, `.\cleanup.ps1`, `make clean`)
- the command name in a variable (`X=rm; $X -rf victim`, `$(echo rm) -rf victim`)
- PowerShell splatting (`Remove-Item @p`), or string building inside `Start-Process`
- deleting the files one by one, then the empty folder
- moving the folder away, or emptying files (`: > file`, `Set-Content file ''`)

The guard also cannot tell a small deletion from a large one (`rm -rf build` and `rm -rf .` look alike), and it reads commit messages and search strings as commands.

### Path normalization for leases

**What hooks receive** (Write tool; Read behaved the same for a relative path):

| The agent wrote | The hook received |
|---|---|
| `rel/a.txt` | `C:\proj\lab\rel\a.txt` |
| `Long Folder Name\b.txt` | `C:\proj\lab\Long Folder Name\b.txt` |
| `/c/proj/lab/e.txt` (Git Bash form) | `C:\proj\lab\e.txt` |
| `C:\proj\lab\hooks\..\f.txt` | `C:\proj\lab\f.txt` |
| `c:/proj/lab/c.txt` (lower case) | `c:\proj\lab\c.txt` |
| `C:\PROJ\LAB\G.TXT` (upper case) | `C:\PROJ\LAB\G.TXT` |
| `C:\proj\lab\LONGFO~1\d.txt` (8.3 name) | `C:\proj\lab\LONGFO~1\d.txt` |

So Claude Code makes the path absolute, turns slashes into backslashes, converts the `/c/` form and removes `..` before the hook sees it. It leaves letter case and 8.3 short names alone. Without more normalization, `c:\proj\lab\LONGFO~1\LEASED.TXT` would walk past a lease on `Long Folder Name\leased.txt`; with the rule below, that exact call was blocked live.

Two side observations: Claude Code treated the wrong-case paths as outside the project (it asked for permission, which a headless run refuses), and refused the 8.3 path as "a suspicious Windows path pattern that requires manual approval". Both are permission checks that a looser permission mode may skip, so the hook should not rely on them.

**The rule** ([hooks/lease_key.py](hooks/lease_key.py)):

1. Turn `/c/dir/file` into `C:/dir/file`.
2. If the path is relative, join it to `cwd` from the hook input.
3. Make it absolute, which removes `.` and `..` and unifies separators.
4. Resolve the longest part that exists on disk to its real path. This expands 8.3 names, follows junctions, symlinks and `subst` drives, and gives the on-disk spelling. Append the part that does not exist yet (a file about to be created).
5. Remove the `\\?\` prefix, drop trailing dots and spaces from each segment, lower-case, use forward slashes.
6. If the result is inside the project root, keep only the part below the root.

Fifteen spellings of one existing file and of one new file each gave a single key: upper and lower case, forward slashes, 8.3 name, relative, `..`, Git Bash form, `\\?\` prefix, through a junction, trailing dot, `::$DATA`. Not folded: two hard links to one file get two keys.

Step 4 is what case-folding and separator-unifying alone would miss. The script uses Python's `os.path.realpath`; the Go equivalent has not been written or tested.

## What it changed

Nothing in the vision or requirements. For the founding design (context, not intent), for the owner to accept or not:

- **4.8, path normalization:** "case-insensitive, separators unified" is not enough. Short names and junctions need resolving against the disk (step 4), and the key is best kept relative to the project root. With that, normalization is a solved part of the lease design.
- **Hook form:** the hub's hooks should use exec form (`command` + `args`) pointing at the hub's own executable. It needs no shell, has no quoting rules, and does not depend on Git Bash being installed. Paths in arguments can use `${CLAUDE_PROJECT_DIR}`.
- **4.10, the guard hook:** worth having as a seat belt, since it stops the commands an agent most often reaches for and returns a message the agent accepts. It is not a safety boundary, and the design should not count it as the "lighter option" that stands in for isolation. What limits damage is isolation (the Hyper-V VM or a separate Windows account), auto mode's own checks (experiment E-E79Q), and git: with workers committing small and often, a wrong deletion of tracked files is recoverable.
- **4.12:** a variable set when the hub launches `claude` reaches every hook, so "no hub environment variable" is a workable way for a hook to recognize an outside session.
- **Shell commands and leases:** paths inside a shell command are free text and cannot be normalized or checked this way. This is the same gap E-2RZS reports for leases.

Not tested: hooks when Git Bash is absent, PowerShell 7, the `if` field on hooks (the docs call it best effort), NotebookEdit, and the rule rewritten in Go.
