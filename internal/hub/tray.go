package hub

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"time"

	"intent-mgr/internal/cli"
)

// Tray mode (R-53W3, I-JYAQ): `imgr tray` runs the same hub as `imgr serve`, but with an icon
// in the Windows notification area instead of a console. Its menu opens the UI signed in as
// the owner with a one-time key (signin.go, D-T2VB), says what is running and what waits for
// the owner, and quits the hub, warning first while runs are going. Hovering the icon says
// how many workers run and whether something waits for the owner, and a popup says when an
// item is held or parked or a question arrives. The hub's output and errors go to hub.log in
// its data folder. Tray mode prints no owner token: the owner works in the browser.
//
// What the tray shows is worked out here from the hub's state, the same on every platform;
// tray_windows.go draws it and tray_other.go says tray mode is only on Windows. The UI loop
// sits behind one per-platform function, runUI(h, stop): it shows the UI until the owner quits,
// then calls stop. Later the Windows window is added there, and other platforms need only
// their own files.

// trayLogName is the log tray mode writes in the hub's data folder.
const trayLogName = "hub.log"

// trayLogMax is the size past which the log is moved to hub.log.1 when the hub starts.
const trayLogMax = 5 << 20

// trayTipMax is the most a tray icon's hover text may hold (szTip is 128 UTF-16 units).
const trayTipMax = 127

// TrayMain is `imgr tray`: the hub in tray mode. It takes the options `imgr serve` takes.
func TrayMain(args []string) int {
	fs := flag.NewFlagSet("imgr tray", flag.ContinueOnError)
	port := fs.Int("port", 7420, "port on 127.0.0.1")
	maxw := fs.Int("max-workers", 2, "how many workers may run at once")
	model := fs.String("model", "sonnet", "default model for workers (must support auto mode)")
	timeout := fs.Duration("run-timeout", 60*time.Minute, "a run longer than this is ended and its item held")
	claude := fs.String("claude", envOr("IMGR_CLAUDE", "claude"), "the claude command")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: imgr tray [options]\n\nRun the hub in the Windows notification area, with no console (README: Tray mode).\n"+
			"Its output and errors go to "+filepath.Join(cli.DataDir(), trayLogName)+".\n\nOptions:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if !trayAvailable {
		fmt.Fprintln(os.Stderr, "imgr tray: tray mode is only on Windows; use imgr serve")
		return 1
	}
	dir := cli.DataDir()
	logPath := filepath.Join(dir, trayLogName)
	logf, err := openTrayLog(logPath)
	if err != nil {
		trayFatal("Intent Manager could not open its log file " + logPath + ":\n" + err.Error())
		return 1
	}
	defer logf.Close()
	// A console build started from a terminal leaves it; from here on nothing the hub starts
	// opens a console window (tray_windows.go).
	consoleNote := "imgr tray: the hub runs in the notification area now; its log is " + logPath
	if err := windowlessConsole(os.Stdout, consoleNote); err != nil {
		fmt.Fprintln(logf, time.Now().Format(time.RFC3339), "imgr tray: warning:", err)
	}
	os.Stdout, os.Stderr = logf, logf
	debug.SetCrashOutput(logf, debug.CrashOptions{}) // a crash's report goes to the log too
	logLine := func(format string, a ...any) {
		fmt.Fprintf(logf, "%s %s\n", time.Now().Format(time.RFC3339), fmt.Sprintf(format, a...))
	}
	fatal := func(msg string) int {
		logLine("imgr tray: %s", msg)
		trayFatal("Intent Manager could not start:\n" + msg + "\n\nThe log is " + logPath + ".")
		return 1
	}
	exe, err := os.Executable()
	if err != nil {
		return fatal(err.Error())
	}
	h, err := New(Config{Dir: dir, Addr: fmt.Sprintf("127.0.0.1:%d", *port), MaxWorkers: *maxw,
		Model: *model, Claude: *claude, Imgr: exe, RunTimeout: *timeout})
	if err != nil {
		return fatal(err.Error())
	}
	srv, err := h.Start()
	if err != nil {
		h.Stop()
		return fatal(err.Error() + " (is the hub already running?)")
	}
	info := cli.HubInfo{URL: h.URL(), PID: os.Getpid()}
	data, _ := json.MarshalIndent(info, "", " ")
	infoPath := filepath.Join(dir, "hub.json")
	if err := os.WriteFile(infoPath, data, 0o600); err != nil {
		_ = srv.Close()
		h.Stop()
		return fatal(err.Error())
	}
	// The owner's token is written nowhere, the log included (R-G1CD): the tray signs the
	// browser in with one-time keys.
	logLine("Intent Manager hub at %s (data in %s), in tray mode", h.URL(), dir)
	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		logLine("stopping: running workers will show as interrupted")
		_ = srv.Close()
		h.Stop()
		_ = os.Remove(infoPath)
		logLine("stopped")
	}
	if err := runUI(h, stop); err != nil {
		stop()
		return fatal("the tray icon: " + err.Error())
	}
	stop()
	return 0
}

