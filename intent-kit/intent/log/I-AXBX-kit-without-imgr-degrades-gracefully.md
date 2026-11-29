---
id: I-AXBX
author: Jamie
date: 2026-11-29
captured_from: hub, chat with the steward of Intent Manager, message(s) M-303, M-305
message_timestamps: [2026-11-29T06:45:14Z, 2026-11-29T06:57:07Z]
supersedes: []
tags: [chat]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
Specifically, the bit about sessions outside the hub, if the intent-kit is integrated, the chain of md files will instruct the agent to use imgr to try to perform transactions and it will fail.  The md files should probably steer the agent toward checking for the presence of imgr.  If the intent-kit is separate, then there is no real guidance to use imgr or perform transactions on the intent store, and so there won't be failures but neither will there be any supporting guidance or recorded decisions.  This is normal and imgr is not really necessary.  Maybe with integrated intent-kit folder and absence of imgr, the behavior can fall back to something similar to a sparate intent-kit where the agent won't attempt to use the intent information.

What are your thoughts?  Is this reasonable?

Finally as for different combinations and onboarding, maybe for a new project with integrated or separated intent-kit, the markdown prompt files can be embedded within imgr executable so that they can be set up without having to refer to an external source or download something external.  This might be a separate work item related to onboarding and not part of the integrated vs. separate question or part of the python vs. expanded imgr question.

Thoughts?

---

The idea is not to forcibly stop them from reading content within the intent-kit, it's just there's minimal expectation since the full chain is partly missing or broken.  Reading is a benefit but expectations are low.  For a separate intent-kit there is no CLAUDE.md or similar to point to them, but an agent is allowed to find it and decide that it's informative.  For integrated intent-kit the CLAUDE.md will point to the intent-kit but without imgr it will be partly broken and that must not create problems for the agent.

I agree with your points that missing imgr is not just for md files.

Won't use the intent information is not the goal, just the expectation to varying degrees.

Agree, for integrated intent-kit, the user should be informed that imgr is the preferred way to work, but not forced.

Anything else that needs attention?

<!-- Not intent: the steward's words that these words answer, quoted from the same chat. -->

> If they error when it isn't installed, every session opens with a hook failure, so they should quietly do nothing instead.
>
> But it may be worth a single line in those rules saying the record isn't being kept.
