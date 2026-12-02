//go:build windows

package hub

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// The app window on Windows (R-C3ME, I-H6GE, I-5VH0, I-PETH): the UI in a window of the hub's
// own, drawn by the system's WebView2 runtime, in plain Win32 and COM through syscall. No cgo, no
// library, no loader DLL: WebView2 is started through the installed runtime's own loader entry
// point (CreateWebViewEnvironmentWithOptionsInternal in EmbeddedBrowserWebView.dll), as the
// prototype E-VA59 did, and the COM objects WebView2 needs to call back are Go values holding
// vtables of syscall.NewCallback functions. The window is made on the tray's thread and served by
// the tray's message loop; WebView2's callbacks arrive there too, so they never block. If WebView2
// can't be started the owner's browser opens instead and the owner is told why (openApp).

var (
	ole32                  = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx     = ole32.NewProc("CoInitializeEx")
	procCoTaskMemFree      = ole32.NewProc("CoTaskMemFree")
	procShowWindow         = user32.NewProc("ShowWindow")
	procIsIconic           = user32.NewProc("IsIconic")
	procGetClientRect      = user32.NewProc("GetClientRect")
	procSendMessageW       = user32.NewProc("SendMessageW")
	procGetWindowPlacement = user32.NewProc("GetWindowPlacement")
	procSetWindowPlacement = user32.NewProc("SetWindowPlacement")
	procSetWindowPos       = user32.NewProc("SetWindowPos")
	procMonitorFromRect    = user32.NewProc("MonitorFromRect")
	procLoadCursorW        = user32.NewProc("LoadCursorW")
	procGetDpiForSystem    = user32.NewProc("GetDpiForSystem")
)

const (
	wmSize, wmSetFocus, wmSetIcon, wmExitSizeMove = 0x5, 0x7, 0x80, 0x232
	wmDpiChanged                                  = 0x02E0
	wmSysCommand, scMinimize                      = 0x0112, 0xF020
	sizeMinimized                                 = 1
	swHide, swShowNormal, swShowMaximized         = 0, 1, 3
	swShow, swRestore                             = 5, 9
	wpfRestoreToMaximized                         = 2
	wsOverlappedWindow                            = 0x00CF0000
	cwUseDefault                                  = 0x80000000
	iconSmall, iconBig                            = 0, 1
	smCxIcon, smCxScreen, smCyScreen              = 11, 0, 1
	swpNoZOrder, swpNoActivate                    = 0x4, 0x10
)

// closeWhenMinimized reads the "close when minimized" setting.
func (h *Hub) closeWhenMinimized() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.st.Settings.CloseWhenMinimized
}

type winRect struct{ Left, Top, Right, Bottom int32 }

type winPlacementStruct struct {
	Length, Flags, ShowCmd uint32
	MinPos, MaxPos         [2]int32
	Normal                 winRect
}

// ---- COM objects made in Go: a pointer to a vtable, the shape every COM caller expects.

type comObj struct{ vtbl *[4]uintptr }

var (
	comKeep     []*comObj // the callbacks' objects, kept reachable for as long as COM may call them
	comHandlers = map[uintptr]func(a, b uintptr) uintptr{}
	comVtbl     [4]uintptr
	comOnce     sync.Once
)

// comHandler makes a COM object whose Invoke runs f. QueryInterface answers "yes, I am that" for
// any interface, and AddRef and Release do nothing (the objects live as long as the process).
// Only the tray's thread makes and calls them.
func comHandler(f func(a, b uintptr) uintptr) uintptr {
	comOnce.Do(func() {
		comVtbl[0] = syscall.NewCallback(func(this, iid, out uintptr) uintptr { *(*uintptr)(unsafe.Pointer(out)) = this; return 0 })
		comVtbl[1] = syscall.NewCallback(func(this uintptr) uintptr { return 1 })
		comVtbl[2] = syscall.NewCallback(func(this uintptr) uintptr { return 1 })
		comVtbl[3] = syscall.NewCallback(func(this, a, b uintptr) uintptr { return comHandlers[this](a, b) })
	})
	o := &comObj{vtbl: &comVtbl}
	comKeep = append(comKeep, o)
	p := uintptr(unsafe.Pointer(o))
	comHandlers[p] = f
	return p
}

