---
id: I-ZFRH
author: Jamie
date: 2026-11-28
captured_from: hub, answer to Q-1 on work item W-TTAN
message_timestamps: [2026-11-28T07:19:17Z]
supersedes: []
tags: [answer]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
I accept your recommendation

<!-- Not intent: the worker's question these words answer, as the hub received it. -->

> W-TTAN (images in the steward chat) is built apart from about fifteen lines in files that mellow-hare (W-NW01, the guard switch) has reserved: state.go (one field on the chat message to hold its images), api.go (the chat API takes images, with a bigger size limit for that call), web.go (the chat form takes the pasted images; a route serves them to the page) and cli/commands.go (the `--image` option for `imgr chat`). I haven't touched those files.
>
> Right now the working tree doesn't build. My other edits (steward.go, runner.go, cli/main.go, chat.html, and the new chatimages.go and chatimages_test.go) refer to those missing lines, so `go test` fails for mellow-hare too. I tried to set my edits aside with `git checkout --`. The command guard refused, and said not to get around it.
>
> What would you like?
>
> 1. **Let me make the small additive edits in mellow-hare's files now** (recommended). They are new lines beside its changes, not changes to them. The tree builds again within minutes, and I finish and test W-TTAN.
> 2. **Set my edits aside until W-NW01 ends.** You (or I, if you allow the git command) put steward.go, runner.go, internal/cli/main.go, internal/cli/cli_test.go and internal/hub/ui/chat.html back as committed, and delete internal/hub/chatimages.go and chatimages_test.go. Copies of all of them are outside the repo, in the temp folder under imgtest/stash, with a patch. I start again after mellow-hare is done.
> 3. **Something else**, e.g. you land W-NW01 first and then restart me.
>
> Until you answer I'm doing nothing more. The tree stays as it is, unbuildable.
