---
id: I-76GF
author: Jamie
date: 2026-11-28
captured_from: hub, chat with the steward of Intent Manager, message(s) M-38
message_timestamps: [2026-11-28T19:36:47Z]
supersedes: []
tags: [chat]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
The way tasks race ahead and grab reservations on files, it seems to be common for deadlock to occur.  I think each task should make an initial estimate of which files will need to be touched, before doing anything (especially before grabbing any files) and if there is any overlap with any other running task (or any current reservations) the task should wait for those other tasks to complete.  So each task would effectively have two levels of claims: files it's expected to claim and files that are actually claimed, and the expectation is used to prevent deadlock.  Does it make sense what I am asking?  This will to some degree serialize tasks but that's okay.  That's intended.
