---
id: D-9H1N
date: 2026-11-28
status: provisional
from: [I-9VVC, I-NDC3, I-EFZ4, I-GH7J, I-DYV8, R-ANHM, R-KVHS, R-9MZ5]
agreed_by: []
---
# How the command guard ports DCG

**Decision:** Choices made while porting DCG's rules into the guard, for the owner to confirm
or overturn (I-4XFH).

1. **DCG's rules are data, under DCG's licence.** The 2,048 rules of DCG's 104 packs, and its
   own test cases, are extracted from its Rust sources by `scripts/dcg/` into
   `internal/guard/dcg/`. That directory carries DCG's licence with its rider unmodified, as
   the rider requires of derivative works, and its NOTICE says the guard's evaluation code
   (`internal/guard`) is under the same licence. The regular-expression engine
   (`internal/guard/rx`) is general and isn't derived from DCG.
2. **Our own regular-expression engine.** 868 of DCG's rules use lookaround, atomic groups or a
   backreference, which Go's `regexp` can't run. With no outside dependency allowed (I-GH7J),
   the guard has its own backtracking engine with a step budget. It gives the same matches as
   Go's engine on every rule Go can run, over every DCG test command. Running out of budget
   makes the command unverifiable, never allowed.
3. **DCG's default packs.** The core packs (git, filesystem), system.disk, and the Windows
   filesystem and system packs, which apply to every command because the hub runs on Windows
   (as DCG does on Windows). That means `rm -r` in Git Bash is read as PowerShell's
   `Remove-Item` alias too. The other packs (cloud, databases, containers, ...) are there but
   off; turning them on would be a later setting.
4. **Severity as DCG's default policy:** critical and high deny; medium and low let the
   command run.
5. **Unverifiable means denied.** Where DCG would ask a person (a command it can't finish
   analyzing, text it can't see piped into a shell, a shell running a variable), the guard
   denies, as DCG does for unattended agents. Workers are unattended.
6. **A Bash command in Windows syntax is also read as PowerShell and as cmd**, deny wins, as
   DCG does for commands whose dialect it can't tell.
7. **What is ported, and what isn't.** DCG's evaluator is about 3 MB of Rust; the guard
   re-implements its pipeline in a smaller form: segments, wrapper stripping, command-name
   normalization, data masking, nested commands (`bash -c`, `eval`, `ssh`, `watch`,
   `parallel`, `find -exec`, `docker`/`kubectl exec`, PowerShell `-Command` and
   `-EncodedCommand`, `cmd /c`, here-documents, here-strings and pipes into shells, command
   substitutions, scripts written then run), brace expansion, straight-line variables, static
   `cd`, bash's prompt and startup variables, and the code-decided rules of the default packs
   (git branch deletion, sed `e`, tar helpers, trash and rimraf targets, recursive `rm`
   outside temp directories, credential-file and `.git` writes, protected files, unresolved
   PowerShell delete targets). Not ported: allowlists and allow-once codes, DCG's
   configuration files, other agents' hook formats, the argument parsers of packs that are
   off, and DCG's tree-sitter rules for inline scripts. In their place the guard has a
   smaller set of its own for Python, JavaScript, Ruby, Perl, PHP and Lua: shell commands a
   script runs are evaluated, and recursive deletes, deletes of protected paths and writes to
   credential files are blocked.
8. **Measured, with floors.** `TestDCGCases` runs DCG's own test cases and fails if the share
   decided as DCG does drops below a floor per kind of case. At the time of writing: single-pack
   cases about 97% (blocks) and 95% (allows); integration cases 96% and 78%; DCG's corpus 91%
   and 94%. Where the port differs on a command DCG allows, it is mostly stricter.

**Why:** I-9VVC asked for the port; I-NDC3 settled the licence reading.
**Alternatives considered:** a hybrid with DCG's Rust binary (ruled out by I-GH7J); only the
regexes Go can run (a weaker guard, ruled out by I-DYV8).
**Revisit if:** the owner wants more packs on, allowlists, a person asked instead of a deny, or
the stricter cases get in workers' way.
