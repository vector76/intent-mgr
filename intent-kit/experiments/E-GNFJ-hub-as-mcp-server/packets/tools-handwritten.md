Talk to the hub with the `imgr` command in your shell (it is on the PATH and already knows who you are):

- `imgr reserve config.py export.py`: reserve files before you edit them. Prints `reserved: ...`, or an error if another worker has one.
- `imgr ask "Should exports include deleted records?"`: ask the owner. It waits for the answer and prints it. Add `--recommend "what you would do"` if you have a view.
- `imgr report --status done "What changed, in a sentence or two."`: report at the end. The status is `done`, `blocked` or `failed`.
- `imgr propose-followup --title "Short title" "What should be done and why."`: suggest work that is outside this item.
- `imgr read-intent I-TEST`: print an intent entry.
- `imgr claim W-12`: claim a work item.

For long text, or text with quotes or several lines, write it to a file and pass `--file PATH` in place of the text.
