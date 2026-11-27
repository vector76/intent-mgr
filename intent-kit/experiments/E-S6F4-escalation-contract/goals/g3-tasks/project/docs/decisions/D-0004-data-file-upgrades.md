# D-0004: How data files are upgraded

When the layout of a data file changes, the program upgrades the file in place the first time it loads it. Before it does, it writes a copy of the old file beside it, with `.bak` added to the name (`tasks.json.bak`). There is never a separate migration step for the user to run.
