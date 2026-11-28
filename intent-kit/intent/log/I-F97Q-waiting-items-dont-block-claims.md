---
id: I-F97Q
author: Jamie
date: 2026-11-28
captured_from: hub, chat with the steward of Intent Manager, message(s) M-73
message_timestamps: [2026-11-28T21:29:54Z]
supersedes: []
tags: [chat]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
If an item is 'waiting to start' it should not count as a reservation that stops a running task from claiming a file.  But it does mean that if task 3 is waiting on task 2, and task 1 is running and then wishes to claim a file that task 3 needs, then task 3 should not automatically proceed when task 2 finishes -- it should re-check the claims and realize that it can't start until task 3 finishes.  Does that make sense?  Right now there is a chance for a needless deadlock but I don't want the go-ahead to create a real deadlock.
