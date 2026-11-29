---
id: I-60Y1
author: Jamie
date: 2026-11-29
captured_from: hub, chat with the steward of Intent Manager, message(s) M-270
message_timestamps: [2026-11-29T05:23:42Z]
supersedes: []
tags: [chat]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
I agree with all of these.  .git/info/exclude is better than .gitignore that i had floated.  I'm thinking Claude Code is okay to be largely ignorant of the intent kit even though it is accessible, and no special CLAUDE.local.md is necessary or desirable, it would be mostly like another person using a clean copy of the code-only repository, but with some extra files present but no explicit guidance or rules to use them as intent / requirements / vision etc.

Would this be one work item or multiple, to implement this?

<!-- Not intent: the steward's words that these words answer, quoted from the same chat. -->

> **Commit messages.** The hub's per-item commits start with the item ID (like "W-N438: …") and often cite R-/I- IDs. They'd need plain messages describing the change.
>
> **Session trailers.** The hub wouldn't set the kit's commit hook on the upstream repository, and wouldn't add trailers itself.
>
> **Comments and tests.** Workers here cite requirement IDs in code comments, as this project's code does throughout, and sometimes name tests after them. Their brief would tell them not to.
>
> **Docs.** README edits and the like would also carry no kit references.
>
> **Ignoring the kit.** Done through `.git/info/exclude`, not a tracked `.gitignore`, so nothing changes upstream.
>
> The code can't point to the record, so the record points to the code. Each finished item would note its code commit hash and branch in the kit repository. Audits would read the code commit from there.
>
> The kit's rule that "intent travels with its branch" doesn't apply. The kit repository keeps its own history, and the code repository's branches carry only code.
>
> It wouldn't see the method unless you add a local, untracked `CLAUDE.local.md`. Whether the hub should write one for you is a small choice of its own.
>
> Pushing the code would go to the upstream remote and pushing the kit to your own private remote. They'd never mix.
