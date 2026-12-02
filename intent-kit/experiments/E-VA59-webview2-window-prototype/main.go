//go:build windows

// Prototype for E-VA59: a pure-Go (no cgo, standard library only) WebView2 window on a running
// hub's UI. Throwaway code; nothing in cmd/ or internal/ uses it.
//
//	go build -o e-webview2.exe .
//	e-webview2.exe -url http://127.0.0.1:7420/ -auto
//
// -auto drives the window itself: it posts the same message a click on X produces
// (WM_SYSCOMMAND/SC_CLOSE) and one for minimize, and reports what happened to the log.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	ole32    = syscall.NewLazyDLL("ole32.dll")

	pRegisterClassExW = user32.NewProc("RegisterClassExW")
	pCreateWindowExW  = user32.NewProc("CreateWindowExW")
	pDefWindowProcW   = user32.NewProc("DefWindowProcW")
	pGetMessageW      = user32.NewProc("GetMessageW")
	pTranslateMessage = user32.NewProc("TranslateMessage")
	pDispatchMessageW = user32.NewProc("DispatchMessageW")
	pPostMessageW     = user32.NewProc("PostMessageW")
	pPostQuitMessage  = user32.NewProc("PostQuitMessage")
	pDestroyWindow    = user32.NewProc("DestroyWindow")
	pShowWindow       = user32.NewProc("ShowWindow")
	pIsWindowVisible  = user32.NewProc("IsWindowVisible")
	pGetClientRect    = user32.NewProc("GetClientRect")
	pMessageBoxW      = user32.NewProc("MessageBoxW")
	pLoadCursorW      = user32.NewProc("LoadCursorW")
	pSetDPIAware      = user32.NewProc("SetProcessDPIAware")
	pGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	pCoInitializeEx   = ole32.NewProc("CoInitializeEx")
)

const (
	wmDestroy, wmSize, wmClose, wmSysCommand = 0x2, 0x5, 0x10, 0x112
	scClose, scMinimize                      = 0xF060, 0xF020
	swHide, swRestore                        = 0, 9
	sizeMinimized                            = 1
	wsOverlappedWindow                       = 0x00CF0000
	cwUseDefault                             = 0x80000000
)

type wndClassEx struct {
	Size, Style                        uint32
	WndProc                            uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background uintptr
	MenuName, ClassName                *uint16
	IconSm                             uintptr
}
type winMsg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
	Private uint32
}
type rect struct{ Left, Top, Right, Bottom int32 }

func utf16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
func wp16(s string) uintptr  { return uintptr(unsafe.Pointer(utf16(s))) }

// ---- a COM object made in Go: a pointer to a vtable, the shape every COM caller expects.

type comObj struct{ vtbl *[4]uintptr }

var (
	keep     []*comObj // the callbacks' objects, kept reachable for as long as COM may call them
	handlers = map[uintptr]func(a, b uintptr) uintptr{}
	vtbl     [4]uintptr
)

func init() {
	// QueryInterface answers "yes, I am that" for any interface, AddRef/Release are no-ops
	// (the objects live as long as the process), and Invoke goes to the Go function
	// registered for this object.
	vtbl[0] = syscall.NewCallback(func(this, iid, out uintptr) uintptr { *(*uintptr)(unsafe.Pointer(out)) = this; return 0 })
	vtbl[1] = syscall.NewCallback(func(this uintptr) uintptr { return 1 })
	vtbl[2] = syscall.NewCallback(func(this uintptr) uintptr { return 1 })
	vtbl[3] = syscall.NewCallback(func(this, a, b uintptr) uintptr { return handlers[this](a, b) })
}

func newHandler(f func(a, b uintptr) uintptr) uintptr {
	o := &comObj{vtbl: &vtbl}
	keep = append(keep, o)
	p := uintptr(unsafe.Pointer(o))
	handlers[p] = f
	return p
}

// call invokes method number i of the COM object p.
func call(p uintptr, i int, args ...uintptr) uintptr {
	vt := *(*uintptr)(unsafe.Pointer(p))
	fn := *(*uintptr)(unsafe.Pointer(vt + uintptr(i)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{p}, args...)...)
	return r
}

func str(p uintptr) string {
	if p == 0 {
		return ""
	}
	var u []uint16
	for ; *(*uint16)(unsafe.Pointer(p)) != 0; p += 2 {
		u = append(u, *(*uint16)(unsafe.Pointer(p)))
	}
	return syscall.UTF16ToString(u)
}

