---
id: N-FQSC
date: 2026-12-02
topic: An application window on the system web view, with our own platform code (WebView2, WKWebView, WebKitGTK)
for: [R-C3ME, R-TKJG, I-H6GE, I-5VH0]
---
# An application window on the system web view, with our own platform code

**Summary:** On Windows it works without cgo and without a library: E-VA59 opened a
WebView2 window on the running hub's UI from a standard-library-only Go program (349 lines,
about 250 of them what a product needs), caught a click on X before the window closed, hid a
minimized window, and set an HttpOnly cookie in the web view itself. On Mac and Linux no
test was possible here. From documentation, both can be driven without cgo by loading the
system libraries at run time, but only through a third-party loader library
(`ebitengine/purego`, or an equivalent of our own, which would be large), because Go's
standard library has no `dlopen` without cgo. That is a decision for the owner (see the end).
The tray exists only on Windows today; Mac and Linux trays are each a separate, smaller piece
of work.

**How this was read:** Windows: tested on this machine in E-VA59 (Windows 11 Enterprise,
WebView2 runtime 158.0.4370.45). Mac and Linux: **not tested on hardware**, answered from
documentation. A web search on 2026-12-02 returned snippets of the pages cited below; the
pages were not opened in full. Points marked *(unverified)* are from the author's prior
knowledge or inference and have no source checked in this session.

## 1. Windows: WebView2 from pure Go

- **No cgo needed (tested).** E-VA59 built with `CGO_ENABLED=0` on a machine with no C
  compiler. It calls the COM interfaces by vtable index with `syscall.SyscallN`, and makes
  the callback objects WebView2 needs (completion handlers) as Go structs holding a vtable of
  `syscall.NewCallback` functions. The vtable indexes were written from memory of the
  published `WebView2.h`; every one used worked, so they are right for the methods used.
- **Loader.** Two ways to start WebView2:
  1. `WebView2Loader.dll` from the SDK (the documented route; the SDK's
     `CreateCoreWebView2EnvironmentWithOptions`). It isn't on a stock machine (none found on
     this one), so it must be embedded in the hub and written out or mapped at run time.
     About 150 KB *(unverified)*. Source: [WebView2 distribution][dist] says apps normally
     ship the loader as part of the SDK.
  2. The runtime's own `EmbeddedBrowserWebView.dll` and its export
     `CreateWebViewEnvironmentWithOptionsInternal` (the function the loader calls). E-VA59
     used this and it worked. It is not documented in the public API reference as far as
     was found, so Microsoft may change it; the trade is no embedded DLL against that risk.
     A product could try this and fall back to an embedded loader.
- **Size.** E-VA59: 349 lines of Go, about 250 of product-relevant code. With the extras in
  E-VA59's result, about 350 to 450 lines. The part that is least familiar is the COM
  plumbing (about 60 lines), written once.
