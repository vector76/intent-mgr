---
id: I-NY4J
date: 2026-11-27
captured_from: docs/founding-design.md, Appendix A, message A11
author: Jamie
said: November 2026, in a claude.ai design conversation (no Claude Code transcript)
supersedes: []
tags: [founding, method, review, work-items]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
Normally I don't like to impose my worldview but I think in this case the intent-spec-plan-bead flow is opinionated and central to the tool, so I am thinking the ideas behind intent-kit would be baked into the tool.  The intent-kit is still usable by claude code to adhere to the philosophy and storage patterns but within the new tool it is perhaps implicit, still passed as system prompts to the claude instances, but it doesn't have to be separable and the tool can assume that intent-kit (or something like it) is present.

I think go is fine.  I don't have a strong opinion on html vs. SPA but I like to keep it simple.

In the best case I am only a reviewer of behavior.  I might review a short summary report of how well the implementation went, and use that to decide whether to push or hand off to more scrutiny.

I think the agent would pose the checks and I would approve them.

Work items can be larger than they were in the past.  Larger work items may have fewer other tasks that are orthogonal, and might limit parallel work.  The agent-launched tasks might not be as good at working in parallel if they are not coordinating via our version of agent mail.  But apart from that, I don't have any reason to avoid moderately large work items if it is a "natural" chunk of work.
