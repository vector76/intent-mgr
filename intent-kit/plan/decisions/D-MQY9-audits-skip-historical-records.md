---
id: D-MQY9
date: 2026-12-01
status: active
from: [I-Q375, I-VBA9, R-SAN4]
agreed_by: [Jamie]
---
# Audits leave citations in decisions, experiments and the founding design alone

**Decision:** When the audits look for citations of intent entries that aren't intent
(R-SAN4), only the vision, the requirements and code comments are checked. Citations in
decisions, experiments and `docs/founding-design.md` are not findings.

**Why:** a decision's `from:` list records what it rested on when it was made, an
experiment is the record of its question and answer at the time, and the founding design
is context, not intent. Rewriting them would mean replacing decisions only to drop a
citation, without changing anything about the product (I-Q375). The owner approved this
as part of W-GPJN's acceptance checks.
**Alternatives considered:** cleaning every committed file, decisions included, by
replacing each affected decision.
**Revisit if:** a decision or experiment that cites only non-intent entries turns out to
mislead someone reading it later.