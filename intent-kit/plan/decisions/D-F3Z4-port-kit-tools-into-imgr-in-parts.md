---
id: D-F3Z4
date: 2026-11-29
status: active
from: [I-GWQ9, I-AXBX, I-ANDC, R-PJP0, R-BY45, R-NWN9, R-M8ZR, R-2C9H]
agreed_by: [Jamie]
---
# Port the kit's tools into imgr in four parts, then switch over

**Decision:** The Python tools are ported into local `imgr` commands in four parts: the
core (layout, config, IDs, entries, commits of the documents, secret guard, Session line;
the hub then stops calling `entry.py`), session recording (transcripts, record repo,
secrets list and scrub, whoami, record remote), intent capture from plain sessions, and
setup and branch tools (check, rule rendering, retention, cite, attribution, uninstall,
land, sync). The last three wait on the core and not on each other. Each part matches the
Python tool's output on the same input, so both run side by side until a following item
switches the hooks and rules to `imgr` (with the fallback when it is missing and the
version check); conversion of existing projects comes after that. Onboarding with the
kit's files built into `imgr` is separate work.
**Why:** The tools only touch local files and git, so they port as local commands that
work without a hub (I-GWQ9, I-ANDC). Porting the core first removes the hub's own Python
dependency early; matching output keeps the record's format unchanged (I-GWQ9) and lets
the switch happen in one step (R-BY45).
**Alternatives considered:** One large item (too big to audit well); switching each
tool's hooks as it is ported (projects would run a mix of Python and `imgr` with no
fallback in place).
**Revisit if:** a part turns out to need the hub, or matching the Python output exactly
blocks a needed change to the format.