// comCall calls method number i of the COM object p.
func comCall(p uintptr, i int, args ...uintptr) uintptr {
	vt := *(*uintptr)(unsafe.Pointer(p))
	fn := *(*uintptr)(unsafe.Pointer(vt + uintptr(i)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{p}, args...)...)
	return r
}

func wstr(s string) uintptr { return uintptr(unsafe.Pointer(utf16(s))) }

// utf16At reads a zero-ended UTF-16 string COM handed us.
func utf16At(p uintptr) string {
	if p == 0 {
		return ""
	}
	var u []uint16
	for ; *(*uint16)(unsafe.Pointer(p)) != 0; p += 2 {
		u = append(u, *(*uint16)(unsafe.Pointer(p)))
	}
	return syscall.UTF16ToString(u)
}

// webView2Loader finds the Evergreen runtime's own loader library, the newest installed.
func webView2Loader() (string, error) {
	var found []string
	for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles")} {
		if base == "" {
			continue
		}
		m, _ := filepath.Glob(filepath.Join(base, "Microsoft", "EdgeWebView", "Application", "*", "EBWebView", "x64", "EmbeddedBrowserWebView.dll"))
		found = append(found, m...)
	}
	if len(found) == 0 {
		return "", errors.New("the WebView2 runtime isn't installed")
	}
	sort.Strings(found)
	return found[len(found)-1], nil
}

// ---- the window

// appWindow is the app window and its web view. Everything here runs on the tray's thread.
type appWindow struct {
	t          *trayUI
	hwnd       uintptr
	controller uintptr
	webview    uintptr
	ready      bool // the page is loading: the cookie is set and the web view can be navigated
	dead       bool // the window is gone: late callbacks do nothing
	shown      bool // it has been shown once (the first time applies the remembered placement)
	path       string
	saved      windowPlacement
	haveSaved  bool
	icons      [2]uintptr // the big and small icons, which the window doesn't own
}

var (
	appClassOnce sync.Once
	appClassErr  error
)

func registerAppClass(inst uintptr) error {
	appClassOnce.Do(func() {
		cursor, _, _ := procLoadCursorW.Call(0, 32512) // IDC_ARROW
		wc := wndClassEx{WndProc: syscall.NewCallback(appWndProc), Instance: inst, Cursor: cursor, Background: 6,
			ClassName: utf16("IntentManagerWindow")}
		wc.Size = uint32(unsafe.Sizeof(wc))
		if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
			appClassErr = fmt.Errorf("registering the window's class: %v", err)
		}
	})
	return appClassErr
}

// openApp shows the UI in the app window: it makes the window the first time, and afterwards
// shows, restores and raises the one there is. path is the page to go to ("" leaves the window
// where it is; a new window opens "/"). If the window can't be had, the owner's browser opens
// the page instead and the owner is told why.
func (t *trayUI) openApp(path string) {
	if t.win != nil && !t.win.dead {
		t.win.show(path)
		return
	}
	if err := t.newAppWindow(path); err != nil {
		t.fallback(path, err.Error())
	}
}

// fallback opens the owner's browser, signed in, and says why the window didn't open. The
// message is a dialog on its own thread (the tray's thread keeps serving its loop), one at a time.
func (t *trayUI) fallback(path, why string) {
	msg := appFallbackMessage(why)
	fmt.Fprintln(os.Stderr, time.Now().Format(time.RFC3339), "imgr tray:", msg)
	t.open(path)
	if atomic.CompareAndSwapInt32(&t.noticeOpen, 0, 1) {
		go func() {
			messageBox(0, msg, appWindowTitle, mbOK|mbIconInfo)
			atomic.StoreInt32(&t.noticeOpen, 0)
		}()
	}
}

