//go:build windows

package hub

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// The tray on Windows, in plain Win32 through syscall, so the hub keeps no outside
// dependency: a hidden window that owns the notification-area icon, its menu, its hover text
// and its popups (balloon notifications, which Windows 10 and 11 show as toasts). See
// tray.go for what it shows.
//
// No console windows (R-53W3): in tray mode the hub holds a console that has no window. Every
// program it starts (claude for workers and the steward, git, the guard, and whatever a run
// starts) is a console program that inherits its parent's console, so each shares that one
// and none opens a window. The tray build (-H=windowsgui, README) starts with no console at
// all; a console build started from a terminal leaves the terminal's.

const trayAvailable = true

var (
	user32                       = syscall.NewLazyDLL("user32.dll")
	shell32                      = syscall.NewLazyDLL("shell32.dll")
	gdi32                        = syscall.NewLazyDLL("gdi32.dll")
	procGetConsoleWindow         = kernel32.NewProc("GetConsoleWindow")
	procFreeConsole              = kernel32.NewProc("FreeConsole")
	procAttachConsole            = kernel32.NewProc("AttachConsole")
	procGetModuleHandleW         = kernel32.NewProc("GetModuleHandleW")
	procShellNotifyIconW         = shell32.NewProc("Shell_NotifyIconW")
	procRegisterClassExW         = user32.NewProc("RegisterClassExW")
	procCreateWindowExW          = user32.NewProc("CreateWindowExW")
	procDestroyWindow            = user32.NewProc("DestroyWindow")
	procDefWindowProcW           = user32.NewProc("DefWindowProcW")
	procGetMessageW              = user32.NewProc("GetMessageW")
	procTranslateMessage         = user32.NewProc("TranslateMessage")
	procDispatchMessageW         = user32.NewProc("DispatchMessageW")
	procPostMessageW             = user32.NewProc("PostMessageW")
	procPostQuitMessage          = user32.NewProc("PostQuitMessage")
	procRegisterWindowMessageW   = user32.NewProc("RegisterWindowMessageW")
	procCreatePopupMenu          = user32.NewProc("CreatePopupMenu")
	procAppendMenuW              = user32.NewProc("AppendMenuW")
	procTrackPopupMenu           = user32.NewProc("TrackPopupMenu")
	procDestroyMenu              = user32.NewProc("DestroyMenu")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procGetCursorPos             = user32.NewProc("GetCursorPos")
	procMessageBoxW              = user32.NewProc("MessageBoxW")
	procGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
	procSetProcessDPIAware       = user32.NewProc("SetProcessDPIAware")
	procCreateIconIndirect       = user32.NewProc("CreateIconIndirect")
	procDestroyIcon              = user32.NewProc("DestroyIcon")
	procCreateDIBSection         = gdi32.NewProc("CreateDIBSection")
	procCreateBitmap             = gdi32.NewProc("CreateBitmap")
	procDeleteObject             = gdi32.NewProc("DeleteObject")
	procSetProcessDpiAwarenessCt = user32.NewProc("SetProcessDpiAwarenessContext")
)

const (
	nimAdd, nimModify, nimDelete, nimSetVersion = 0, 1, 2, 4
	nifMessage, nifIcon, nifTip, nifInfo        = 0x1, 0x2, 0x4, 0x10
	nifShowTip                                  = 0x80
	niifInfo, niifWarning                       = 0x1, 0x2
	notifyIconVersion4                          = 4
	ninSelect, ninKeySelect                     = 0x400, 0x401
	ninBalloonUserClick                         = 0x405
	wmNull, wmDestroy, wmClose                  = 0x0000, 0x0002, 0x0010
	wmQueryEndSession, wmEndSession             = 0x0011, 0x0016
	wmContextMenu                               = 0x007B
	wmApp                                       = 0x8000
	wmTrayCallback                              = wmApp + 1 // the icon's mouse and popup events
	wmTrayUpdate                                = wmApp + 2 // the poller has a new hover text or popup
	wmTrayQuit                                  = wmApp + 3 // quit without asking (a signal)
	mfString, mfSeparator                       = 0x0, 0x800
	tpmRightButton, tpmReturnCmd                = 0x2, 0x100
	mbOK, mbYesNo                               = 0x0, 0x4
	mbIconError, mbIconWarning, mbIconInfo      = 0x10, 0x30, 0x40
	mbDefButton2, mbTopmost, mbSetForeground    = 0x100, 0x40000, 0x10000
	idYes                                       = 6
	smCxSmIcon                                  = 49
	createNoWindow                              = 0x08000000
)

