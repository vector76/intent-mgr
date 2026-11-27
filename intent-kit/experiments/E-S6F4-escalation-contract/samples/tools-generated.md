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