// newAppWindow makes the window (hidden) and starts WebView2 in it. The rest happens in
// callbacks as WebView2 answers; a failure there ends in fallback (appWindow.fail).
func (t *trayUI) newAppWindow(path string) error {
	if webView2Disabled() {
		return errors.New("turned off by " + noWebView2Env)
	}
	dll, err := webView2Loader()
	if err != nil {
		return err
	}
	create := syscall.NewLazyDLL(dll).NewProc("CreateWebViewEnvironmentWithOptionsInternal")
	if err := create.Find(); err != nil {
		return fmt.Errorf("the WebView2 runtime has no loader entry point: %v", err)
	}
	userData := filepath.Join(t.h.cfg.Dir, "webview2")
	if err := os.MkdirAll(userData, 0o700); err != nil {
		return err
	}
	inst, _, _ := procGetModuleHandleW.Call(0)
	if err := registerAppClass(inst); err != nil {
		return err
	}
	dpi, _, _ := procGetDpiForSystem.Call()
	if dpi == 0 {
		dpi = 96
	}
	cx, cy := 1200*int(dpi)/96, 800*int(dpi)/96
	if sw, _, _ := procGetSystemMetrics.Call(smCxScreen); sw > 0 && cx > int(sw)*9/10 {
		cx = int(sw) * 9 / 10
	}
	if sh, _, _ := procGetSystemMetrics.Call(smCyScreen); sh > 0 && cy > int(sh)*9/10 {
		cy = int(sh) * 9 / 10
	}
	hwnd, _, cerr := procCreateWindowExW.Call(0, wstr("IntentManagerWindow"), wstr(appWindowTitle),
		wsOverlappedWindow, cwUseDefault, cwUseDefault, uintptr(cx), uintptr(cy), 0, 0, inst, 0)
	if hwnd == 0 {
		return fmt.Errorf("creating the window: %v", cerr)
	}
	if path == "" {
		path = "/"
	}
	w := &appWindow{t: t, hwnd: hwnd, path: path}
	if p, ok := loadPlacement(t.h.cfg.Dir); ok {
		r := winRect{int32(p.Left), int32(p.Top), int32(p.Left + p.Width), int32(p.Top + p.Height)}
		if m, _, _ := procMonitorFromRect.Call(uintptr(unsafe.Pointer(&r)), 0); m != 0 { // still on a screen
			w.saved, w.haveSaved = p, true
		}
	}
	t.win = w
	w.setIcons()

	onController := comHandler(func(hr, ctl uintptr) uintptr {
		if w.dead {
			return 0
		}
		if hr != 0 {
			w.fail(fmt.Sprintf("creating the web view failed: %#x", hr))
			return 0
		}
		w.controller = ctl
		comCall(ctl, 1) // AddRef: we keep it
		var wv uintptr
		comCall(ctl, 25, uintptr(unsafe.Pointer(&wv))) // get_CoreWebView2
		w.webview = wv
		w.guardNavigation()
		comCall(ctl, 4, 1) // put_IsVisible
		w.resize()
		w.startPage()
		return 0
	})
	onEnv := comHandler(func(hr, env uintptr) uintptr {
		if w.dead {
			return 0
		}
		if hr != 0 {
			w.fail(fmt.Sprintf("starting WebView2 failed: %#x", hr))
			return 0
		}
		comCall(env, 3, w.hwnd, onController) // CreateCoreWebView2Controller
		return 0
	})
	// (checkRunning, runtimeType = installed, user data folder, options, handler)
	if r, _, _ := create.Call(1, 0, wstr(userData), 0, onEnv); r != 0 {
		w.destroy() // WM_DESTROY frees its icons and clears t.win
		return fmt.Errorf("WebView2's loader refused to start: %#x", r)
	}
	return nil
}

// comString reads and frees a string a WebView2 getter allocated (the call is made by f).
func comString(f func(out *uintptr)) string {
	var p uintptr
	f(&p)
	if p == 0 {
		return ""
	}
	s := utf16At(p)
	procCoTaskMemFree.Call(p)
	return s
}

