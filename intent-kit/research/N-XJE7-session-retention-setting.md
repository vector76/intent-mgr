---
id: N-XJE7
date: 2026-11-27
topic: Claude Code's session retention setting (cleanupPeriodDays)
for: [I-QJMJ]
---
# Claude Code's session retention setting

**Summary:** Claude Code deletes its local session transcripts after `cleanupPeriodDays`,
30 by default. The setting is accepted in every settings file, project files included,
but the documentation doesn't say whether a project's value protects only that project's
sessions or how it interacts with sessions started elsewhere. A deleted transcript can't
be resumed.

**How this was read:** by a documentation subagent on 2026-11-27, from the pages listed
below. The setting's own entry in the settings reference could not be retrieved, only its
row in the index, so the points marked *not stated* may be stated there. Nothing was
tested.

## What's known

- **Name and default.** `cleanupPeriodDays`; default 30 days; minimum 1; "setting `0`
  fails with a validation error." (claude-directory, "Cleaned up automatically";
  data-usage, "Data retention")
- **What it deletes.** Files older than the period under the user's `.claude` folder:
  session transcripts (`projects/<project>/<session>.jsonl`), subagent transcripts, tool
  results, file history, plans, debug logs, caches and several others. Auto memory is
  kept. (claude-directory)
- **What it is for.** Transcripts are stored locally "to enable session resumption."
  (data-usage)
- **Resuming.** The transcript folder is what resume, continue and rewind use; deleting
  it removes them for past sessions. (claude-directory, "Clear local data") That a
  session removed by the age sweep can't be resumed follows from this, but is not stated
  in those words.
- **Scopes.** The settings index lists its scope as "Any file": user, project, local and
  managed settings. (settings-reference, index)
- **Per project or global:** *not stated.* The docs don't say whether a value in a
  project's settings applies only to that project's transcripts. The sweep covers the
  transcripts of all projects.
- **Large values, negative values, a maximum, a way to switch cleanup off:** *not
  stated.*
- **When the sweep runs:** *not stated* beyond "Claude Code runs the sweep". `claude -p
  --bare` sessions skip it.
- **No environment variable or command-line flag** is documented as an equivalent.
  `--no-session-persistence` and `CLAUDE_CODE_SKIP_PROMPT_HISTORY` stop transcripts being
  written at all, which is a different thing.

## A second-hand account (unverified)

The owner found a web search summary on 2026-11-27 that says more than the pages above.
It is a generated summary with no page named, so it is *unverified*:

- The sweep is machine-wide, not per project.
- The retention value is read from the merged settings of the session that runs the
  sweep, so a low value in one project's settings (7 days, say) silently deletes
  transcripts from every other project at the next startup sweep.
- It advises setting retention in user or managed settings, and says those "take
  precedence". That last part disagrees with Claude Code's documented order, in which
  project settings override user settings and only managed settings override both
  (settings page). If project settings do win, a high user-level value does not protect
  against a project that sets a low one.

## What it might mean here

Interpretation, not fact.

- **The user-level setting is the one to rely on.** If each session sweeps all projects
  using whatever value is in force for that session, a long value in one project's
  settings would not stop a session in another project, running with the default, from
  deleting this project's old transcripts. The docs don't confirm or rule this out, so
  onboarding should not present a project-level value as protection until it is tested.
- **The kit's record already keeps the transcripts.** Its hooks copy each session's
  transcript into the private record after every turn. What a short retention period
  takes away is Claude Code's own copy, and with it the ability to resume.
- **This matters to the hub**, which parks sessions while they wait for the owner's
  answer and resumes them later (founding design 4.7). A parked session older than the
  retention period could not be resumed.

## Open

- Whether a project-level value protects that project's transcripts from sweeps run by
  sessions in other projects. A test: two scratch projects, an old transcript in each,
  different values.
- Whether a deleted transcript copied back from the kit's record can be resumed.
- What the setting's own entry in the settings reference says.

## Sources

- https://code.claude.com/docs/en/claude-directory.md
- https://code.claude.com/docs/en/data-usage.md#data-retention
- https://code.claude.com/docs/en/sessions.md
- https://code.claude.com/docs/en/settings-reference.md (index row only)
- https://code.claude.com/docs/en/settings.md