// openTrayLog opens the log for appending, first moving one past trayLogMax to hub.log.1.
func openTrayLog(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if st, err := os.Stat(path); err == nil && st.Size() > trayLogMax {
		_ = os.Rename(path, path+".1")
	}
	return os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
}

// trayNeed is one thing waiting for the owner, as the tray shows it.
type trayNeed struct {
	Key   string // what it is, so the tray can tell a new one from one it has shown
	Item  string
	Title string
	What  string // "held: <reason>", "has a question: <text>", "waits for its acceptance checks to be approved"
	Popup bool   // the owner is told of it in a popup when it arrives (held, parked, a question)
}

// trayView is the hub's state as the tray shows it.
type trayView struct {
	Workers []ActiveRun // workers' runs going
	Others  int         // other runs going: a steward's turn, an audit
	Running []ActiveRun // every run going, for the quit warning
	Needs   []trayNeed  // what waits for the owner
	Layers  trayLayers  // the icon's three layers' colors (trayicon.go)
}

// trayView reads what the tray shows.
func (h *Hub) trayView() trayView {
	h.mu.Lock()
	defer h.mu.Unlock()
	var v trayView
	a := h.activity(time.Now())
	v.Running = a.Running
	for _, r := range a.Running {
		if r.Kind == "worker" {
			v.Workers = append(v.Workers, r)
		} else {
			v.Others++
		}
	}
	v.Needs = h.trayNeeds()
	v.Layers = trayLayersFor(h.trayState(a, v.Needs))
	return v
}

// trayNeeds lists what waits for the owner, as the tray shows it. Its Popup marks are the one
// place that says what brings a popup: the notifier announces those, and the top layer is red
// while any of them waits (Hub.trayState). Callers hold h.mu.
func (h *Hub) trayNeeds() []trayNeed {
	var needs []trayNeed
	asked := map[string]bool{}
	for _, q := range h.st.Questions {
		it := h.st.item(q.Item)
		if !q.Open() || it == nil || it.Ended() {
			continue
		}
		asked[it.ID] = true
		text := q.Text
		if q.Restated != "" {
			text = q.Restated
		}
		needs = append(needs, trayNeed{Key: "question:" + q.ID, Item: it.ID, Title: it.Title,
			What: "has a question (" + q.ID + "): " + oneLine(text, 160), Popup: true})
	}
	for _, it := range h.st.Items {
		switch {
		case it.Status == StHeld:
			needs = append(needs, trayNeed{Key: "held:" + it.ID, Item: it.ID, Title: it.Title,
				What: "is held: " + oneLine(it.HoldReason, 160), Popup: true})
		case it.Status == StParked && !asked[it.ID]:
			needs = append(needs, trayNeed{Key: "parked:" + it.ID, Item: it.ID, Title: it.Title,
				What: "is parked: a question waits for you", Popup: true})
		case it.Status == StProposed:
			needs = append(needs, trayNeed{Key: "proposed:" + it.ID, Item: it.ID, Title: it.Title,
				What: "waits for its acceptance checks to be approved"})
		}
	}
	sort.SliceStable(needs, func(i, j int) bool { return needs[i].Item < needs[j].Item })
	return needs
}

// trayState reads what the icon's layers show, from a (the hub's activity now), needs (what
// waits for the owner, as trayNeeds lists it) and the inbox's sections as Inbox & work draws
// them. Callers hold h.mu.
func (h *Hub) trayState(a Activity, needs []trayNeed) trayState {
	var s trayState
	for _, r := range a.Running {
		if r.Kind == "steward" {
			s.Steward = true
		} else {
			s.Agents = true
		}
	}
	// Ready items (and queued global audits) the stop or the throttle holds back would start
	// now otherwise; with no run going, the bottom layer says so.
	s.HeldBack = a.Stopped > 0 || a.Throttled > 0
	p := &page{}
	for _, c := range h.deadlocks() {
		p.Deadlocks = append(p.Deadlocks, h.cycleText(c))
	}
	h.fillInbox(p)
	// Red is exactly what brings a popup, so the two can't drift apart (R-53W3, I-PAP8).
	for _, n := range needs {
		if n.Popup {
			s.InboxPopup = true
		}
	}
	s.InboxWaiting = len(p.Questions) > 0 || len(p.Held) > 0 || len(p.Proposed) > 0 || len(p.Digest) > 0 ||
		p.BlockedCount > 0 || len(p.Uncommitted) > 0
	return s
}

// trayTip is the icon's hover text: how many workers run, and on which items, and whether
// something waits for the owner. It fits the tray's limit, dropping the item list if need be.
func trayTip(v trayView) string {
	var run string
	switch n := len(v.Workers); n {
	case 0:
		run = "no workers running"
	case 1:
		run = "1 worker running"
	default:
		run = fmt.Sprintf("%d workers running", n)
	}
	var items []string
	for _, w := range v.Workers {
		items = append(items, w.Item)
	}
	other := ""
	if v.Others > 0 {
		other = fmt.Sprintf(", %d other run(s)", v.Others)
	}
	wait := "Nothing waits for you."
	if n := len(v.Needs); n == 1 {
		wait = "1 thing waits for you."
	} else if n > 1 {
		wait = fmt.Sprintf("%d things wait for you.", n)
	}
	head := "Intent Manager: " + run
	tip := head
	if len(items) > 0 {
		tip += " (" + strings.Join(items, ", ") + ")"
	}
	tip += other + ". " + wait
	if len([]rune(tip)) > trayTipMax {
		tip = head + other + ". " + wait
	}
	if r := []rune(tip); len(r) > trayTipMax {
		tip = string(r[:trayTipMax])
	}
	return tip
}