// ---- the program

var (
	hwnd       uintptr
	controller uintptr
	webview    uintptr
	logf       *os.File
	auto       bool
	minToTray  bool
	closes     int
)

func logv(format string, a ...any) {
	line := time.Now().Format("15:04:05.000") + "  " + fmt.Sprintf(format, a...) + "\n"
	fmt.Print(line)
	if logf != nil {
		logf.WriteString(line)
	}
}

func resize() {
	if controller == 0 {
		return
	}
	var r rect
	pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	call(controller, 6, uintptr(unsafe.Pointer(&r))) // ICoreWebView2Controller::put_Bounds (a RECT is passed by reference on amd64)
}

func wndProc(h, msg, wp, lp uintptr) uintptr {
	switch msg {
	case wmClose:
		// A click on X (and Alt+F4, and the task bar's Close) arrives here. Not calling
		// DefWindowProc keeps the window open: that is how "keep running" is answered.
		closes++
		logv("WM_CLOSE caught (#%d) before the window closed", closes)
		keepRunning := false
		if auto {
			keepRunning = closes == 1 // the automatic run says "keep running" once, then "quit anyway"
			logv("auto answer: keepRunning=%v", keepRunning)
		} else {
			// MB_YESNO|MB_ICONWARNING|MB_TOPMOST|MB_SETFOREGROUND
			r, _, _ := pMessageBoxW.Call(h, wp16("Runs are going. Quit anyway and end them?\n\nYes: quit and end the runs\nNo: keep running"),
				wp16("Intent Manager"), 0x4|0x30|0x40000|0x10000)
			keepRunning = r != 6
		}
		if keepRunning {
			return 0
		}
		pDestroyWindow.Call(h)
		return 0
	case wmSize:
		if wp == sizeMinimized {
			if minToTray {
				pShowWindow.Call(h, swHide) // a hidden top-level window has no task bar button
			}
			v, _, _ := pIsWindowVisible.Call(h)
			logv("minimized, close-when-minimized=%v: IsWindowVisible=%d (0: no task bar button)", minToTray, v)
		} else {
			resize()
		}
		return 0
	case wmDestroy:
		if controller != 0 {
			call(controller, 24) // ICoreWebView2Controller::Close, so the browser process shuts down with the window
		}
		logv("WM_DESTROY: window gone, leaving the message loop")
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(h, msg, wp, lp)
	return r
}

// runtimeDLL finds the Evergreen runtime's own loader library.
func runtimeDLL() (string, error) {
	var found []string
	for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles")} {
		m, _ := filepath.Glob(filepath.Join(base, "Microsoft", "EdgeWebView", "Application", "*", "EBWebView", "x64", "EmbeddedBrowserWebView.dll"))
		found = append(found, m...)
	}
	if len(found) == 0 {
		return "", fmt.Errorf("the WebView2 runtime isn't installed")
	}
	sort.Strings(found)
	return found[len(found)-1], nil
}

