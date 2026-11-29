package hub

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// The stop toggle (R-99RZ, W-TANK): while it is on, no new run starts but the stewards' turns;
// runs going are left to finish; turning it off lets what waits start; it survives a restart.

func stopNow(t *testing.T, h *Hub, sw string) string {
	t.Helper()
	out, err := h.SetStopped(sw)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Checks 3 and 5: every kind of item run waits while stopped, and says so; turned off, they start.
func TestStopHoldsEveryKindThenLetsThemStart(t *testing.T) {
	h := limitHub(t, t.TempDir())
	h.cfg.MaxWorkers = 6
	readyKinds(h, t.TempDir()) // a fresh start, a review turn, a commit task, a commit turn, an answer's resume
	h.mu.Lock()
	h.st.Items = append(h.st.Items, &Item{ID: "W-AUDT", Project: "P-1", Title: "waiting", Status: StReady, AuditDue: true})
	h.mu.Unlock()
	ids := []string{"W-FRSH", "W-REVW", "W-CTSK", "W-CDUE", "W-ANSW", "W-AUDT"}
	if out := stopNow(t, h, "on"); !strings.HasPrefix(out, "The stop is now on: no new run starts but the steward's turns") {
		t.Errorf("turning it on said: %s", out)
	}
	woken(h)
	h.schedule()
	if n := tried(h, ids); n != 0 {
		t.Fatalf("%d items started while the hub is stopped", n)
	}
	for _, id := range ids {
		show, _ := h.ItemText(id)
		if !strings.Contains(show, "Waiting to start: the hub is stopped. It starts on its own once you turn the stop off") {
			t.Errorf("%s doesn't say it waits because the hub is stopped:\n%s", id, show)
		}
	}
	// The stop is the owner's own doing, not something to address item by item: the inbox
	// doesn't list what it holds back (R-R7KW), the work list does.
	if inbox := h.InboxText(); strings.Contains(inbox, "W-FRSH") || strings.Contains(inbox, "the hub is stopped") {
		t.Errorf("inbox:\n%s", inbox)
	}
	mustHave(t, "imgr items", h.ItemsText(""), "waits to start: the hub is stopped")
	if a := h.Activity(); a.Stopped != len(ids) || len(a.Soon) != 0 || !a.Safe {
		t.Errorf("activity while stopped: stopped %d, soon %v, safe %v", a.Stopped, a.Soon, a.Safe)
	}
	if out := stopNow(t, h, "off"); !strings.HasPrefix(out, "The stop is now off") {
		t.Errorf("turning it off said: %s", out)
	}
	if !woken(h) {
		t.Error("turning the stop off didn't wake the scheduler")
	}
	h.schedule()
	h.schedule()
	if n := tried(h, ids); n != len(ids) {
		t.Errorf("once the stop is off, %d of %d items started", n, len(ids))
	}
	if show, _ := h.ItemText("W-FRSH"); strings.Contains(show, "hub is stopped") {
		t.Errorf("still says stopped:\n%s", show)
	}
}

// Check 5: turned off, waiting items start within the limit on runs at once.
func TestStopOffKeepsTheLimit(t *testing.T) {
	h := limitHub(t, t.TempDir())
	ready := fill(h, t.TempDir(), 1, 4)
	stopNow(t, h, "on")
	h.schedule()
	if n := tried(h, ready); n != 0 {
		t.Fatalf("%d started while stopped", n)
	}
	stopNow(t, h, "off")
	h.schedule()
	if n := tried(h, ready); n != 1 {
		t.Errorf("with one of two slots taken, %d started once the stop was off", n)
	}
}

// Check 2: turning the stop on leaves a run going alone.
func TestStopLeavesRunningRunsAlone(t *testing.T) {
	h := limitHub(t, t.TempDir())
	h.mu.Lock()
	h.st.Items = append(h.st.Items, &Item{ID: "W-RUN1", Status: StRunning, Worker: "amber-heron"})
	pr := &proc{cmd: exec.Command("claude-not-run"), item: "W-RUN1"}
	h.procs["run-x"] = pr
	h.mu.Unlock()
	if out := stopNow(t, h, "on"); !strings.Contains(out, "1 run is still going and is left to finish.") {
		t.Errorf("it doesn't say a run is still going: %s", out)
	}
	h.schedule()
	h.mu.Lock()
	it, still, runs := h.st.item("W-RUN1"), h.procs["run-x"] == pr, h.workerRuns()
	v := h.stopView()
	h.mu.Unlock()
	if it.Status != StRunning || !still || pr.stopped || runs != 1 {
		t.Errorf("the running run was touched: %s, still there %v, stopped %v", it.Status, still, pr.stopped)
	}
	notKilled := false
	pr.once.Do(func() { notKilled = true })
	if !notKilled {
		t.Error("the running run was killed")
	}
	if !v.On || v.Running != 1 || !strings.Contains(v.Title, "The hub is stopped: 1 run is still going") {
		t.Errorf("the toggle while a run goes: %+v", v)
	}
}

// Checks 6 and 7: the stop is kept across a restart, and so is its being off.
func TestStopSurvivesARestart(t *testing.T) {
	dir := t.TempDir()
	h := limitHub(t, dir)
	stopNow(t, h, "on")
	h2 := limitHub(t, dir)
	ready := fill(h2, t.TempDir(), 0, 1)
	h2.schedule()
	if !h2.stopped() || tried(h2, ready) != 0 {
		t.Fatalf("after a restart while stopped: stopped %v, started %d", h2.stopped(), tried(h2, ready))
	}
	if v := h2.stopView(); !v.On || v.Next != "off" {
		t.Errorf("the toggle after a restart: %+v", v)
	}
	stopNow(t, h2, "off")
	h3 := limitHub(t, dir)
	if h3.stopped() {
		t.Error("a hub ended while not stopped came back up stopped")
	}
	if _, err := h3.SetStopped("maybe"); err == nil {
		t.Error("accepted a state that isn't on or off")
	}
	if out := stopNow(t, h3, ""); out != "The stop is off: new runs start as usual." {
		t.Errorf("showing it: %s", out)
	}
}

// A global audit asked for while stopped waits, queued, and starts once the stop is off.
func TestStopGlobalAuditWaits(t *testing.T) {
	h := limitHub(t, t.TempDir())
	root := makeProject(t, true)
	h.mu.Lock()
	h.st.Projects = append(h.st.Projects, &Project{ID: "P-1", Name: "notes", Path: root})
	h.mu.Unlock()
	stopNow(t, h, "on")
	out, err := h.StartAudit("notes")
	if err != nil || !strings.Contains(out, "waits to start: the hub is stopped") {
		t.Fatalf("audit while stopped: %v %s", err, out)
	}
	h.schedule()
	h.mu.Lock()
	a := h.globalAuditOf("P-1")
	state := a.State
	h.mu.Unlock()
	if state != AuQueued {
		t.Fatalf("the audit is %s while stopped", state)
	}
	if a := h.Activity(); a.Stopped != 1 {
		t.Errorf("activity counts %d waiting", a.Stopped)
	}
	stopNow(t, h, "off")
	h.schedule()
	h.mu.Lock()
	state = a.State
	h.mu.Unlock()
	if state == AuQueued { // claude isn't run here: the attempt fails, but it was made
		t.Errorf("the queued audit wasn't started once the stop was off")
	}
}

func (th *testHub) versionStop() StopView {
	resp, err := http.Get(th.URL() + "/ui/version")
	if err != nil {
		th.t.Fatal(err)
	}
	defer resp.Body.Close()
	var v struct{ Stop StopView }
	json.NewDecoder(resp.Body).Decode(&v)
	return v.Stop
}

// stopIcon is the header's toggle as a page renders it.
func stopIcon(t *testing.T, page string) string {
	i := strings.Index(page, `id="stop-form"`)
	if i < 0 {
		t.Fatalf("the page has no stop toggle")
	}
	end := strings.Index(page[i:], "</form>")
	return page[i : i+end]
}

// Checks 1, 3, 4, 5 and 8 through the hub as it serves: the toggle on every page, an approved
// item that waits, the steward still answering, the API's command, and the poll's state.
func TestStopThroughTheHub(t *testing.T) {
	th := newTestHub(t, "noreport")
	for _, p := range []string{"/", "/projects", "/digest", "/storage"} {
		icon := stopIcon(t, th.quotaPage(p))
		if strings.Contains(icon, `class="stop on"`) || !strings.Contains(icon, `title="Stop starting new runs; runs going now finish."`) ||
			!strings.Contains(icon, `name="stop" value="on"`) {
			t.Errorf("%s: the toggle while off: %s", p, icon)
		}
	}
	loc := th.uiForm("/ui/stop", url.Values{"back": {"/projects"}, "stop": {"on"}})
	if strings.Contains(loc, "err=") || !strings.HasPrefix(loc, "/projects?") {
		t.Fatalf("turning it on from the page: %s", loc)
	}
	icon := stopIcon(t, th.quotaPage("/"))
	if !strings.Contains(icon, `class="stop on"`) || !strings.Contains(icon, `name="stop" value="off"`) ||
		!strings.Contains(icon, `title="Stop holding runs back; waiting runs start again. The hub is stopped: No run is going, so the hub is safe to restart.`) {
		t.Errorf("the toggle while on: %s", icon)
	}
	root := makeProject(t, true)
	id := th.addItem(root)
	time.Sleep(300 * time.Millisecond) // several scheduler passes
	if it := th.item(id); it.Status != StReady || len(th.messages("start")) != 0 {
		t.Fatalf("an approved item started while stopped: %s", it.Status)
	}
	if inbox, list := splitHome(th.quotaPage("/")); strings.Contains(inbox, id) || strings.Contains(inbox, "Blocked or waiting") ||
		!strings.Contains(inbox, "Nothing waits for you.") || !strings.Contains(list, `title="It waits because the hub is stopped">hub stopped</span>`) {
		t.Errorf("the home page lists the item in the inbox, or the work list doesn't say it waits because the hub is stopped:\n%s", inbox)
	}
	if page := th.quotaPage("/items/" + id); !strings.Contains(page, "It waits because the hub is stopped.") {
		t.Errorf("the item's page doesn't say it waits because the hub is stopped")
	}
	// check 4: the steward still answers
	m := strings.Fields(th.must("POST", "/v1/chat", map[string]any{"project": "notes", "text": "I want an export."}))[0]
	if r := th.waitReply(m); r == "" {
		t.Errorf("the steward didn't answer while stopped")
	}
	// check 8: the command, and the poll the header follows
	if out := th.must("POST", "/v1/stop", map[string]any{}); !strings.HasPrefix(out, "The stop is on:") || !strings.Contains(out, "1 waits to start.") {
		t.Errorf("showing it: %s", out)
	}
	if v := th.versionStop(); !v.On || v.Next != "off" || v.Waiting != 1 {
		t.Errorf("the poll while on: %+v", v)
	}
	if code, _ := th.call("POST", "/v1/stop", map[string]any{"state": []string{"on", "off"}}, ""); code != 400 {
		t.Errorf("two words: %d", code)
	}
	if out := th.must("POST", "/v1/stop", map[string]any{"state": []string{"off"}}); !strings.HasPrefix(out, "The stop is now off") {
		t.Errorf("turning it off: %s", out)
	}
	if v := th.versionStop(); v.On || v.Next != "on" || !strings.HasPrefix(v.Title, "Stop starting new runs") {
		t.Errorf("the poll once off: %+v", v)
	}
	th.waitStatus(id, StHeld) // it ran: noreport holds it after its run
}
