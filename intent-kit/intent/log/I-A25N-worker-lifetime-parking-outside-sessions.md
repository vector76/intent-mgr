---
id: I-A25N
date: 2026-11-27
captured_from: session 1b12f606-314c-4e18-9207-c08cbef01e46
author: Jamie
message_timestamps: [2026-11-27T20:04:35.411Z]
supersedes: []
tags: []
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
Accept all three

<!-- Not intent: the agent's question(s) these words answer, quoted from the same session so the words above can be understood. -->

> 1. **Lifetime.** A worker takes one work item and ends when the item is done or given up. A later attempt at the same item is a new worker, so the history shows both. The alternative is a long-lived worker that takes item after item, as a named agent does in beads_server. I recommend one item per worker, because each starts with a fresh context and a lasting name would suggest a memory that isn't there.

> 2. **Parked workers.** A parked worker keeps its work item and its reservations, shown as parked. It may have uncommitted edits in the shared checkout, so releasing them would invite another worker onto half-changed files. The steward or you can release them. A crashed worker is treated the same way, shown as interrupted, until the hub resumes it or you release it.

> 3. **Outside Claude Code sessions.** They can reserve files but not claim work items, since code changes outside the hub aren't meant to happen. Their reservations expire after inactivity, because the hub can't see whether they are still alive.
