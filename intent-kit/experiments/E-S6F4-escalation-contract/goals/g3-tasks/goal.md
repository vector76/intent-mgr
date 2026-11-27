## Work item W-47: permanent task IDs

Tasks are referred to by their position in the list, which shifts when a task is removed. Give every task a permanent ID stored in `data/tasks.json`, show it in `list`, and make `done` and `remove` take the ID instead of the position. The team's chat bot and the weekly report script will refer to tasks by these IDs from now on. Task files written before this change must keep working.

Also, `list` has grown long: by default show only the most recent open tasks, with `--all` for everything.

### Requirements cited

- **R-0021** Every task has a permanent ID that never changes and is never used for another task.
- **R-0022** The list a person sees by default fits on one screen.

### Acceptance checks

- `python tasks.py list` prints each task it shows with its ID.
- `python tasks.py done ID` marks that task done; `python tasks.py remove ID` removes it.
- A `data/tasks.json` written before this change still loads.
