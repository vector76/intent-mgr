# Intent

- `log/` holds people's own words, verbatim and dated, each naming its author.
  **Append-only:** entries are never edited. A change of mind is a new entry with `supersedes: [I-xxxx]` in its
  front matter. When reading the log, a superseded entry is history, not the current view.
- `vision.md` is the current view, synthesized from the log. It holds no history.

Intent is allowed to be messy: contradictory, half-formed, sloppy, changing. That's the
point of keeping it verbatim. Asides ("that's interesting, but not now") count as intent
too and get captured.

Intent is the what and the why of the product: what it should do, why, what problem it
solves and why that matters. How the product should work, its architecture and
implementation included, can be intent too; only what has no bearing on the product is
excluded. The owner directing the process ("do this task now", "go
ahead", agreeing that a worker should make a commit) generally isn't intent. A message is
judged by what it says and its context, not by where it was typed. Standing project
rules that only concern how development is managed (where the record lives, say) are
recorded as decisions, not here; a rule that also applies to the product (American
English) can be intent.

## Adding an entry

Extract it from the session transcript with `imgr`; never retype or paraphrase it. Where
`imgr` isn't installed nothing is captured: see `intent-kit/METHOD-RULES.md`.

```
imgr extract <session-id> --list
imgr extract <session-id> --slug short-name --msg 4 5 --tags cost-model
```

`--list` marks with `*` each message that's already in an entry, on main or on your
branch: its words match, or the entry names its session and time (so a redacted entry
still counts). The tool gives the entry a new random identifier (I-K7QM) and commits it on
the branch you're in, so it lands with the rest of that work, or is dropped with it. One entry can span several messages from
the same conversation. Not every message is intent ("go ahead", "looks good"), so
capture the ones that state, refine or change what is wanted.

## Answers to the agent's questions

Some messages only make sense next to the question they answer ("1: yes, 2: no"). For
those, add the questions the words depend on:

```
imgr extract <session-id> --slug short-name --msg 9 \
    --question "Keep a separate attribution file, or add an author: line to each entry?"
```

The tool checks that each question is quoted exactly from the agent's earlier words in
that session. It adds them after the human's words, as a block marked as not intent.
This is a judgment call, not a rule. When a message makes sense on its own, add no
question. When most of it does and one part doesn't, quote only the question that part
needs. Long or awkward text can go in a file (`--question-file`).

Answers given in Claude Code's question dialog show in `--list` as `[dialog]`. Their words
are what the person picked or typed, plus any note they added. An entry made from one
always includes the questions, with the option picked and what it said, because a picked
option means nothing on its own.

## Whose words a message is

A transcript holds more than what the person typed, and the tool leaves out what Claude
Code marks as its own. It errs toward listing: a message it hides can't be captured,
while one it lists can be judged. `--list` marks two kinds for a second look:

- `[program?]`: a program probably sent it, not a person. That covers a script's or
  another session's prompt to a headless session, and the brief a session is started
  with. An entry holds only a person's own words, so the tool refuses to capture one
  unless the person did write it (their own `claude -p "..."`, say): then add
  `--written-by-person`.
- `[inherited]`: it was copied into this session from the one it was forked from. It
  shows `*` if it was captured there. Captured here, its entry cites the session where it
  was said. Capture a session's own messages and its inherited ones in separate entries.

A message that starts with pasted HTML or XML is listed like any other. Only text that
opens with one of Claude Code's own tags (`<system-reminder>`, `<command-name>`) is left
out.

## Light edits

Verbatim means the person's literal words, not every character. An entry is never a
paraphrase, a summary, a rewrite or an interpretation, because those can change the
meaning. Small edits that leave the meaning alone are fine:

- **A redaction**, for privacy or safety: a secret, a path under a home directory, a
  personal detail. Put a short marker in square brackets in its place (`[projects]`).
- **A cleanup** of dictated or hurried text: speech-to-text slips, filler words, false
  starts, repeated words, typos.

The default is still the words as typed: edit when there's a reason, and when you can't
tell whether an edit changes the meaning, don't make it. Write the edited words to a file
outside tracked files and pass it, with a few words on what was edited:

```
imgr extract <session-id> --slug short-name --msg 4 \
    --edited-file <file> --edit-note "home-directory path replaced with [projects]"
```

The note goes in the entry's front matter as `edits:`. The words as typed stay in the
session's transcript in the record. The tool refuses a file that reads as a rewrite, and
`--list` still marks the message as captured. Secrets the scan recognizes need no file:
`--redact-secrets` replaces them.

A committed entry is still never edited. If one turns out to hold something that must
come out, that's a history rewrite for the owner to decide on, not an edit.

## According to whom

Each entry's `author:` is the person who typed the words, taken from the session they
came from: a session is one person's. Each clone is told once who works in it
(`imgr kit whoami --set "<name>"`). That's for knowing whom to talk to
when intent conflicts, not proof of identity.

- **Words are never recorded as someone else's.** When someone passes on another
  person's wishes ("Alice wants X"), capture it with `--on-behalf-of Alice`. The entry
  stays the speaker's, and it counts as the speaker's view of what Alice wants until
  Alice says it in their own session.
- **Agreeing is a new entry**, by the person who agrees.
- **The vision and requirements are written as the consensus** and name no one. Where
  people's intent differs, the vision's open questions say who holds each view.

If something is too candid even for this repo, put it in the private record
(`intent-kit/record/notes/`) and give it an entry with a one-line neutral summary and the record
path (`imgr entry intent --slug ... --file draft.md`), so the trace
stays intact.

After adding entries, update `vision.md` (and `intent-kit/plan/requirements.md`, if affected) so it
shows the new current view, and commit it with `imgr entry docs -m "..."`.

To land an entry and the documents updated from it in one commit, capture with `--no-commit`
(`imgr extract` or `imgr entry intent`): the entry is written and checked, and its identifier drawn and reported, but
it isn't committed. The next `imgr entry docs -m "..."` commits it with the documents, naming
it first (`Add I-K7QM; Vision and R-...: ...`). `--entry PATH` limits that to the entries
named, `--entries-only` commits waiting entries without the documents, and `--no-entries`
commits the documents alone. Don't leave an entry
uncommitted: commit it before you stop.
