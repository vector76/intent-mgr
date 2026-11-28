---
id: D-5PMA
date: 2026-11-28
status: provisional
from: [I-5DAC, I-4XFH, I-VE32, R-V2RN, R-PMNJ, R-5PVE, R-T91M, R-PW58, R-82AJ, R-9MZ5, R-ANHM, R-KVHS]
agreed_by: []
---
# Milestone 2 build choices, made without asking

**Decision:** Choices made while building the steward and the guard's plumbing, for the
owner to confirm or overturn (the escalation rule, I-4XFH). The defaults the owner agreed
in I-5DAC (steward model Opus, what the steward may change, owner-only approval, failing
closed) are not repeated here.

1. **The steward chooses which chat messages are intent; the hub writes the entry.** Every
   message is kept in the hub exactly as typed. `imgr capture M-5 --slug ...` makes the
   hub write the entry from those stored words, with any of the steward's own words the
   message answers quoted as not intent (checked against what the steward actually said
   in the chat). So the steward can't paraphrase, and "go ahead" doesn't become an entry.
   The alternative, the hub recording every message, would fill the log with
   acknowledgements.
2. **One steward session per project, resumed for each turn.** A turn carries everything
   queued since the last one (the owner's messages and the hub's notes about workers),
   so a burst of events is one turn, not many. Steward runs don't take worker slots, and
   a project's steward runs one turn at a time.
3. **Workers' questions and follow-ups go to the steward by default** (`imgr settings
   --steward off` stops that; the owner's chat always goes). The steward may restate a
   question in the owner's terms (shown beside the worker's own words, which stay
   visible) or merge it into one it repeats (one answer then reaches both workers). Only
   the owner answers.
4. **The steward commits only through `imgr commit-docs`**, which runs the kit's
   `entry.py docs` for it.
5. **`imgr chat` waits up to 20 minutes** for the steward's reply; the reply also shows in
   `imgr chat-log` and the UI.
6. **The guard is installed through a settings file** the hub passes with `--settings`,
   as an exec-form PreToolUse hook on Bash and PowerShell that runs `imgr guard`. **It is
   not installed until it has rules**, since a guard without rules fails closed on every
   command.
7. **A guard block holds the item even if the worker then reports done**, with the
   worker's report in the hold reason, as promised in the milestone's scope. The owner's
   reply resumes the worker.

**Why:** milestone 2 is built without stopping for questions (I-5DAC); these are the
provisional kind under I-4XFH.
**Alternatives considered:** as above, per item.
**Revisit if:** the owner wants any of these the other way, or the steward's turns prove
too costly when every worker question reaches it.
