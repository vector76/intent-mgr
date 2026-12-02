---
id: E-VA59
date_started: 2026-12-02
status: done
kind: build
question_from: [R-C3ME, R-TKJG, I-H6GE, I-5VH0]
---
# Can a pure-Go program host a WebView2 window on the hub's UI and catch a click on X?

**Question:** Can WebView2 be hosted from pure Go, with no cgo and no library, through its
COM interfaces (R-C3ME)? Can the window's X be intercepted before the window closes, so the
hub can ask "keep running or quit anyway" (R-TKJG)? Can a minimized window leave the task
bar? Can the program set a cookie in the web view itself, so no sign-in link is needed?

**Method:** `main.go` (349 lines, standard library only, `CGO_ENABLED=0`; `go.mod` has no
requirements) is a throwaway program kept in this folder. Nothing under `cmd/` or
`internal/` changed. Build: `CGO_ENABLED=0 go build -o e-webview2.exe .` (this machine has no
C compiler, so cgo could not have been used by accident). Run against the running hub:
`e-webview2.exe -auto -url http://127.0.0.1:7420/ -log run.log`.

What it does:

1. Locks its OS thread, starts a single-threaded COM apartment (`CoInitializeEx`), registers a
   window class (`syscall.NewCallback` for the window procedure, as `tray_windows.go` does),
   creates a top-level window.
2. Loads `EmbeddedBrowserWebView.dll` from the installed Evergreen runtime
   (`...\EdgeWebView\Application\<version>\EBWebView\x64\`) and calls its export
   `CreateWebViewEnvironmentWithOptionsInternal(checkRunning, runtimeType, userDataDir,
   options, handler)`. That is the function the SDK's `WebView2Loader.dll` calls; no
   `WebView2Loader.dll` was needed (none exists on this machine).
3. Implements the completion handlers as COM objects made in Go (a struct holding a pointer to
   a four-entry vtable of `syscall.NewCallback` functions). Calls the WebView2 interfaces by
   vtable index (`syscall.SyscallN`): Environment `CreateCoreWebView2Controller`, Controller
   `put_Bounds`/`put_IsVisible`/`get_CoreWebView2`, WebView `Navigate`, `ExecuteScript`,
   `add_NavigationCompleted`, `CallDevToolsProtocolMethod`.
4. Sets a cookie with the DevTools call `Network.setCookie` (HttpOnly, SameSite=Strict),
   reads it back with `Network.getCookies`, then navigates to the hub.
5. In `WM_CLOSE`, logs and does not call `DefWindowProc`, which keeps the window open; a
   "quit anyway" answer calls `DestroyWindow`. (Interactively it shows a Yes/No `MessageBox`;
   with `-auto` it answers by script: keep running the first time, quit the second.)
6. In `WM_SIZE` with `SIZE_MINIMIZED`, hides the window (`ShowWindow(SW_HIDE)`) when the
   "close when minimized" flag is on.
7. `-auto` stands in for the owner by posting `WM_SYSCOMMAND` with `SC_MINIMIZE` and
   `SC_CLOSE`, which are the messages the title bar's minimize and X buttons send (X's
   `SC_CLOSE` becomes `WM_CLOSE` in `DefWindowProc`). The handler was therefore exercised by
   the same message path as a click, but no one physically clicked, and the window was not
   looked at.

**Result:** `run.log` holds the run (Windows 11 Enterprise, WebView2 runtime 158.0.4370.45,
Go 1.27):

- **Yes: a pure-Go, no-cgo program opened a WebView2 window on the hub's UI.** The
  environment was created (`hr=0`), the page loaded (`NavigationCompleted:
  http://127.0.0.1:7420/`), and script run in the page reported the title "Intent Manager",
  `EventSource` available (`typeof` is `function`), and a Chrome/Edge 158 user agent. Whether
  it painted correctly was not inspected by eye; no screenshot was taken.
- **Yes: it caught a click on X before the window closed.** `WM_CLOSE caught (#1) before
  the window closed`; answering "keep running" left the window visible (`visible=1`); the
  second X was answered "quit anyway" and the window was destroyed and the loop left cleanly
  (exit code 0). The real MessageBox path was written but not exercised.
- **Cookie:** `Network.setCookie` returned `success:true` and `getCookies` listed the cookie
  as `httpOnly:true`, `sameSite:Strict`, for host `127.0.0.1`. So the program itself can put
  the owner's cookie in the web view before the first page load. The prototype used a dummy
  value, not the hub's real owner token (it doesn't have it and the hub wasn't touched), so
  that the hub accepts such a cookie was not tested; `web.go` accepts any cookie whose value
  equals the owner token, so it should.
- **Minimize to the task bar or not:** with the flag on, a minimized window had
  `IsWindowVisible=0` (a hidden top-level window has no task bar button). That the button was
  gone was inferred from the window being hidden, not seen on the task bar. Restoring with
  `ShowWindow(SW_RESTORE)` (what a tray click would do) brought it back. With the flag off,
  the window is left to Windows (not run).
- **Size:** 349 lines in total. About 60 of them are the prototype's own scaffolding
  (flags, logging, `autoDrive`, the cookie test); the part a product needs (window, loader,
  COM plumbing, controller, resize, navigate, close and minimize handling) is about 250.
  Adding what the prototype skips (new-window requests, permission and download handling,
  the cookie through the real token, the keep-running check against the hub, DPI messages,
  an icon, focus handling, zoom keys) puts the Windows share at roughly 350 to 450 lines,
  which fits "a few hundred".
- **Rough edges found:** `go vet` warns "possible misuse of unsafe.Pointer" five times (raw COM
  needs it; the tray code avoids it only because Win32 calls take plain values). The loader
  entry point used is exported by the runtime but, as far as this experiment found, not
  documented (see N-FQSC); the documented route is `WebView2Loader.dll`, which would be embedded in
  the executable (about 150 KB, unverified) and written out or loaded from memory. The COM
  objects' `QueryInterface` answers yes to every interface, which worked here but is a
  shortcut.

**What it changed:** Questions 1 and 2 of W-F7M7 are settled for Windows: the window needs no
cgo and no library, X can be intercepted in the window procedure, and the cookie can be set
directly. It does not change the intent. It leaves open which loader route to use (the runtime's own
export, or an embedded `WebView2Loader.dll`), see N-FQSC.
