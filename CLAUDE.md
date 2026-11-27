# Intent Manager — working rules for agents

A personal tool that drives the Claude Code CLI through an intent-first method (intent, spec, plan, work, code), with every output traceable to the owner's words.

## Project rules

### Verbatim means the owner's words, not every character (I-VE32)

The generated rules below say intent is verbatim and never edited. In this project that
is read as follows, and this section wins where the two differ.

An intent entry holds the owner's literal words. It is never a paraphrase, a summary, a
rewrite or an interpretation: those can change the meaning. Light edits that leave the
meaning alone are allowed:

- **Redaction for privacy or safety:** a key or other secret, a home-directory path, a
  personal detail. Replace it with a short marker in square brackets (`[projects]`,
  `[REDACTED:<hash>]`).
- **Dictation cleanup:** speech-to-text slips, filler words, false starts and repeated
  words, and plain typos.

When editing:

- Edit only when there's a reason. The default is still the words as typed.
- If you can't tell whether an edit changes the meaning, don't make it.
- Say so in the entry's front matter: `redactions:` for what was removed, `edits:` for
  cleanup (for example `edits: dictation cleanup`). The untouched words stay in the
  session transcript in the private record.
- The extractor copies messages as typed and can only redact secrets
  (`--redact-secrets`). For any other edit, write the entry by hand and commit it with
  `python intent-kit/tools/entry.py intent --slug <name> --file <draft>`, keeping the
  `captured_from: session <id>` and `message_timestamps:` lines so `--list` still marks
  the message as captured.
- Once committed, an entry is still append-only. A later correction is a new entry.

## How this project keeps its record

This project follows the intent-kit method. Everything the kit adds is in `intent-kit/`: `intent-kit/METHOD.md` explains the method, and the working rules below are generated into `intent-kit/METHOD-RULES.md` from `intent-kit/config.json`. Project-specific rules belong in this file, not that one.

@intent-kit/METHOD-RULES.md
