---
id: I-JYAQ
author: Jamie
date: 2026-11-29
captured_from: hub, chat with the steward of Intent Manager, message(s) M-383, M-385
message_timestamps: [2026-11-29T19:51:55Z, 2026-11-29T19:57:53Z]
supersedes: []
tags: [ui, windows]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
What if the hub were a windows app that showed in the desktop tray and didn't have a window or console, similar to the usage dashboard "trayapp"?  Clicking on the tray app could open the web UI with a token that authorizes the client as the owner (similar to the current console mechanism), and maybe a couple other features could be added to the tray icon like indicating whether there are running workers or perhaps popup messages when user intervention is needed.  I think the usage dashboard trayapp could be a good baseline model for how this might work.

What do you think?

---

The usage dashboard trayapp has an "open dashboard" menu item.  I am thinking that could open the intent manager UI with a query parameter that sets the token so the user never sees it and it never touches the clipboard.  The user is generally not going to be doing stuff on the command line at all, so no token is needed.  I agree with keeping the console mode with a different option to run in tray mode.  The hub should not be started on sign-in the way the trayapp does.  The usage dashboard needs to be running even when you're not using it directly, to track quota, whereas the intent manager is more execute on demand.

<!-- Not intent: the steward's words that these words answer, quoted from the same chat. -->

> For owner commands in a terminal: a "Copy owner token" menu item, or the UI only?
>
> Should the hub start automatically when you log in?
