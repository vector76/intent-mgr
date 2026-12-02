---
id: I-H6GE
author: Jamie
date: 2026-12-02
captured_from: hub, chat with the steward of Intent Manager, message(s) M-89, M-91
message_timestamps: [2026-12-02T20:53:44Z, 2026-12-02T21:02:00Z]
supersedes: []
tags: [chat]
---

<!-- Verbatim human input. Do not edit. Corrections or changes of mind go in a NEW entry. -->
Ok let's talk about what happens if we make it a native application using webkit, instead of the current tray icon background app + browser.  I like the tray icon and I might want to keep it even if it were a native app, but I'm thinking a normal windows app not within Chrome or Edge might be nice in its own way.  How difficult is it do do that?

---

That's what I meant: WebView2, or whatever platform viewer Tauri uses, unlike Electron which ships a whole copy.
I want it such that clicking X in the upper right to close the app will detect if there are still runs going and give the user a warning.  I think this means your first option is not viable because it's not really in control of the window, but you tell me.  The third option, of a platform-native rewrite, is not on the table.  I want to be able to reuse a lot of stuff to make Linux or Mac applications and my hope is that, like Tauri, it would be possible to do so with a few minor platform-dependent tweaks or perhaps it just works.  Note I am not interested in making it a Tauri application, I am just using that as a point of comparison.

Tell me more about option 2 and the external dependencies.  Or other architectural implications, both benefits and drawbacks of moving to a WebView2 interface.

<!-- Not intent: what these words respond to: the steward's words quoted from the same chat, a worker's question or a decision a worker made, as the hub has them. -->

> Edge in app mode (a few hours).
>
> A truly native UI (WinUI or similar, weeks).