// guardNavigation keeps the window on the hub (R-C3ME). A navigation to anywhere else is
// canceled, and if it is a web address the owner's default browser opens it (a link, a redirect;
// a file dropped on the window is a file: address, which only gets canceled). A request for a new
// window (target="_blank", window.open) is always handled here so WebView2 never makes a second
// window: a page of the hub opens in the owner's browser, signed in (the chat's image thumbnails
// are such links; the window has no back button, so showing one in place would strand the owner),
// and an outside address opens in the browser too.
func (w *appWindow) guardNavigation() {
	var tok [8]byte // the event registration token (never used: the handlers live as long as the window)
	onNav := comHandler(func(_, args uintptr) uintptr {
		if w.dead {
			return 0
		}
		uri := comString(func(o *uintptr) { comCall(args, 3, uintptr(unsafe.Pointer(o))) }) // get_Uri
		switch classifyNav(w.t.h.URL(), uri) {
		case navAllow:
		case navExternal:
			comCall(args, 8, 1) // put_Cancel
			openInBrowser(uri)
		default:
			comCall(args, 8, 1)
		}
		return 0
	})
	comCall(w.webview, 7, onNav, uintptr(unsafe.Pointer(&tok))) // add_NavigationStarting
	onNew := comHandler(func(_, args uintptr) uintptr {
		if w.dead {
			return 0
		}
		comCall(args, 6, 1) // put_Handled: no new WebView2 window, whatever the address
		uri := comString(func(o *uintptr) { comCall(args, 3, uintptr(unsafe.Pointer(o))) })
		switch classifyNav(w.t.h.URL(), uri) {
		case navAllow:
			w.t.open(hubPathOf(uri))
		case navExternal:
			openInBrowser(uri)
		}
		return 0
	})
	var tok2 [8]byte
	comCall(w.webview, 44, onNew, uintptr(unsafe.Pointer(&tok2))) // add_NewWindowRequested (ICoreWebView2 slot 44: after get_CanGoForward 39, GoBack 40, GoForward 41, GetDevToolsProtocolEventReceiver 42, Stop 43)
}


// openInBrowser opens a web address in the owner's default browser (as trayUI.open does).
func openInBrowser(u string) {
	cmd := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "rundll32.exe"), "url.dll,FileProtocolHandler", u)
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, time.Now().Format(time.RFC3339), "imgr tray: opening the browser:", err)
		return
	}
	go func() { _ = cmd.Wait() }()
}

// startPage sets the owner's cookie in the web view (HttpOnly, through the DevTools protocol),
// then goes to the page and shows the window: no sign-in link or key is used for the window.
func (w *appWindow) startPage() {
	call := func(method, params string, done func(hr, res uintptr)) {
		comCall(w.webview, 36, wstr(method), wstr(params), comHandler(func(hr, res uintptr) uintptr {
			if !w.dead {
				done(hr, res)
			}
			return 0
		}))
	}
	call("Network.enable", "{}", func(hr, _ uintptr) {
		call("Network.setCookie", ownerCookieParams(w.t.h.URL(), w.t.h.OwnerToken()), func(hr, res uintptr) {
			if hr != 0 {
				w.fail(fmt.Sprintf("giving the window the owner's cookie failed: %#x", hr))
				return
			}
			w.ready = true
			w.navigate(w.path)
			w.present()
		})
	})
}

// fail ends a window that never came up: it closes it and opens the owner's browser instead.
func (w *appWindow) fail(why string) {
	path := w.path
	w.destroy()
	w.t.fallback(path, why)
}

// destroy closes the window now (and its web view, through WM_DESTROY).
func (w *appWindow) destroy() {
	if !w.dead {
		procDestroyWindow.Call(w.hwnd)
	}
}

func (w *appWindow) navigate(path string) {
	comCall(w.webview, 5, wstr(appPageURL(w.t.h.URL(), path))) // Navigate
}

// show is Open on a window that exists: bring it to the front, going to path if given.
func (w *appWindow) show(path string) {
	if !w.ready { // still starting: the page it opens when ready is the latest asked for
		if path != "" {
			w.path = path
		}
		return
	}
	if path != "" {
		w.navigate(path)
	}
	w.present()
}

// present shows the window, restores it if minimized, and brings it to the front. The first
// time it applies the placement the last run left.
func (w *appWindow) present() {
	if !w.shown {
		w.shown = true
		cmd := uintptr(swShowNormal)
		if w.haveSaved {
			if w.saved.Maximized {
				cmd = swShowMaximized
			}
			wp := winPlacementStruct{ShowCmd: uint32(cmd), Normal: winRect{int32(w.saved.Left), int32(w.saved.Top),
				int32(w.saved.Left + w.saved.Width), int32(w.saved.Top + w.saved.Height)}}
			wp.Length = uint32(unsafe.Sizeof(wp))
			procSetWindowPlacement.Call(w.hwnd, uintptr(unsafe.Pointer(&wp)))
		}
		procShowWindow.Call(w.hwnd, cmd)
	} else if iconic, _, _ := procIsIconic.Call(w.hwnd); iconic != 0 {
		procShowWindow.Call(w.hwnd, swRestore)
	} else {
		procShowWindow.Call(w.hwnd, swShow)
	}
	procSetForegroundWindow.Call(w.hwnd)
	if w.controller != 0 {
		comCall(w.controller, 12, 0) // MoveFocus(PROGRAMMATIC): the page has the keyboard
	}
}

