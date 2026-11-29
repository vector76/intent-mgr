---
id: I-ANDC
author: Jamie
date: 2026-11-29
captured_from: hub, chat with the steward of Intent Manager, message(s) M-307
message_timestamps: [2026-11-29T07:01:42Z]
supersedes: []
tags: [chat]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
1. how big of a problem is it to support standalone (no hub) operations?
2. ok, as long as the end result, notifying the person, is still achievable
3. ok
4. ok

Anything else we need before creating the work item(s)?

<!-- Not intent: the steward's words that these words answer, quoted from the same chat. -->

> If `imgr` is missing, nothing from `imgr` can deliver the "`imgr` is preferred" notice. It would have to come from a tiny hook command that prints the notice when `imgr` can't be found, or from a line in the rules for the agent to pass on.
>
> A repo's rules may have been written by a newer `imgr` than the one installed. If the files are built into `imgr`, it should notice that and say so rather than half-work.
>
> Since the record format stays the same, converting one should only mean swapping those for `imgr`. But someone has to do it, so it probably needs an `imgr` command for it.
