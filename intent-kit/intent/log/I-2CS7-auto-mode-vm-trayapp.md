---
id: I-2CS7
date: 2026-11-27
captured_from: docs/founding-design.md, Appendix A, message A9
author: Jamie
said: November 2026, in a claude.ai design conversation (no Claude Code transcript)
supersedes: []
tags: [founding, safety, architecture]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
Raymond was built before "auto" mode existed, so dangerously skip permissions was the only way to get long-running tasks.  I would use "auto" mode and reject any command that is flagged as dangerous by the "auto" filter.  I would probably use a Windows VM via Hyper-V, depending on the work being done.  Or maybe the UI stays on the host and the worker is in the Windows VM when doing Windows development.

I would keep trayapp as a separate application but bs and parts of raymond and the ideas behind bm (perhaps none of bm itself) would be rolled into a single application with more added.  Does that make sense or should we absorb trayapp too?
