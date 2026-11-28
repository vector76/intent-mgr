---
id: I-HZW0
author: Jamie
date: 2026-11-28
captured_from: hub, answer to Q-3 on work item W-NDNF
message_timestamps: [2026-11-28T23:23:52Z]
supersedes: []
tags: [answer]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
yes, 1, owner's reply goes through like an answer.

<!-- Not intent: the worker's question these words answer, as the hub received it. -->

> While the quota throttle holds runs back, a worker resumes anyway after you answer its question (R-S53C). Should the same go for your **reply to a held item** (the Reply box on an item the hub held: a guard block, a "no report", a run that failed, a question about a file outside its estimate)?
>
> 1. **Yes, a reply also goes through.** Like an answer, it's you unblocking a worker you're watching, so it starts as soon as a slot is free. The cost: a held item you reply to can run during a throttled stretch even if the reply just says "carry on".
> 2. **No, a reply waits like a new run.** Only answers to the worker's own questions (`imgr ask`) skip the throttle; the item list says a replied-to item waits for the quota pace.
>
> I recommend **1**: a reply is your words to a stopped worker in the same way an answer is, and you'd expect it to act on it now. "Continue" without words (no intent recorded) would still wait under either option, as would an item resumed because files it waited for were freed.
>
> Meanwhile I'm building everything else (commit tasks, commit turns and answered questions go through; fresh starts and review turns wait; counts and wait text follow), with replies waiting, which is a one-line change to switch.
