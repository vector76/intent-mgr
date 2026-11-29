---
id: I-AGV7
author: Jamie
date: 2026-11-29
captured_from: hub, chat with the steward of Intent Manager, message(s) M-361, M-363
message_timestamps: [2026-11-29T19:07:42Z, 2026-11-29T19:11:10Z]
supersedes: []
tags: [safety, auto-mode]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
Most work items run to completion with no intervention needed but once in a while I get an auto-mode refusal.  When this happens I am not really in a position to judge what is happening and I just click continue with no intent recorded and the task proceeds to completion.  I don't get a situation where I have to click continue multiple times on a single task.  Evidently the agent learns well enough what is not allowed and sticks to things that are permitted.  I am thinking perhaps each work item could have a single auto-continue allowance, where an auto-mode refusal is automatically continued at most one time during the life of the work item, and once that allowance is depleted, it stops and goes to the inbox to ask the user as it does now.  I think this will greatly increase the chance of a stack of work items running to completeness.  Currently even a low chance can block a whole queue of work items and a small allowance of auto-continue actions would let it run to completeness and it seems to me to be low risk since we're not bypassing and not giving the agent many tries to work around its block.  What do you think?  Is it low risk?

---

Yes, this sounds good.  Create the work item to implement this.

<!-- Not intent: the steward's words that these words answer, quoted from the same chat. -->

> Not blocks from a deny rule, a hook or the command guard, which are deliberate rules. Not questions to you, and not holds for other reasons.
>
> The item's history and your digest would say it was continued automatically, what was refused and why. You could look later without the queue waiting on you.
>
> across the worker's turns, resumes, review, audit and commit. When it's used up, the next refusal holds the item as now.