// The tray menu's items.
const (
	menuOpen = 1 + iota
	menuOpenBrowser
	menuStatus
	menuQuit
)

type notifyIconData struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32 // also uTimeout
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         [16]byte
	HBalloonIcon     uintptr
}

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

type bitmapInfoHeader struct {
	Size                         uint32
	Width, Height                int32
	Planes, BitCount             uint16
	Compression, SizeImage       uint32
	XPelsPerMeter, YPelsPerMeter int32
	ClrUsed, ClrImportant        uint32
}

type iconInfo struct {
	FIcon              int32
	XHotspot, YHotspot uint32
	HbmMask, HbmColor  uintptr
}

func utf16(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		p, _ = syscall.UTF16PtrFromString("?")
	}
	return p
}

// copyUTF16 fills dst with s, cut to fit and always ending in a zero.
func copyUTF16(dst []uint16, s string) {
	u, _ := syscall.UTF16FromString(s)
	if len(u) > len(dst) {
		u = u[:len(dst)]
		u[len(u)-1] = 0
	}
	copy(dst, u)
	for i := len(u); i < len(dst); i++ {
		dst[i] = 0
	}
}

func messageBox(hwnd uintptr, body, caption string, flags uint32) int {
	r, _, _ := procMessageBoxW.Call(hwnd, uintptr(unsafe.Pointer(utf16(body))), uintptr(unsafe.Pointer(utf16(caption))),
		uintptr(flags|mbTopmost|mbSetForeground))
	return int(r)
}

// trayFatal reports an error that ends tray mode in a popup, since there is no console.
func trayFatal(msg string) { messageBox(0, msg, "Intent Manager", mbOK|mbIconError) }

// windowlessConsole gives the process a console with no window, which everything it starts
// shares. A process with a console of its own (a console build started from a terminal)
// first says so on it, then leaves it. The new console is made by starting cmd.exe with
// CREATE_NO_WINDOW and attaching to its console, which stays once cmd has gone, as long as
// this process is attached.
func windowlessConsole(out io.Writer, note string) error {
	if h, _, _ := procGetConsoleWindow.Call(); h != 0 {
		fmt.Fprintln(out, note)
		procFreeConsole.Call()
	}
	cmd := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), "/d", "/q", "/k")
	in, err := cmd.StdinPipe() // cmd waits on it until it is closed
	if err != nil {
		return fmt.Errorf("making a console with no window: %v", err)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("making a console with no window: %v; programs the hub starts may open console windows", err)
	}
	defer func() { in.Close(); _ = cmd.Wait() }()
	var lastErr error
	for i := 0; i < 500; i++ { // cmd's console is there once it has started
		r, _, err := procAttachConsole.Call(uintptr(cmd.Process.Pid))
		if r != 0 {
			return nil
		}
		lastErr = err
		time.Sleep(10 * time.Millisecond)
	}
	return fmt.Errorf("attaching to a console with no window: %v; programs the hub starts may open console windows", lastErr)
}

