---
id: D-SRRW
date: 2026-12-01
status: active
from: [E-GNFJ, I-89JY]
agreed_by: [Jamie]
---
# Workers use Git Bash, the client is allowed by a rule, long text goes in a file

**Decision:** Workers use Git Bash as their shell, the hub's command-line client is allowed by a permission rule (`Bash(imgr *)`), and long text goes to the client in a file, not on the command line.
**Why:** Experiment E-GNFJ tried the client from real workers and recommended these three changes. The owner accepted them ("Yes, update 4.6", I-89JY). E-GNFJ says they are design choices, not the owner's intent, so R-4KRE rests on this decision rather than on an intent entry.
**Alternatives considered:** PowerShell as the workers' shell, which E-GNFJ found silently altered argument text; and no permission rule for the client, which left about one call in a hundred refused.
**Revisit if:** workers move to another shell or platform, or the client gets another way to take long text.