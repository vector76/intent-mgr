---
id: I-XEWB
author: Jamie
date: 2026-11-29
captured_from: hub, chat with the steward of Intent Manager, message(s) M-286
message_timestamps: [2026-11-29T05:50:55Z]
supersedes: []
tags: [chat]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
1: agree
2: yes, blocked by a dead task should go to inbox
3: yes, check for loops
4: yes, good idea for the Steward to be able to do this
5: yes, minor feature but no reason not to
6: yes, go ahead and allow adding to a waiting item even if it is only blocked on file reservations
7: ok

This is about the dependencies.  I'll answer W-QDD3 in the next message.

<!-- Not intent: the steward's words that these words answer, quoted from the same chat. -->

> 1. **What counts as "done".** I'd say the prerequisite's work has to be committed, not just marked done. Otherwise, with commit-per-item off, the next item would start on code that hasn't landed.
>
> 2. **A prerequisite that never finishes.** If it fails, is stopped or is dropped, the item waiting on it would wait forever. I'd show that in the inbox under Blocked or waiting, for example "W-T5BN waits for W-MTDY, which failed". Then you can remove the prerequisite or drop the item.
>
> 3. **Mistakes to refuse:** an item that depends on itself, a loop (A waits for B, B waits for A), and an identifier that doesn't exist or belongs to another project.
>
> 4. **Proposals from me.** I could set prerequisites when I propose an item, instead of just writing "after W-CFCZ" in its goal as I do now. You'd see them before approving.
>
> 5. **Both directions.** An item's page would show what it waits for and also which items wait on it.
>
> 6. **Adding to a waiting item.** You're undecided on this. I'd allow it for any item that hasn't started yet, since adding one then does no harm. Once an item is running, a prerequisite no longer means anything.
>
> 7. **The worker's brief.** It could list the prerequisites the item came after, so the worker knows that code is already in place.
