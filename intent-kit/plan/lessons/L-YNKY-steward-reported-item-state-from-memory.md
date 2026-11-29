---
id: L-YNKY
date: 2026-11-29
sessions: [c033e41c-6508-4e50-87d6-48a61ce1d9c6]
commits: []
found_by: [Jamie]
tags: [process, steward]
---
# The steward reported work items' state from memory, and it was out of date

**What happened:** Twice in one chat the steward told the owner where work items stood
without looking: it said W-MTDY was still running and W-T5BN still proposed after both
had finished, and later that seven new items awaited approval after the owner had
approved them and W-MZ75 had started. The owner had to say "look again" both times.

**Root cause:** Missing check. The hub tells the steward about audits, questions and
follow-ups, but not when the owner approves an item or when an item starts or finishes,
so what the steward last saw goes stale between turns. The steward treated it as current.

**How to avoid it:** Before saying where any work item stands, run `imgr items` (or
`imgr show ITEM`) in that turn; never state an item's state from earlier in the chat.
