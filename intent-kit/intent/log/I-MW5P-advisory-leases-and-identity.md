---
id: I-MW5P
date: 2026-11-27
captured_from: session 620bdc15-f829-4767-978e-3bf8e16f82e0
author: Jamie
message_timestamps: [2026-11-27T18:47:49.290Z]
supersedes: []
tags: [coordination, leases, identity, safety]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
1: I think I might reverse that position and have it left to agents' good behavior, which is the approach that AgentMail takes (as far as I know).
2: Not sure if this is still relevant given 1
3: bs has a mechanism for a named agent to claim a bead, where a named agent is not strictly the same as a session.  Other coding agents have a notion of a "thread" which is distinct from a session.  We may want to create an identity concept to hold the beads and hold the reservations on files that is not exactly a session.
4: not sure how important this is
5: destructive-command guard are you referring to Jeffrey's DCG?  Or are we talking about something else?

<!-- Not intent: the agent's question(s) these words answer, quoted from the same session so the words above can be understood. -->

> 1. **Leases need a second check for shell writes (section 4.8).** The design says leases are "enforced by hooks, not left to agents' good behavior". The experiment found that holds only for edit tools: a shell command can write any file, and paths inside a shell command can't be checked.

> 2. **The hub's hook must fail closed (4.8).** A hook that crashes or is missing lets the call through.

> 3. **Leases belong to the session, with identity supplied by the hub (4.8).** The design doesn't say who a lease belongs to. The proposal is that the hub sets the worker's identity at launch, the lease belongs to that session, and a worker's subagents are told apart only for reporting.

> 4. **Path normalization needs more than the design says (4.8).** "Case-insensitive, separators unified" is not enough on Windows: short names and junctions have to be resolved against the disk, and the lease key should be relative to the project root.

> 5. **The destructive-command guard is not a substitute for isolation (4.10).** The design lists the guard hook as a "lighter option" in place of a VM.