// resize makes the web view fill the window's client area.
func (w *appWindow) resize() {
	if w.controller == 0 {
		return
	}
	var r winRect
	procGetClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&r)))
	if runtime.GOARCH == "arm64" { // a 16-byte struct travels in two registers there, not by reference
		lo := uintptr(uint32(r.Left)) | uintptr(uint32(r.Top))<<32
		hi := uintptr(uint32(r.Right)) | uintptr(uint32(r.Bottom))<<32
		comCall(w.controller, 6, lo, hi)
		return
	}
	comCall(w.controller, 6, uintptr(unsafe.Pointer(&r))) // put_Bounds (a RECT by reference on amd64)
}

// setIcons gives the window the app's icon: the tray's drawing at the title bar's and the task
// bar's sizes.
func (w *appWindow) setIcons() {
	big, _, _ := procGetSystemMetrics.Call(smCxIcon)
	for i, sz := range [2]int{int(big), w.t.size} {
		if sz < 16 {
			sz = 16
		}
		ic, err := trayIcon(sz, w.t.shown)
		if err != nil {
			continue
		}
		w.icons[i] = ic
		kind := uintptr(iconBig)
		if i == 1 {
			kind = iconSmall
		}
		procSendMessageW.Call(w.hwnd, wmSetIcon, kind, ic)
	}
}

// remember keeps the window's size and position for the next run.
func (w *appWindow) remember() {
	if !w.shown { // never on screen: its rectangle isn't the owner's choice
		return
	}
	var wp winPlacementStruct
	wp.Length = uint32(unsafe.Sizeof(wp))
	if r, _, _ := procGetWindowPlacement.Call(w.hwnd, uintptr(unsafe.Pointer(&wp))); r == 0 {
		return
	}
	p := windowPlacement{Left: int(wp.Normal.Left), Top: int(wp.Normal.Top),
		Width: int(wp.Normal.Right - wp.Normal.Left), Height: int(wp.Normal.Bottom - wp.Normal.Top),
		Maximized: wp.ShowCmd == swShowMaximized || wp.Flags&wpfRestoreToMaximized != 0}
	_ = savePlacement(w.t.h.cfg.Dir, p)
}

func appWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	var w *appWindow
	if t := trayActive; t != nil && t.win != nil && t.win.hwnd == hwnd {
		w = t.win
	}
	if w != nil {
		switch msg {
		case wmSize:
			if wp != sizeMinimized {
				w.resize()
			}
			return 0
		case wmDpiChanged: // moved to a screen with another scale: take the size Windows suggests
			r := (*winRect)(unsafe.Pointer(lp))
			procSetWindowPos.Call(hwnd, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top),
				swpNoZOrder|swpNoActivate)
			return 0
		case wmSetFocus:
			if w.controller != 0 {
				comCall(w.controller, 12, 0)
			}
			return 0
		case wmExitSizeMove:
			w.remember()
			return 0
		case wmSysCommand:
			// Minimize with "close when minimized" on hides the window, so it's only in the tray.
			// It is hidden as it is (not minimized), so Open shows it back as it was.
			if wp&0xFFF0 == scMinimize && w.t.h.closeWhenMinimized() {
				procShowWindow.Call(hwnd, swHide)
				return 0
			}
		case wmClose:
			// X, Alt+F4 and the task bar button's Close quit the application, after the shared check.
			w.t.quit(hwnd)
			return 0
		case wmDestroy:
			// Reached only by quitting (the tray's window ending, or a failed start).
			w.remember()
			w.dead = true
			if w.controller != 0 {
				comCall(w.controller, 24) // Close, so the browser process ends with the window
				comCall(w.controller, 2)  // Release the reference taken when it was made
				w.controller = 0
			}
			for _, ic := range w.icons {
				if ic != 0 {
					procDestroyIcon.Call(ic)
				}
			}
			w.t.win = nil
			return 0
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
}