// trayPopup is a popup about new things waiting for the owner: one popup however many
// arrived together. Clicking it opens path: the item's page for one item, Inbox & work for
// several.
type trayPopup struct {
	Title, Body, Path string
}

// trayPopupFor makes the popup for needs (the new ones, in order); ok is false for none.
func trayPopupFor(needs []trayNeed) (p trayPopup, ok bool) {
	if len(needs) == 0 {
		return p, false
	}
	items := map[string]bool{}
	for _, n := range needs {
		items[n.Item] = true
	}
	if len(items) == 1 {
		n := needs[0]
		p.Title = clip(n.Item+" needs you: "+n.Title, 63)
		var lines []string
		for _, x := range needs {
			lines = append(lines, x.Item+" "+x.What)
		}
		p.Body = clip(strings.Join(lines, "\n"), 255)
		p.Path = "/items/" + n.Item
		return p, true
	}
	p.Title = fmt.Sprintf("%d work items need you", len(items))
	var lines []string
	for i, n := range needs {
		if i == 3 {
			lines = append(lines, fmt.Sprintf("and %d more", len(needs)-3))
			break
		}
		lines = append(lines, n.Item+" "+oneLine(n.What, 60))
	}
	p.Body = clip(strings.Join(lines, "\n"), 255)
	p.Path = "/"
	return p, true
}

// clip cuts s to at most max runes.
func clip(s string, max int) string {
	if r := []rune(s); len(r) > max {
		return string(r[:max-3]) + "..."
	}
	return s
}

// trayStatusText is what the tray's Status item shows: what `imgr status` says, and what
// waits for the owner.
func trayStatusText(status string, v trayView) string {
	var b strings.Builder
	b.WriteString(status)
	if len(v.Needs) == 0 {
		b.WriteString("\n\nNothing waits for you.")
	} else {
		fmt.Fprintf(&b, "\n\nWaiting for you (%d):\n", len(v.Needs))
		for _, n := range v.Needs {
			fmt.Fprintf(&b, "  %s (%s) %s\n", n.Item, oneLine(n.Title, 60), n.What)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// trayQuitWarning is what the tray asks before it quits while runs are going, from what
// `imgr status` knows; "" when nothing runs, so it quits without asking.
func trayQuitWarning(v trayView) string {
	if len(v.Running) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d run(s) are going:\n", len(v.Running))
	for _, r := range v.Running {
		b.WriteString("  " + runLine(r) + "\n")
	}
	b.WriteString("\n" + stopNote + "\n\nQuit Intent Manager anyway?")
	return b.String()
}

// confirmQuit is the one quit check, shared by every way the owner quits (the tray's Quit, and
// later the app window's X; R-TKJG). With nothing running it says yes without asking. While
// runs are going it passes the warning to ask, which shows the platform's dialog and says
// whether the owner chose to quit anyway. Windows ending the session doesn't come here: it
// quits without asking.
func (h *Hub) confirmQuit(ask func(warning string) bool) bool {
	w := trayQuitWarning(h.trayView())
	return w == "" || ask(w)
}

// trayNotifier decides when to show a popup: it remembers what it has seen waiting, gathers
// what is new, and shows it once nothing more has arrived for a poll, or after trayPopupWait
// at most, so several at once become one popup. What it sees on its first look is already
// there when the hub starts, and isn't announced (the hover text says it).
type trayNotifier struct {
	seen    map[string]bool
	pending []trayNeed
	since   time.Time // when the oldest pending one arrived
	started bool
}

// trayPopupWait is the longest a new arrival waits for others to join its popup.
const trayPopupWait = 6 * time.Second

// observe takes the current needs; it returns a popup when one is due.
func (n *trayNotifier) observe(needs []trayNeed, at time.Time) (trayPopup, bool) {
	now := map[string]bool{}
	var fresh []trayNeed
	for _, x := range needs {
		now[x.Key] = true
		if !n.seen[x.Key] && x.Popup {
			fresh = append(fresh, x)
		}
	}
	n.seen = now
	if !n.started {
		n.started = true
		return trayPopup{}, false
	}
	// Pending ones no longer waiting (answered before the popup came) are dropped.
	kept := n.pending[:0]
	for _, x := range n.pending {
		if now[x.Key] {
			kept = append(kept, x)
		}
	}
	n.pending = kept
	if len(n.pending) == 0 && len(fresh) > 0 {
		n.since = at
	}
	n.pending = append(n.pending, fresh...)
	if len(n.pending) == 0 || (len(fresh) > 0 && at.Sub(n.since) < trayPopupWait) {
		return trayPopup{}, false
	}
	p, ok := trayPopupFor(n.pending)
	n.pending = nil
	return p, ok
}
