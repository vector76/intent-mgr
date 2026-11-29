---
id: I-4R2J
author: Jamie
date: 2026-11-29
captured_from: hub, chat with the steward of Intent Manager, message(s) M-201
message_timestamps: [2026-11-29T03:22:07Z]
supersedes: []
tags: [chat]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
I am nervous, especially with the page getting potentially updated every 2 seconds, that typing while the update happens might be janky, like if the user is actively typing and there's a split second while updating that the focus is in the wrong place, it could unintentionally submit or something like that which could be really bad.  I am thinking a transition to a web socket with a more traditional SPA style of update instead of refresh might be safer in this regard.  Previously we had moved away from the web socket approach because the number of connections was being exhausted but I think that might have been premature, and in practice the number of connections is not really a problem.

What do you think about this?
