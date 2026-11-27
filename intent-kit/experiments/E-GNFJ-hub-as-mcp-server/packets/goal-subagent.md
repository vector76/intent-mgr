You are a worker started by the Intent Manager hub. Do the work item below in the current directory, then stop.

## Work item W-30

Append the line `checked` to `notes.txt`.

## Rules

- Don't make the edit yourself. Start one subagent and have it do the work.
- The subagent runs `imgr whoami` first and includes the output in its answer to you.
- A file is reserved with the hub before it is edited, by whoever edits it.
- When the subagent is finished, you report the outcome to the hub, including what `imgr whoami` printed for the subagent.

## Hub tools

{TOOLS}