// trayIcon makes an icon handle from the drawing (trayicon.go) at the tray's size.
func trayIcon(size int, layers trayLayers) (uintptr, error) {
	img := trayIconImage(size, layers)
	bi := bitmapInfoHeader{Width: int32(size), Height: -int32(size), Planes: 1, BitCount: 32}
	bi.Size = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	color, _, err := procCreateDIBSection.Call(0, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if color == 0 || bits == nil {
		return 0, fmt.Errorf("drawing the icon: %v", err)
	}
	defer procDeleteObject.Call(color)
	px := unsafe.Slice((*byte)(bits), size*size*4)
	for i := 0; i < size*size; i++ { // RGBA to the bitmap's BGRA
		px[4*i], px[4*i+1], px[4*i+2], px[4*i+3] = img.Pix[4*i+2], img.Pix[4*i+1], img.Pix[4*i], img.Pix[4*i+3]
	}
	// The mask is all zeros (the color's alpha decides what shows); CreateBitmap with no bits
	// would leave it undefined. Each row of a 1-bit bitmap is padded to 16 bits.
	maskBits := make([]byte, (size+15)/16*2*size)
	mask, _, err := procCreateBitmap.Call(uintptr(size), uintptr(size), 1, 1, uintptr(unsafe.Pointer(&maskBits[0])))
	if mask == 0 {
		return 0, fmt.Errorf("drawing the icon's mask: %v", err)
	}
	defer procDeleteObject.Call(mask)
	ii := iconInfo{FIcon: 1, HbmMask: mask, HbmColor: color}
	h, _, err := procCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	if h == 0 {
		return 0, fmt.Errorf("making the icon: %v", err)
	}
	return h, nil
}

// trayUI is the running tray. The window's procedure runs on the tray's own locked thread;
// the poller hands it what to show through pending, under mu.
type trayUI struct {
	h         *Hub
	stop      func()
	hwnd      uintptr
	icon      uintptr
	size      int        // the icon's size in pixels
	shown     trayLayers // the layers icon is drawn with
	created   uint32     // TaskbarCreated: Explorer restarted, so the icon is added again
	mu        sync.Mutex
	tip       string
	layers    trayLayers // the layers the poller last read
	popup     *trayPopup
	popupPath string // what clicking the last popup opens
	ended     bool

	win        *appWindow // the app window, when there is one (webview2_windows.go)
	quitAsking bool       // the quit warning is showing (the tray's thread only)
	noticeOpen int32      // a dialog about the window falling back to the browser is showing
}

var trayActive *trayUI // the window procedure's tray; there is one per process

func (t *trayUI) nid(flags uint32) *notifyIconData {
	n := &notifyIconData{HWnd: t.hwnd, UID: 1, UFlags: flags, UCallbackMessage: wmTrayCallback, HIcon: t.icon}
	n.CbSize = uint32(unsafe.Sizeof(*n))
	return n
}

func (t *trayUI) addIcon() error {
	n := t.nid(nifMessage | nifIcon | nifTip | nifShowTip)
	t.mu.Lock()
	copyUTF16(n.SzTip[:], t.tip)
	t.mu.Unlock()
	if r, _, err := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(n))); r == 0 {
		return fmt.Errorf("adding the icon to the notification area: %v", err)
	}
	n.UVersion = notifyIconVersion4
	procShellNotifyIconW.Call(nimSetVersion, uintptr(unsafe.Pointer(n)))
	return nil
}

// apply shows what the poller left: the hover text, the icon's layers when they changed, and a
// popup if one is due.
func (t *trayUI) apply() {
	t.mu.Lock()
	tip, p, layers := t.tip, t.popup, t.layers
	t.popup = nil
	t.mu.Unlock()
	var old uintptr
	if layers != t.shown {
		if icon, err := trayIcon(t.size, layers); err != nil {
			fmt.Fprintln(os.Stderr, time.Now().Format(time.RFC3339), "imgr tray: redrawing the icon:", err)
		} else {
			old, t.icon, t.shown = t.icon, icon, layers
		}
	}
	n := t.nid(nifTip | nifShowTip | nifIcon)
	copyUTF16(n.SzTip[:], tip)
	if p != nil {
		n.UFlags |= nifInfo
		copyUTF16(n.SzInfoTitle[:], p.Title)
		copyUTF16(n.SzInfo[:], p.Body)
		n.DwInfoFlags = niifInfo
		t.popupPath = p.Path
	}
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(n)))
	if old != 0 { // the notification area has the new one now
		procDestroyIcon.Call(old)
	}
}

