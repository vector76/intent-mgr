---
id: I-DSX3
author: Jamie
date: 2026-11-29
captured_from: hub, chat with the steward of Intent Manager, message(s) M-283
message_timestamps: [2026-11-29T05:46:45Z]
supersedes: []
tags: [chat]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
Let's talk about dependencies.  I am thinking each work item that's in the 'proposed' state should have a UI option to add dependencies.  Maybe this can be added to 'waiting to start' items or maybe not, I'm undecided.

Basically, each work item would allow adding prerequisites by entering the item identifier, W-XXXX or whatever.  Then after approval the work item would go into a waiting status as long as the prerequisite is not done.  The UI should allow adding any number of prerequisites and also removing prerequisites if there has been a mistake.

A work item that is waiting for a prerequisite should also allow removing prerequisites in case a mistake has been made.  Removing prerequisites is not limited to only items in the 'proposed' state.

Does this make sense?  Is there anything else I'm not thinking of?  Is the blocked-on-prerequisite essentially the same as the 'waiting to start' state, even though it's waiting for a different reason?  Or does it require its own blocked-on-prerequisite type of state?
