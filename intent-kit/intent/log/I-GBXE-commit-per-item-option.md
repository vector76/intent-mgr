---
id: I-GBXE
author: Jamie
date: 2026-11-28
captured_from: hub, chat with the steward of Intent Manager, message(s) M-57, M-59
message_timestamps: [2026-11-28T21:01:55Z, 2026-11-28T21:06:36Z]
supersedes: []
tags: [chat]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
Don't start a new task for this, but let's talk about how work is committed to git.  I am thinking maybe when the system is idle and no tasks are blocked or running or otherwise in-progress, there might be a button to launch an agent to commit.  What do you think of that approach?

---

I think your approach is better, and the reservations are what help ensure the commits capture the correct files.  Perhaps even committing could coincide with releasing the reservation.  But I would like this to be an option, where the user can disable commit-per-task if a bunch of tasks should be grouped and committed manually via the UI.

If a commit is several items and several sessions then the commit task should do some forensics to figure out what sessions contributed to that commit and list all of them.

What do you think of that?  don't start yet, just discuss with me

<!-- Not intent: the steward's words that these words answer, quoted from the same chat. -->

> My leaning: commit automatically per item, plus your button for the leftovers.