// open opens path in the owner's default browser, signed in as the owner with a fresh one-time
// key (D-T2VB). rundll32 is a windowed program, so no console flashes.
func (t *trayUI) open(path string) {
	u := t.h.signInURL(path)
	cmd := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "rundll32.exe"), "url.dll,FileProtocolHandler", u)
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, time.Now().Format(time.RFC3339), "imgr tray: opening the browser:", err)
		return
	}
	go func() { _ = cmd.Wait() }()
}

func (t *trayUI) menu() {
	m, _, _ := procCreatePopupMenu.Call()
	if m == 0 {
		return
	}
	defer procDestroyMenu.Call(m)
	procAppendMenuW.Call(m, mfString, menuOpen, uintptr(unsafe.Pointer(utf16("Open Intent Manager"))))
	procAppendMenuW.Call(m, mfString, menuOpenBrowser, uintptr(unsafe.Pointer(utf16("Open in browser"))))
	procAppendMenuW.Call(m, mfString, menuStatus, uintptr(unsafe.Pointer(utf16("Status"))))
	procAppendMenuW.Call(m, mfSeparator, 0, 0)
	procAppendMenuW.Call(m, mfString, menuQuit, uintptr(unsafe.Pointer(utf16("Quit"))))
	var pt struct{ X, Y int32 }
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(t.hwnd) // so the menu closes when the owner clicks elsewhere
	cmd, _, _ := procTrackPopupMenu.Call(m, tpmRightButton|tpmReturnCmd, uintptr(pt.X), uintptr(pt.Y), 0, t.hwnd, 0)
	procPostMessageW.Call(t.hwnd, wmNull, 0, 0)
	switch cmd {
	case menuOpen:
		t.openApp("")
	case menuOpenBrowser:
		t.open("/")
	case menuStatus:
		text := trayStatusText(t.h.StatusText(), t.h.trayView())
		go messageBox(0, text, "Intent Manager status", mbOK|mbIconInfo)
	case menuQuit:
		t.quit(t.hwnd)
	}
}

// quit is the quit check every way of quitting shares (the tray's Quit, the app window's X,
// Alt+F4 and Close on its task bar button): with runs going it asks in a Windows dialog over
// parent, and keeps running unless the owner chooses to quit anyway. It then ends the tray's
// window, which closes the app window and stops the hub.
func (t *trayUI) quit(parent uintptr) {
	if t.quitAsking { // the warning is already up (the tray's dialog doesn't block the window)
		return
	}
	t.quitAsking = true
	defer func() { t.quitAsking = false }()
	if !t.h.confirmQuit(func(w string) bool {
		return messageBox(parent, w, "Quit Intent Manager", mbYesNo|mbIconWarning|mbDefButton2) == idYes
	}) {
		return
	}
	procDestroyWindow.Call(t.hwnd)
}

func trayWndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	t := trayActive
	if t == nil {
		r, _, _ := procDefWindowProcW.Call(hwnd, msg, wparam, lparam)
		return r
	}
	switch {
	case msg == wmTrayCallback:
		switch lparam & 0xffff { // NOTIFYICON_VERSION_4: the event is the low word
		case ninSelect, ninKeySelect: // the icon's click opens the window; its menu is the right button's
			t.openApp("")
		case wmContextMenu:
			t.menu()
		case ninBalloonUserClick:
			if t.popupPath != "" {
				t.openApp(t.popupPath)
			}
		}
		return 0
	case msg == wmTrayUpdate:
		t.apply()
		return 0
	case msg == wmTrayQuit:
		procDestroyWindow.Call(hwnd)
		return 0
	case msg == uintptr(t.created) && t.created != 0:
		_ = t.addIcon()
		return 0
	case msg == wmQueryEndSession:
		return 1
	case msg == wmEndSession:
		if wparam != 0 { // Windows is ending the session: stop the hub cleanly before it ends us
			t.end()
		}
		return 0
	case msg == wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case msg == wmDestroy:
		if t.win != nil {
			t.win.destroy()
		}
		t.end()
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wparam, lparam)
	return r
}

