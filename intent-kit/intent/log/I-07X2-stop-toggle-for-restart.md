---
id: I-07X2
author: Jamie
date: 2026-11-29
captured_from: hub, chat with the steward of Intent Manager, message(s) M-165
message_timestamps: [2026-11-29T01:16:59Z]
supersedes: []
tags: [chat]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
I would like a "stop" button in the upper right, perhaps using the icon 🛑.
This would not stop any run but it would let them finish and stop any new runs from working with the exception of the Steward.  It would be a toggle so that it can be disabled to allow runs to run again.

The purpose of this "stop" button is to let me restart the server without interrupting any `claude -p` runs, which currently is rather difficult if there are a lot of queued items set up and waiting on each other.  Right now I have to wait for the entire queue to deplete, unless by luck the running tasks get stopped on escalated questions, so additional features in Intent Manager can't get enabled by restarting the server.  In other contexts if I'm working on another project other than Intent Manager, I can still envision scenarios where I might want to wind down the running claude instances without aborting or whatever.  For that scenario I would toggle the 'stop' status once I am ready for it to resume.

For the scenario where I am wanting to restart the server, I would press stop, and then when the server is restarted it should retain the same state that it was before, i.e. the server should come up still in the stopped state and I would click the stop button to resume.  Make sense?  Any questions?
