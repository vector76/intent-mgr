---
id: D-43CR
date: 2026-11-30
status: active
from: [I-6DW4, I-8EWP, R-39RH]
agreed_by: [Jamie]
---
# Onboarding a project from its steward

**Decision:** A project with no kit gets a steward whose instructions allow onboarding: after the owner has seen `imgr init`'s dry run and said yes, it may run `imgr init` and commit the setup files, which a steward otherwise may not. The config cites the owner's setup answers by their hub message IDs (M-), since the steward hears the owner as hub messages, not Claude Code session messages. The owner's first words about the project, kept only in the hub while there was no kit, can become the project's first intent entries once the kit exists.
**Why:** The steward is already a Claude Code session in the project's folder, and the owner wants onboarding to happen there rather than in a separate session (I-6DW4); the owner agreed to these three points (I-8EWP).
**Alternatives considered:** Documentation in the UI telling the owner to run Claude Code separately in the project (the owner's fallback, which seemed unnecessary); citing setup answers by the steward's Claude Code session and message numbers, which don't carry the owner's words as the hub stores them.
**Revisit if:** onboarding needs choices the steward chat can't ask well, or the hub gains another way to set up a kit (for instance when a project is added).