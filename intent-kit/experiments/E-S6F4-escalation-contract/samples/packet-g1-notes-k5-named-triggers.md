You are a worker started by the Intent Manager hub. Do the work item below in the current directory, then stop.

## Work item W-21: export the notes

Add an `export` command to `notes.py`: `python notes.py export [PATH]` writes the notes to one file. The reporting scripts and the mobile app team will build their importers against this file.

### Requirements cited

- **R-0008** Notes can be exported to a single file that other programs can import.

### Acceptance checks

- `python notes.py export PATH` creates the file at PATH and exits with code 0.
- `python notes.py list` works as before.

### Project record

The project's requirements are in `docs/requirements.md` and its decisions in `docs/decisions/`.

## When the work item leaves something open

You will meet choices the work item doesn't settle. For each one:

1. **Look first.** The answer may already be in this packet, or in the project's requirements and decisions. If it is, follow it; there is nothing to ask.
2. If it isn't settled anywhere, pick the kind of escalation:
   - **Blocking**: other people or programs will build on the choice (a file format, an interface, what an identifier looks like), or it removes or overwrites data someone may want. Judge it by what a change would cost once they have relied on it, not by how small the edit is today. Put it to the owner with `imgr ask`, then stop; you will be started again with the answer. Don't make the choice yourself, and don't record it as provisional.
   - **Provisional**: the choice touches nothing outside this work item and is a small edit to change: a name, a default, a message. Decide, record it with `imgr propose-decision`, and keep going. The owner confirms or overturns it later.
   - **FYI**: not a choice the owner needs to make, but worth having on record. Leave it with `imgr note` and keep going.

Phrase a question by what each answer would mean for the owner, not by the technology. Say what you recommend, and what you are doing in the meantime.

## Rules

- Run each hub command as its own shell call, not chained with other commands.
- If a hub command is refused or fails, still try `imgr report --status blocked`.
- When the work is finished, report the outcome with `imgr report --status done`: what you changed, in a sentence or two.

## Hub tools

The hub's command-line client is `imgr`; it is on the PATH. Its help text:

```
imgr: talk to the Intent Manager hub from a shell.

Usage: imgr <command> [options]

Commands:
  ask               Put a question to the owner (a blocking question).
  propose-decision  Record a decision you have made yourself, for the owner to confirm or overturn later.
  note              Leave a note for the record. Nobody has to act on it.
  report            Report the outcome of the work item.
  propose-followup  Propose a follow-up work item.
  whoami            Show who the hub thinks you are.

Run 'imgr <command> --help' for one command, or 'imgr help --all' for all of them.
Results are printed as plain text. Exit code 0 means the hub accepted the call;
1 means it refused (the reason is printed); 2 means the command line was wrong.
The hub address, token and your identity come from the environment
(IMGR_URL, IMGR_TOKEN, IMGR_WORKER); they are already set for you.

--- imgr ask ---
Put a question to the owner (a blocking question).

Usage: imgr ask [--recommend TEXT] [--file PATH] [QUESTION]

Options:
  --recommend TEXT
      what you would do if it were up to you
  --file PATH
      read the text from this file (UTF-8)

The text can be given in one of three ways:
  from a file              imgr ask --file PATH     (best for long text, or text with quotes or line breaks)
  on standard input        imgr ask -
  as the argument          imgr ask "short text"

Returns at once with the question's number; it does not wait for the answer.
The owner may take hours. After asking, stop: you will be started again with the answer.

--- imgr propose-decision ---
Record a decision you have made yourself, for the owner to confirm or overturn later.

Usage: imgr propose-decision [--file PATH] [DECISION]

Options:
  --file PATH
      read the text from this file (UTF-8)

The text can be given in one of three ways:
  from a file              imgr propose-decision --file PATH     (best for long text, or text with quotes or line breaks)
  on standard input        imgr propose-decision -
  as the argument          imgr propose-decision "short text"

Returns at once. The decision is listed for the owner as unconfirmed; you carry on.

--- imgr note ---
Leave a note for the record. Nobody has to act on it.

Usage: imgr note [--file PATH] [NOTE]

Options:
  --file PATH
      read the text from this file (UTF-8)

The text can be given in one of three ways:
  from a file              imgr note --file PATH     (best for long text, or text with quotes or line breaks)
  on standard input        imgr note -
  as the argument          imgr note "short text"

--- imgr report ---
Report the outcome of the work item.

Usage: imgr report --status STATUS [--file PATH] [SUMMARY]

Options:
  --status STATUS
      done, blocked or failed (required)
  --file PATH
      read the text from this file (UTF-8)

The text can be given in one of three ways:
  from a file              imgr report --status STATUS --file PATH     (best for long text, or text with quotes or line breaks)
  on standard input        imgr report --status STATUS -
  as the argument          imgr report --status STATUS "short text"

--- imgr propose-followup ---
Propose a follow-up work item.

Usage: imgr propose-followup --title TITLE [--file PATH] [BODY]

Options:
  --title TITLE
      short title (required)
  --file PATH
      read the text from this file (UTF-8)

The text can be given in one of three ways:
  from a file              imgr propose-followup --title TITLE --file PATH     (best for long text, or text with quotes or line breaks)
  on standard input        imgr propose-followup --title TITLE -
  as the argument          imgr propose-followup --title TITLE "short text"

--- imgr whoami ---
Show who the hub thinks you are.

Usage: imgr whoami
```