func main() {
	url := flag.String("url", "http://127.0.0.1:7420/", "the hub's UI")
	data := flag.String("data", filepath.Join(os.TempDir(), "e-webview2-data"), "WebView2 user data folder")
	logPath := flag.String("log", "", "log file")
	flag.BoolVar(&auto, "auto", false, "drive minimize and X by itself")
	flag.BoolVar(&minToTray, "min-to-tray", true, "hide a minimized window")
	cookie := flag.String("cookie", "imgr_owner=PROTOTYPE-NOT-A-REAL-TOKEN", "name=value to set before navigating (HttpOnly)")
	flag.Parse()
	if *logPath != "" {
		logf, _ = os.Create(*logPath)
	}
	runtime.LockOSThread()     // the window, its message loop and WebView2 (a single-threaded apartment) share this thread
	pCoInitializeEx.Call(0, 2) // COINIT_APARTMENTTHREADED
	pSetDPIAware.Call()

	dll, err := runtimeDLL()
	if err != nil {
		logv("%v", err)
		os.Exit(1)
	}
	logv("runtime loader: %s", dll)
	lib := syscall.NewLazyDLL(dll)
	create := lib.NewProc("CreateWebViewEnvironmentWithOptionsInternal")
	if err := create.Find(); err != nil {
		logv("loader export missing: %v", err)
		os.Exit(1)
	}

	inst, _, _ := pGetModuleHandleW.Call(0)
	class := utf16("E-WebView2")
	cursor, _, _ := pLoadCursorW.Call(0, 32512)
	wc := wndClassEx{WndProc: syscall.NewCallback(wndProc), Instance: inst, ClassName: class, Cursor: cursor, Background: 6}
	wc.Size = uint32(unsafe.Sizeof(wc))
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	hwnd, _, _ = pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(class)), wp16("Intent Manager (prototype)"),
		wsOverlappedWindow|0x10000000, cwUseDefault, cwUseDefault, 1200, 800, 0, 0, inst, 0)
	logv("window created: hwnd=%#x", hwnd)

	onController := newHandler(func(hr, ctl uintptr) uintptr {
		if hr != 0 {
			logv("CreateCoreWebView2Controller failed: %#x", hr)
			return 0
		}
		controller = ctl
		call(ctl, 1) // AddRef: we keep it
		var wv uintptr
		call(ctl, 25, uintptr(unsafe.Pointer(&wv))) // get_CoreWebView2
		webview = wv
		call(ctl, 4, 1) // put_IsVisible
		resize()
		// Set the cookie through the DevTools protocol (Network.setCookie accepts HttpOnly), then go to the hub.
		name, val := *cookie, ""
		for i := range name {
			if name[i] == '=' {
				name, val = name[:i], name[i+1:]
				break
			}
		}
		params := fmt.Sprintf(`{"name":%q,"value":%q,"url":%q,"httpOnly":true,"sameSite":"Strict"}`, name, val, *url)
		set := newHandler(func(hr, res uintptr) uintptr {
			logv("Network.setCookie -> hr=%#x %s", hr, str(res))
			get := newHandler(func(hr, res uintptr) uintptr {
				logv("Network.getCookies -> %s", str(res))
				call(webview, 5, wp16(*url)) // Navigate
				return 0
			})
			call(webview, 36, wp16("Network.getCookies"), wp16(fmt.Sprintf(`{"urls":[%q]}`, *url)), get)
			return 0
		})
		call(webview, 36, wp16("Network.enable"), wp16("{}"), newHandler(func(a, b uintptr) uintptr {
			call(webview, 36, wp16("Network.setCookie"), wp16(params), set)
			return 0
		}))
		// Report when the page has loaded, and what it says its title is.
		var tok int64
		call(webview, 15, newHandler(func(sender, args uintptr) uintptr {
			var src uintptr
			call(webview, 4, uintptr(unsafe.Pointer(&src))) // get_Source
			logv("NavigationCompleted: %s", str(src))
			js := `JSON.stringify({title: document.title, sse: typeof EventSource, ua: navigator.userAgent})`
			call(webview, 29, wp16(js), newHandler(func(hr, res uintptr) uintptr {
				logv("page: %s", str(res))
				if auto {
					go autoDrive()
				}
				return 0
			}))
			return 0
		}), uintptr(unsafe.Pointer(&tok)))
		return 0
	})
	onEnv := newHandler(func(hr, env uintptr) uintptr {
		if hr != 0 {
			logv("environment failed: %#x", hr)
			return 0
		}
		var ver uintptr
		call(env, 5, uintptr(unsafe.Pointer(&ver))) // get_BrowserVersionString
		logv("environment ready, WebView2 %s", str(ver))
		call(env, 3, hwnd, onController) // CreateCoreWebView2Controller
		return 0
	})
	// CreateWebViewEnvironmentWithOptionsInternal(checkRunning, runtimeType=installed, userDataDir, options, handler)
	r, _, _ := create.Call(1, 0, wp16(*data), 0, onEnv)
	logv("CreateWebViewEnvironmentWithOptionsInternal -> %#x", r)

	var m winMsg
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	logv("exit")
}

// autoDrive stands in for the owner: minimize, restore, click X (kept running), click X again (quit).
func autoDrive() {
	time.Sleep(2 * time.Second)
	logv("auto: minimize")
	pPostMessageW.Call(hwnd, wmSysCommand, scMinimize, 0)
	time.Sleep(time.Second)
	logv("auto: restore (as a tray click would)")
	pShowWindow.Call(hwnd, swRestore)
	time.Sleep(time.Second)
	logv("auto: click X (SC_CLOSE)")
	pPostMessageW.Call(hwnd, wmSysCommand, scClose, 0)
	time.Sleep(time.Second)
	v, _, _ := pIsWindowVisible.Call(hwnd)
	logv("auto: after the first X the window is still visible=%d", v)
	logv("auto: click X again")
	pPostMessageW.Call(hwnd, wmSysCommand, scClose, 0)
}
