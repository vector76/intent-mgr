---
id: I-HXWN
author: Jamie
date: 2026-11-29
captured_from: hub, chat with the steward of Intent Manager, message(s) M-377, M-379, M-381
message_timestamps: [2026-11-29T19:39:40Z, 2026-11-29T19:43:14Z, 2026-11-29T19:44:40Z]
supersedes: []
tags: [testing]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
Why do you recommend against cutting the test coverage if the python is going away?  The success of the reimplementation should stand on its own, right, and not depend on a ghost of an old python implementation it would seem to me.  The parity passed when the reimplementation was made and that should be enough.  I want to hear your thoughts.

---

Maybe the parity can be on the tests against the new code matching the same coverage as the tests against the old code, so the parity is in test coverage, and not testing the parity of the implementations.  Then if the conditions that the new code is held to is equivalent to the conditions that the old code was held to, the old code and old tests can be dropped.  Am I understanding correctly?  If we went this route, I would let the current task finish and then have another cleanup task to rearrange the tests to match this outlook and not compare against the ghost of the old python.

---

Good.  Yes, propose that work item and make it dependent so it doesn't start too early.

<!-- Not intent: the steward's words that these words answer, quoted from the same chat. -->

> Then a cleanup item does three things:
