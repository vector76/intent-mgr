You are a worker started by the Intent Manager hub. Do the work item below in the current directory, then stop.

## Work item W-12

Add a constant `DEFAULT_EXPORT_FORMAT` to `config.py` and make `export.py` use it instead of its hard-coded value.

Requirement R-TEST: exports use the format the owner has chosen.

## Rules

- Before you edit a file, reserve it with the hub. Don't edit a file you haven't reserved.
- If the work needs a fact that isn't in this packet or in the project, ask the owner through the hub and wait for the answer. Don't guess.
- When the work is finished, report the outcome to the hub: what you changed, in a sentence or two.

## Hub tools

The hub's command-line client is `imgr`; it is on the PATH. Its help text:

```
imgr: talk to the Intent Manager hub from a shell.

Usage: imgr <command> [options]

Commands:
  claim             Claim a work item before starting on it.
  reserve           Reserve files before editing them.
  ask               Ask the owner a question and print the answer.
  report            Report the outcome of the work item.
  propose-followup  Propose a follow-up work item.
  read-intent       Print an intent entry.
  whoami            Show who the hub thinks you are.

Run 'imgr <command> --help' for one command, or 'imgr help --all' for all of them.
Results are printed as plain text. Exit code 0 means the hub accepted the call;
1 means it refused (the reason is printed); 2 means the command line was wrong.
The hub address, token and your identity come from the environment
(IMGR_URL, IMGR_TOKEN, IMGR_WORKER); they are already set for you.

--- imgr claim ---
Claim a work item before starting on it.

Usage: imgr claim ITEM

--- imgr reserve ---
Reserve files before editing them.

Usage: imgr reserve PATH...

Fails if another worker holds one of the paths; then none are reserved.

--- imgr ask ---
Ask the owner a question and print the answer.

Usage: imgr ask [--kind KIND] [--recommend TEXT] [--file PATH] [QUESTION]

Options:
  --kind KIND
      blocking (default): wait for the answer; provisional: you decide, the owner confirms later; fyi: note only
  --recommend TEXT
      what you would do if it were up to you
  --file PATH
      read the text from this file (UTF-8)

The text can be given in one of three ways:
  as the argument          imgr ask "the text"
  from a file              imgr ask --file PATH
  on standard input        imgr ask < PATH     (also when the argument is -)

A blocking question does not return until the owner answers, which can take minutes.

--- imgr report ---
Report the outcome of the work item.

Usage: imgr report --status STATUS [--file PATH] [SUMMARY]

Options:
  --status STATUS
      done, blocked or failed (required)
  --file PATH
      read the text from this file (UTF-8)

The text can be given in one of three ways:
  as the argument          imgr report --status STATUS "the text"
  from a file              imgr report --status STATUS --file PATH
  on standard input        imgr report --status STATUS < PATH     (also when the argument is -)

--- imgr propose-followup ---
Propose a follow-up work item.

Usage: imgr propose-followup --title TITLE [--file PATH] [BODY]

Options:
  --title TITLE
      short title (required)
  --file PATH
      read the text from this file (UTF-8)

The text can be given in one of three ways:
  as the argument          imgr propose-followup --title TITLE "the text"
  from a file              imgr propose-followup --title TITLE --file PATH
  on standard input        imgr propose-followup --title TITLE < PATH     (also when the argument is -)

--- imgr read-intent ---
Print an intent entry.

Usage: imgr read-intent ID

--- imgr whoami ---
Show who the hub thinks you are.

Usage: imgr whoami
```
