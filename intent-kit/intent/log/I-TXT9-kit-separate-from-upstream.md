---
id: I-TXT9
author: Jamie
date: 2026-11-29
captured_from: hub, chat with the steward of Intent Manager, message(s) M-266, M-268
message_timestamps: [2026-11-29T05:14:52Z, 2026-11-29T05:19:12Z]
supersedes: []
tags: [chat]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
I'm not sure yet.  What if there were an intent-kit folder that were a separate repo, with .gitignore in the project root that excluded intent-kit from the project.  Would the rest of the behavior of intent-manager then work with the intent-kit that's tracked separately?

I am weighing:
1: degraded behavior
2: force intent-kit on the upstream (maybe not possible if the repo is not under my authority)
3: separate intent-kit so intent-manager still works, without imposing on the upstream

---

What if this were explicitly supported in Intent Manager, in the sense that Intent Manager detects the different conditions: intent-kit as a separate repo or intent-kit as part of the upstream, and acted accordingly, specifically session lines in the commits would be suppressed and i'm not sure what all else would be adjusted too, but for example references to requirements or intent or other items in the intent kit would not be appropriate for the code repository.
