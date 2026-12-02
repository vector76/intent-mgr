---
id: I-5VH0
author: Jamie
date: 2026-12-02
captured_from: hub, chat with the steward of Intent Manager, message(s) M-93
message_timestamps: [2026-12-02T21:12:37Z]
supersedes: []
tags: [chat]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
If writing the platform calls ourselves is only a few hundred lines, presumably same order of magnitude for other platforms, that sounds appealing compared to a library or framework.  The 'no outside dependencies' is not a hard rule but in this case it seems like we have an alternative that is not too painful.

As for the "X" behavior, I'm thinking something similar to the windows task manager: clicking X quits the application and in our case it would prompt if there is something running.  And there should be a setting option to "close when minimized": when enabled, minimizing hides the main window from the task bar and it shows only in the tray, not in the task bar.  When disabled, minimizing shows in the task bar like any other application.  Right-click on the tray should offer an option to quit, and that too will issue a warning when runs are running.  The warning will give the option to continue running or quit anyway and terminate the runs.

Let's run the research work to answer any questions that are needed before we begin the work proper.

<!-- Not intent: what these words respond to: the steward's words quoted from the same chat, a worker's question or a decision a worker made, as the hub has them. -->

> When you click X while runs are going, should closing just hide the window, with the hub and its runs continuing in the tray? Or should it quit the hub?
>
> How firm is "no outside dependencies"?
