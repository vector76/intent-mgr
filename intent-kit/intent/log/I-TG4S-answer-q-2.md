---
id: I-TG4S
author: Jamie
date: 2026-11-28
captured_from: hub, answer to Q-2 on work item W-63JY
message_timestamps: [2026-11-28T18:55:44Z]
supersedes: []
tags: [answer]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
go with 1

<!-- Not intent: the worker's question these words answer, as the hub received it. -->

> W-63JY (Continue a held item) is built except for two small pieces in files other workers hold:
>
> - internal/hub/web.go (held by lively-robin, W-YABQ): one line registering the UI form route `/ui/items/{id}/continue`, next to the reply route.
> - internal/hub/ui/home.html (held by hardy-robin, W-N2H3): a "Continue" button on the inbox's held-item card, beside "Reply and resume" and "Stop the item".
>
> Done already: the hub operation (internal/hub/continue.go), the owner-only REST route, `imgr continue ITEM` with its help, the button on the item page, the inbox text hint, and tests. I also can't run the tests yet: the shared tree doesn't build because mellow-finch's in-progress internal/cli/main.go uses a `Flag.Image` field that isn't in commands.go yet. I held commands.go briefly and have released it.
>
> Options:
> 1. Let me edit those two files now. Each change is a single line or a small block, so it's easy for the other workers to merge. (Recommended.)
> 2. Wait: resume me once lively-robin and hardy-robin release them.
> 3. Land it without the inbox button and web route for now, and add them in a follow-up.
>
> Until you answer, I'm leaving both files alone.
