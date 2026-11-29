---
id: I-GWQ9
author: Jamie
date: 2026-11-29
captured_from: hub, chat with the steward of Intent Manager, message(s) M-297, M-300
message_timestamps: [2026-11-29T06:11:48Z, 2026-11-29T06:36:10Z]
supersedes: []
tags: [chat]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
I am wondering if it would make sense to incorporate the intent-kit programmatic parts into intent-manager, with the understanding that the standalone intent-kit (separate repo, usable without intent-mgr) would diverge and be potentially incompatible.  I think long term the standalone intent-kit is perhaps going to become obsolete because intent-kit is something of a halfway step toward a good solution that intent-mgr embodies, so it is okay to diverge and not try to maintain parity between the intent-mgr version of intent-kit and the standalone python intent-kit.

Does it make sense what I am getting at?

---

1. record's format should stay the same, no reason to change it.
2. yes, that is expected
3. all three steps of the separate kit changes should proceed and then we'll look at transforming intent-kit from python to built-in

Let's not create the work item yet.  Some things may change when we finish the two-structure changes to allow integrated or separated intent-kits

<!-- Not intent: the steward's words that these words answer, quoted from the same chat. -->

> Do the files on disk stay as they are now: intent entries, the vision, requirements, decisions, the ID scheme and the private record?
>
> If the tools move into Intent Manager, those hooks would call the Intent Manager binary. A project would then need Intent Manager installed even when you just open Claude Code in it. Is that OK?
>
> Should step 2 go ahead in Python as planned, or wait until the tools have moved?