- **Is the runtime there?** Windows 11: yes, the Evergreen runtime "is preinstalled onto all
  Windows 11 devices as a part of the Windows 11 operating system". Windows 10: mostly. "A
  small number of Windows 10 devices" lack it, though Microsoft pushed it to eligible ones.
  Source: [WebView2 distribution][dist], [Evergreen vs fixed version][evergreen]. This
  machine has it installed under `Program Files (x86)\Microsoft\EdgeWebView\Application\`.
- **If it isn't present.** Detect it before creating the window: the registry (documented
  in [WebView2 distribution][dist]; the key is under
  `HKLM\SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`,
  value `pv`; *unverified* from memory) or by the environment call failing. Then the hub
  can offer the ~2 MB online bootstrapper (Microsoft's installer; [dist]) or fall back to
  opening the owner's browser with the sign-in link as today. Which fallback to build is the
  owner's choice.
- **User data folder.** Passed to the environment call. If not given, the SDK default is a
  `<exe name>.WebView2` folder next to the executable, which is wrong for a program in a
  protected folder; the hub should pass its own, for example under its data folder
  (`intent-mgr` in the user's config folder). Cookies, cache and local storage live there.
  *(default location: unverified)*.
- **Owner's cookie (tested).** `Network.setCookie` through `CallDevToolsProtocolMethod`
  accepted an HttpOnly, SameSite=Strict cookie for `127.0.0.1` before the first navigation
  and `Network.getCookies` returned it. The documented alternative is the SDK's cookie
  manager (`ICoreWebView2CookieManager.AddOrUpdateCookie`, [cookie manager docs][cookies],
  not used in E-VA59). Either way no sign-in link or one-time key (D-T2VB) is needed for the
  app window; the hub sets the owner's token cookie itself. Untested: that `web.go` accepts a
  cookie set this way (it should: it compares the value).
- **Several windows.** Not needed, but note that the app window is a second "browser" next to
  the owner's own browser; it keeps its own cookie jar and its own connections (relevant to
  D-GQQK, below).

## 2. Windows: X, minimize, one message loop

- **X (tested).** A click on X (and Alt+F4, and the task bar's Close) arrives in the
  window procedure as `WM_CLOSE`. The program asks the hub (an in-process call: the hub and
  the window are the same process) whether runs are going. If none, it calls `DestroyWindow`;
  otherwise it shows the keep-running / quit-anyway choice and either returns without calling
  `DefWindowProc` (the window stays) or destroys the window. E-VA59 proved the interception
  and both outcomes with a scripted answer. The real prompt: `MessageBoxW` with Yes/No (the
  tray's Quit already does this, `tray_windows.go` uses `mbYesNo`), or HTML in the page; the
  box is simpler and consistent with the tray. `WM_QUERYENDSESSION` (Windows shutting down)
  should not prompt, as the tray already treats it.
- **Minimize to the tray only (tested in part).** On `WM_SIZE` with `SIZE_MINIMIZED`,
  `ShowWindow(SW_HIDE)` leaves a hidden window, which has no task bar button
  (`IsWindowVisible=0` in E-VA59; the task bar itself wasn't looked at). The tray's "Open"
  (and the icon's click) then calls `ShowWindow(SW_RESTORE)` and `SetForegroundWindow`. With
  the setting off the window is left alone and Windows shows its button. Caveat: hiding
  inside `WM_SIZE` is done from within the minimize animation; a cleaner way
  *(unverified)* is to handle `WM_SYSCOMMAND`/`SC_MINIMIZE` and hide there.
- **One message loop, one thread.** `runTray` already locks an OS thread and runs a
  `GetMessage` loop for its hidden window. A window class and a window created on that same
  thread are served by the same loop (`DispatchMessage` goes to whichever window the message
  is for), and WebView2 needs a single-threaded apartment on a thread that pumps messages,
  which that thread is once `CoInitializeEx(COINIT_APARTMENTTHREADED)` is called on it. So:
  the window code is created in `runTray`'s thread before the loop, the tray's `wmTrayQuit`
  path destroys it too, and no second thread is needed. *(Same thread not tried; E-VA59 had
  no tray. The reasoning follows from the Win32 message model.)* Work done on other
  goroutines (the hub's server, the poller) reaches the window by `PostMessage`, as the
  tray's poller already does. WebView2 callbacks arrive on this thread, so they must not
  block.
- **The tray's balloon click and `open`.** Today `trayUI.open` starts the owner's browser
  with a signed-in URL. With an app window, "Open" shows or restores the window and, when a
  popup was clicked, navigates it to the page. The sign-in key code stays for the console
  mode and for opening the owner's own browser.

## 3. Mac and Linux (not tested on hardware)

**Can cgo be avoided?** Yes in principle, by loading the libraries at run time; no, with the
standard library alone. Go's standard library cannot `dlopen` without cgo. The established
cgo-free route is [`ebitengine/purego`][purego]: it calls C functions from Go with
`CGO_ENABLED=0` on macOS and Linux (amd64 and arm64), has `Dlopen`/`RegisterLibFunc`,
callbacks from C into Go (`NewCallback`), and an `objc` package, a "low-level pure Go
objective-c runtime" that loads `objc_msgSend`. [go-macos/objc][gomacosobjc] is a bridge built
on it. The project describes itself as beta. Without it we would reimplement a dynamic loader
for Go, which is far more than "a few hundred lines". So Mac and Linux "without cgo" means
"with one small outside library", which the owner has to accept or refuse. (The hub has no
dependencies today; its `go.mod` has no `require` lines.) The alternative on those platforms
is cgo (a C compiler needed to build them, which breaks D-1PB8's "no cgo" for those builds
only).

**Mac, WKWebView (Cocoa through the Objective-C runtime).** Needs `NSApplication`,
`NSWindow`, `WKWebView`, and a class made at run time for the window delegate
(`windowShouldClose:` is Cocoa's equivalent of intercepting X) and for navigation
(`WKNavigationDelegate`, `WKUIDelegate` for new windows). purego's `objc` package can
register classes with Go methods *(unverified in this session; documented in its package
page)*. Cookies: `WKHTTPCookieStore setCookie:` on the web view's `WKWebsiteDataStore`
([Apple docs][wkcookie]), so no sign-in link is needed. Rough size: 300 to 450 lines
*(estimate)*. "Hide when minimized" has no direct meaning (the Dock shows minimized
windows); the closest is the application's activation policy, `.accessory`, which removes the
Dock icon *(unverified)*.

**Linux, WebKitGTK.** Needs `libgtk-3` and `libwebkit2gtk-4.1` (or `-4.0`) loaded by `dlopen`;
GTK is a C API with signals and callbacks, which purego's callbacks can serve. Intercepting X
is the window's `delete-event` signal (return TRUE to stop the close); minimize is
`window-state-event`; `gtk_window_set_skip_taskbar_hint` hides the task bar entry. Cookies
through `WebKitCookieManager` *(unverified)*. Rough size: 300 to 450 lines *(estimate)*. The
libraries must be installed on the owner's machine (not a given: "apt install
libwebkit2gtk-4.1-0"); Wayland compositors don't let an application detect or control
minimize in the same way *(unverified)*.

**The main thread.** On Mac, AppKit must run on the process's main thread, and `[NSApp run]`
blocks. On Linux, GTK's main loop must run on the thread that initialized GTK. In Go the
main goroutine starts on the main thread; locking it there (`runtime.LockOSThread` in an
`init` function, the usual trick) and running the UI loop from `main` keeps it, with the hub's
server and everything else on goroutines. So on Mac and Linux, the hub must start by handing
the main thread to the UI loop, instead of the hub's `serve` blocking `main`. That is a
structural change (section 5) but not a Windows one: the Windows tray already runs its loop on
a locked thread, and `runTray` calls `stop` on exit.

**Tray, Mac.** `NSStatusItem` from `NSStatusBar.systemStatusBar`, with an `NSMenu`; same
runtime machinery as the window, about 100 to 150 lines *(estimate)*. The status item has to
be created on the main thread too.

**Tray, Linux.** The standard is StatusNotifierItem over D-Bus
([freedesktop spec][sni]): the application registers an item on the session bus, and a "host"
(the desktop's panel) draws it. KDE, and desktops that carry an indicator host, show it;
GNOME needs an extension for it *(unverified from memory; the search found nothing on
this)*. Without cgo it needs a D-Bus client in Go: `godbus/dbus` is a pure-Go D-Bus library
(not checked this session; another outside library), or our own, which is substantial
(the wire format, authentication, name ownership, method dispatch: several hundred lines).
Rough size with a library: 200 to 300 lines (the icon is sent as pixel data over D-Bus, and a
menu through `com.canonical.dbusmenu`, which is a second interface) *(estimate)*. Alternatives
if the owner doesn't want D-Bus: no tray on Linux (the window's own close and minimize
behave as a normal application) or an `xdg`-less fallback.

## 4. Compatibility of the current UI in WebKit engines

The UI is server-rendered HTML with `layout.html` (one inline stylesheet and script) and
`chat.html`. What the code was checked for (`internal/hub/ui/`):

- **Server-sent events.** `new EventSource("/v1/events")` (`layout.html`). `EventSource` is
  in WebKit and Chromium alike, and E-VA59 confirmed it exists in WebView2. WKWebView and
  WebKitGTK were not tested. Per D-GQQK the hub shares one stream among tabs of one browser
  by a script in the page; each web view is its own browser with its own connection budget, so
  the app window adds one stream beside the owner's browser's. No change needed *(for the
  sharing script: whether it uses `BroadcastChannel` or `localStorage` isn't checked here;
  both exist in current WebKit and Chromium, but a web view that has no other tab sharing its
  storage would just keep its own stream)*.
- **Image paste.** `chat.html` listens for `paste` and reads `clipboardData.items`. WebView2
  behaves like Edge here (tested only that the page loads, not pasting). WKWebView and
  WebKitGTK support the clipboard events and `DataTransferItem` for images *(unverified; a
  WebKit quirk to test)*. File drag and drop: no drop handler found in the UI's
  files, so only the browser's default applies; the WebView2 default allows dropping
  external files *(unverified)* and would navigate the window to a dropped file, so
  `NavigationStarting` should refuse any non-hub URL (below).
- **Emoji icons.** Rendered from system fonts: Segoe UI Emoji on Windows, Apple Color Emoji
  on Mac, and on Linux only if an emoji font such as Noto Color Emoji is installed
  *(unverified)*. Nothing to change on Windows or Mac.
- **CSS.** The stylesheet uses custom properties, `color-scheme`, `prefers-color-scheme`,
  and `prefers-reduced-motion`; all are supported in current WebKit. No browser-specific
  prefixes were looked for.
- **Light/dark following the system.** `layout.html` has the media query and a
  `data-theme` override. WebView2's preferred color scheme follows the system unless the
  app sets it (`ICoreWebView2Profile::put_PreferredColorScheme`, [docs][webview2-api]
  *unverified*). WKWebView follows the window's effective appearance, which is the system's
  unless set. WebKitGTK follows GTK's theme setting, which depends on the desktop
  *(unverified)*. If the setting is `Auto` the media query already works in the window.
- **Links that leave the hub.** The templates have no link to an outside site (the
  only `target="_blank"` is on the chat image thumbnails, which point to the hub's own
  `/chat-images/...`). Chat text produced by workers may contain URLs; whether it is rendered
  as links wasn't checked. In a web view, a `target="_blank"` link asks for a new window.
  WebView2: `NewWindowRequested` (set `Handled`) and `NavigationStarting` (cancel when the
  host isn't the hub's). The hub's own images can open in the system's default browser
  (signed in or not: `/chat-images` needs the cookie) or in the same window; external URLs
  open in the default browser the way `trayUI.open` does (`rundll32 url.dll,FileProtocolHandler`).
  Mac: `WKUIDelegate` and `decidePolicyFor`, then `NSWorkspace openURL:`; Linux: the
  `decide-policy` signal and `xdg-open` *(all unverified)*.

## 5. What changes in the hub's structure and build

- **Startup (Windows).** `imgr tray` becomes the application: it starts the hub's server on
  a goroutine as today, then runs the message loop on the locked thread, with the window
  created before the loop. A window-less tray and a console mode stay: `imgr serve`
  doesn't touch any window code, so it works where the runtime is missing and on servers.
  A command-line or setting choice (a `--no-window` flag, or "open in my browser" in the tray
  menu) keeps the owner's browser path; `signInURL` stays for it.
- **Startup (Mac, Linux).** `main` must give the main thread to the UI loop and run the hub
  on a goroutine (section 3). Today `runTray` is Windows only and `tray_other.go` says so.
  The UI loop moves behind a small interface (`runUI(h, stop)`) with one file per platform
  (`ui_windows.go`, `ui_darwin.go`, `ui_linux.go`, tagged by build constraints, like
  `tray_windows.go`/`tray_other.go`) so Mac and Linux need "only minor platform-dependent
  changes" (R-C3ME): the shared part is the hub-facing logic (are runs going, what to show,
  what the close prompt says, which URL, which cookie, which links leave); each platform is
  the window, the web view, the tray and the prompt.
- **Build.** Windows: `go build -ldflags=-H=windowsgui` as today; the batch files
  (`build-run.bat`, `run.bat`) need no change, because the app is the same `imgr-tray.exe`.
  No manifest is required for WebView2 (DPI: the tray's `SetProcessDpiAwarenessContext` call
  already runs; WebView2 on a per-monitor-v2 window is better, which is a one-line change
  *(unverified)*). If the loader DLL is embedded, `go:embed` (stdlib) does it. Mac: needs a
  `.app` bundle only for a proper Dock presence; a plain binary runs as a process but
  without an app identity. Linux: nothing special.
- **Console mode and the browser path.** Keep `imgr serve` as is. In the app, tray menu
  "Open in browser" keeps today's `open`.
- **The prompt on quit.** The tray's Quit already warns while runs go; the shared
  code is what R-TKJG asks for in one place: one function `confirmQuit(h)` that both X and
  tray Quit call, with the platform supplying only the dialog.
- **Tests.** The hub-facing decisions can be unit tested in the shared file; the platform
  files cannot be run in CI without a desktop. The existing `*_windows.go` is covered the same
  way.

## Recommended split of the build

Choices for the owner first:

1. **Mac and Linux without cgo needs one outside library (`purego`, and for the Linux tray a
   D-Bus library) or cgo.** The requirement says "no library or framework" for the window; a
   small loader is not the web-view framework the owner ruled out, but it is a dependency in a
   hub that has none. Options: (a) accept purego (and godbus) for Mac and Linux only;
   (b) cgo on Mac and Linux only; (c) Windows only for now. Recommendation: build Windows
   now; decide this when Mac or Linux becomes real.
2. **Windows loader:** the runtime's own export (no extra file, undocumented) or an embedded
   `WebView2Loader.dll` (documented, ~150 KB). Recommendation: try the runtime's export, fall
   back to an embedded loader if it ever fails; or ship the DLL from the start if the owner
   wants nothing undocumented.
3. **If the runtime is missing on Windows:** install through Microsoft's bootstrapper,
   or fall back to the owner's browser with a message. Recommendation: the fallback.
4. **The quit prompt:** a Windows `MessageBox` (consistent with the tray, small) or
   in-page HTML. Recommendation: the message box.
5. **Tray on Linux** (when Linux comes): D-Bus StatusNotifierItem, or none.

Work items, in order:

1. **Shared logic and structure:** `runUI` interface per platform, `confirmQuit` shared by
   X and tray Quit, the "close when minimized" setting stored and shown in the UI, no window
   code yet; Windows stub that opens the browser as today. Small; unblocks the rest.
2. **Windows window:** environment, controller, navigate, cookie, resize, DPI; created on
   the tray's thread; loader choice (decision 2); runtime-missing fallback (decision 3). The
   core of R-C3ME. About 350 to 450 lines.
3. **Windows X and minimize:** `WM_CLOSE` to `confirmQuit`, quit-anyway, hide on minimize
   when the setting is on, tray restore. R-TKJG. Depends on 1 and 2; can share a work item
   with 2 if kept in one file.
4. **Links and compatibility pass on Windows:** `NewWindowRequested`/`NavigationStarting`
   handling, external links to the default browser, drag-and-drop containment, paste test,
   the owner trying the real UI. Depends on 2.
5. **Mac (after decision 1):** window, web view, delegate, status item.
6. **Linux (after decision 1):** window, web view, `delete-event`, tray decision.
   Items 5 and 6 both need the main-thread startup change; it belongs to whoever goes first.

Both Mac and Linux are untested on hardware; budget a session on a real machine of each
before trusting the sizes above.

## Sources

- [dist]: Microsoft Learn, "Distribute your app and the WebView2 Runtime":
  <https://learn.microsoft.com/microsoft-edge/webview2/concepts/distribution> (read as a
  search snippet only).
- [evergreen]: "Evergreen vs fixed version of the WebView2 Runtime":
  <https://learn.microsoft.com/microsoft-edge/webview2/concepts/evergreen-vs-fixed-version>
  (snippet only).
- [cookies]: Microsoft Learn, WebView2 cookie manager API, `ICoreWebView2CookieManager`
  (<https://learn.microsoft.com/microsoft-edge/webview2/reference/win32/icorewebview2cookiemanager>;
  address from memory, not opened).
- [webview2-api]: the WebView2 Win32 API reference
  (<https://learn.microsoft.com/microsoft-edge/webview2/reference/win32/>; not opened).
- [purego]: <https://github.com/ebitengine/purego> and
  <https://pkg.go.dev/github.com/ebitengine/purego> (search snippets).
- [gomacosobjc]: <https://github.com/go-macos/objc> (snippet).
- [sni]: freedesktop.org, StatusNotifierItem Specification:
  <https://www.freedesktop.org/specifications/statusnotifieritem/> (snippet).
- [wkcookie]: Apple, `WKHTTPCookieStore`
  (<https://developer.apple.com/documentation/webkit/wkhttpcookiestore>; from memory, not
  opened).
- This project: E-VA59 (the prototype and its log), `internal/hub/tray_windows.go`,
  `internal/hub/ui/layout.html`, `internal/hub/ui/chat.html`, D-1PB8, D-GQQK, D-T2VB.

[dist]: https://learn.microsoft.com/microsoft-edge/webview2/concepts/distribution
[evergreen]: https://learn.microsoft.com/microsoft-edge/webview2/concepts/evergreen-vs-fixed-version
[cookies]: https://learn.microsoft.com/microsoft-edge/webview2/reference/win32/icorewebview2cookiemanager
[webview2-api]: https://learn.microsoft.com/microsoft-edge/webview2/reference/win32/
[purego]: https://github.com/ebitengine/purego
[gomacosobjc]: https://github.com/go-macos/objc
[sni]: https://www.freedesktop.org/specifications/statusnotifieritem/
[wkcookie]: https://developer.apple.com/documentation/webkit/wkhttpcookiestore