// end removes the icon and stops the hub, once.
func (t *trayUI) end() {
	t.mu.Lock()
	done := t.ended
	t.ended = true
	t.mu.Unlock()
	if done {
		return
	}
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(t.nid(0))))
	t.stop()
}

// runUI shows the tray until the owner quits (or Windows ends the session), then stops the
// hub with stop. The tray's Open shows the UI in the app window (webview2_windows.go), or in
// the owner's browser if the window can't be had; "Open in browser" always uses the browser.
func runUI(h *Hub, stop func()) error {
	// The window, its icon and its messages belong to one OS thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	procCoInitializeEx.Call(0, 2) // COINIT_APARTMENTTHREADED: WebView2's apartment is this thread
	if procSetProcessDpiAwarenessCt.Find() == nil {
		// Per-monitor aware (v2, -4) so the window and its page are sharp on every screen; where
		// that isn't there, system aware (-2).
		if r, _, _ := procSetProcessDpiAwarenessCt.Call(^uintptr(3)); r == 0 {
			procSetProcessDpiAwarenessCt.Call(^uintptr(1))
		}
	} else {
		procSetProcessDPIAware.Call()
	}
	size, _, _ := procGetSystemMetrics.Call(smCxSmIcon) // the tray's icon size at this DPI
	if size < 16 {
		size = 16
	}
	v := h.trayView()
	icon, err := trayIcon(int(size), v.Layers)
	if err != nil {
		return err
	}
	t := &trayUI{h: h, stop: stop, icon: icon, size: int(size), shown: v.Layers, layers: v.Layers, tip: trayTip(v)}
	defer func() { procDestroyIcon.Call(t.icon) }()
	trayActive = t
	defer func() { trayActive = nil }()
	inst, _, _ := procGetModuleHandleW.Call(0)
	class := utf16("IntentManagerTray")
	wc := wndClassEx{WndProc: syscall.NewCallback(trayWndProc), Instance: inst, ClassName: class}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return fmt.Errorf("registering the tray's window: %v", err)
	}
	// A plain window that is never shown (not a message-only one, which wouldn't hear that
	// Explorer restarted).
	hwnd, _, err := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(utf16("Intent Manager"))),
		0, 0, 0, 0, 0, 0, 0, inst, 0)
	if hwnd == 0 {
		return fmt.Errorf("creating the tray's window: %v", err)
	}
	t.hwnd = hwnd
	created, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(utf16("TaskbarCreated"))))
	t.created = uint32(created)
	if err := t.addIcon(); err != nil {
		procDestroyWindow.Call(hwnd)
		return err
	}

	quit := make(chan struct{})
	defer close(quit)
	go t.poll(quit)
	sig := make(chan os.Signal, 1) // a console event or SIGTERM quits without asking
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)
	go func() {
		select {
		case <-sig:
			procPostMessageW.Call(hwnd, wmTrayQuit, 0, 0)
		case <-quit:
		}
	}()

	var m winMsg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	t.end()
	return nil
}

// trayPoll is how often the tray reads the hub's state for its icon, hover text and popups.
const trayPoll = 2 * time.Second

// poll reads the hub's state every trayPoll and hands the window what changed.
func (t *trayUI) poll(quit <-chan struct{}) {
	var n trayNotifier
	tick := time.NewTicker(trayPoll)
	defer tick.Stop()
	last := ""
	t.mu.Lock()
	lastLayers := t.layers
	t.mu.Unlock()
	for {
		v := t.h.trayView()
		tip := trayTip(v)
		p, due := n.observe(v.Needs, time.Now())
		if tip != last || v.Layers != lastLayers || due {
			last, lastLayers = tip, v.Layers
			t.mu.Lock()
			t.tip, t.layers = tip, v.Layers
			if due {
				t.popup = &p
			}
			t.mu.Unlock()
			procPostMessageW.Call(t.hwnd, wmTrayUpdate, 0, 0)
		}
		select {
		case <-quit:
			return
		case <-tick.C:
		}
	}
}
