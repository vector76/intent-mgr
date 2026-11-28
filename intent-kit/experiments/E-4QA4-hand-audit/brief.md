# Hand audit of the intent-mgr project: common brief

The repository is at the repository root (a Go program, "Intent Manager",
that drives Claude Code headless; it follows the intent-kit method). Read CLAUDE.md and
intent-kit/METHOD-RULES.md first: they define the layers (intent log, vision, requirements, decisions,
research, experiments) and the rules a reconciled project meets.

The owner wants to know where the project's record has drifted from what was actually said and built.
Drift can come from anything: work done outside the tool, an imperfect recording, a misreading of what
was done, an aborted session. Don't assume where it starts; check the content itself.

You audit ONE link of the chain (your task below). This is an experiment: we also want to learn which
checks find real problems and which produce noise.

## Hard rules

- READ-ONLY. Do not edit, create, move or delete any file in the repository, do not commit, do not run
  the intent-kit tools that write entries (extract_human_messages.py without --list, entry.py, land.py,
  sync.py). Running tests and read-only commands is fine.
- Write your findings ONLY to the file named in your task, inside a scratch folder outside the
  repository.
- intent-kit/record/ is a private record (raw transcripts). You may read it, but don't quote more than
  a short phrase from it in your findings, and never secrets or personal details.
- Be concrete and verifiable: every finding names a file and line (or an ID) and gives evidence. Don't
  report style nits. Don't invent problems to fill the list; an empty area is a valid result.
- If something is ambiguous, say so in the finding rather than deciding it.

## Findings file format (markdown)

Start with a line `Checked: <what you covered, with counts>`, then one block per finding:

```
### F<n>: <one-line statement of the discrepancy>
- kind: <uncaptured-intent | misreading | unsupported-claim | missing-from-vision | stale | contradiction | missing-requirement | requirement-mismatch | status-wrong | not-built | partly-built | contradicted-by-code | untraced-code | decision-issue | other>
- where: <file:line or ID>
- evidence: <what you saw, briefly, with references>
- fix: <the concrete change that would reconcile it>
- who: <steward (an agent can fix it under the rules) | owner (needs the owner's decision)>
- confidence: <high | medium | low>
```

End with `Notes for the automated audit:` — a few lines on what was worth checking, what was noise, what
was hard, and roughly how much reading it took.

Your final reply to me: the path of your findings file and a 3-line summary (number of findings by kind,
the most important one).

## The six tasks

Each subagent was also given one task naming its link and findings file (see the experiment's README).
