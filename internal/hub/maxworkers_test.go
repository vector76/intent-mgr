package hub

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// The limit on worker runs at once is a setting the owner changes while the hub runs
// (R-Y3DA, W-5DAC). It only gates runs starting: raising it starts waiting items at once,
// lowering it stops nothing already going.

// limitHub is a hub that isn't serving: the scheduler is called by hand, and starting a run
// stands in for claude: the item is running and holds a worker slot.
func limitHub(t *testing.T, dir string) *Hub {
	launch := launchRun
	launchRun = func(h *Hub, it *Item) error {
		it.Status = StRunning
		h.procs["run-"+it.ID] = &proc{item: it.ID}
		return nil
	}
	t.Cleanup(func() { launchRun = launch })
	h, err := New(Config{Dir: dir, Addr: "127.0.0.1:0", MaxWorkers: 2, Model: "fake", Claude: "claude-not-run-" + t.Name()})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// fill gives the hub n live worker runs and k ready items; it returns the ready items' IDs.
func fill(h *Hub, root string, n, k int) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.st.Projects = append(h.st.Projects, &Project{ID: "P-1", Name: "notes", Path: root})
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("W-RUN%d", i)
		h.st.Items = append(h.st.Items, &Item{ID: id, Project: "P-1", Title: "going", Status: StRunning})
		h.procs[fmt.Sprintf("run-%d", i)] = &proc{item: id}
	}
	var ready []string
	for i := 0; i < k; i++ {
		id := fmt.Sprintf("W-RDY%d", i)
		h.st.Items = append(h.st.Items, &Item{ID: id, Project: "P-1", Title: "waiting", Status: StReady})
		ready = append(ready, id)
	}
	return ready
}

// tried counts the given items the scheduler started.
func tried(h *Hub, ids []string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, id := range ids {
		if h.st.item(id).Status != StReady {
			n++
		}
	}
	return n
}

func woken(h *Hub) bool {
	select {
	case <-h.wake:
		return true
	default:
		return false
	}
}

func TestMaxWorkersRaiseStartsWaiting(t *testing.T) {
	h := limitHub(t, t.TempDir())
	ready := fill(h, t.TempDir(), 2, 5)
	h.schedule()
	if n := tried(h, ready); n != 0 {
		t.Fatalf("both slots are taken, yet %d items were started", n)
	}
	woken(h)
	out, err := h.changeSettings("", "", "", "", "", "5")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "worker runs at once: 5 (set with imgr settings; 'default' goes back to 2)") {
		t.Errorf("settings don't show the new limit:\n%s", out)
	}
	if !woken(h) {
		t.Fatal("raising the limit didn't wake the scheduler")
	}
	h.schedule()
	if n := tried(h, ready); n != 3 {
		t.Errorf("with 2 going and a limit of 5, %d items were started, want 3", n)
	}
}

func TestMaxWorkersLowerStopsNothing(t *testing.T) {
	h := limitHub(t, t.TempDir())
	h.mu.Lock()
	h.cfg.MaxWorkers = 4
	h.mu.Unlock()
	ready := fill(h, t.TempDir(), 3, 2)
	if _, err := h.changeSettings("", "", "", "", "", "1"); err != nil {
		t.Fatal(err)
	}
	h.schedule()
	h.mu.Lock()
	going := h.workerRuns()
	a := h.activity(time.Now())
	h.mu.Unlock()
	if going != 3 {
		t.Errorf("lowering the limit stopped runs: %d of 3 going", going)
	}
	if n := tried(h, ready); n != 0 {
		t.Errorf("3 going over a limit of 1, yet %d items were started", n)
	}
	if len(a.Soon) != 0 || a.Queued != 2 {
		t.Errorf("activity doesn't follow the new limit: soon %v, queued %d", a.Soon, a.Queued)
	}
	// Down to 1 going: still not under the limit.
	h.mu.Lock()
	delete(h.procs, "run-0")
	delete(h.procs, "run-1")
	h.mu.Unlock()
	h.schedule()
	if n := tried(h, ready); n != 0 {
		t.Errorf("1 going at a limit of 1, yet %d items were started", n)
	}
	h.mu.Lock()
	delete(h.procs, "run-2")
	h.mu.Unlock()
	h.schedule()
	if n := tried(h, ready); n != 1 {
		t.Errorf("nothing going at a limit of 1: %d items were started, want 1", n)
	}
}

func TestMaxWorkersRefusedAndDefault(t *testing.T) {
	dir := t.TempDir()
	h := limitHub(t, dir)
	if _, err := h.changeSettings("", "", "", "", "", "3"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"0", "-1", "2.5", "two", "1e3"} {
		_, err := h.changeSettings("", "", "", "", "", bad)
		if err == nil || !strings.Contains(err.Error(), "whole number of 1 or more") {
			t.Errorf("%q: want a plain refusal, got %v", bad, err)
		}
	}
	h.mu.Lock()
	got := h.maxWorkers()
	h.mu.Unlock()
	if got != 3 {
		t.Errorf("a refused value changed the limit to %d", got)
	}
	// It survives a restart, which keeps the owner's choice over imgr serve's.
	h.Stop()
	h = limitHub(t, dir)
	h.mu.Lock()
	got = h.maxWorkers()
	h.mu.Unlock()
	if got != 3 {
		t.Errorf("after a restart the limit is %d, want 3", got)
	}
	out, err := h.changeSettings("", "", "", "", "", "default")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "worker runs at once: 2 (the one imgr serve was given)") {
		t.Errorf("'default' didn't go back to imgr serve's limit:\n%s", out)
	}
	h.Stop()
}

// The settings page shows the limit and the owner's API changes it, refusing a bad value.
func TestMaxWorkersOnSettingsPage(t *testing.T) {
	th := newTestHub(t, "done")
	if body := th.quotaPage("/projects"); !strings.Contains(body, `name="max_workers" placeholder="2"`) ||
		!strings.Contains(body, `Worker runs at once, a whole number of 1 or more (now 2; "default" goes back to 2)`) {
		t.Fatalf("the settings page doesn't show the limit")
	}
	if code, text := th.call("POST", "/v1/settings", map[string]any{"max_workers": "0"}, ""); code != 400 || !strings.Contains(text, "whole number of 1 or more") {
		t.Errorf("a limit of 0: %d %s", code, text)
	}
	if out := th.must("POST", "/v1/settings", map[string]any{"max_workers": "4"}); !strings.Contains(out, "worker runs at once: 4") {
		t.Errorf("setting 4: %s", out)
	}
	if body := th.quotaPage("/projects"); !strings.Contains(body, `name="max_workers" placeholder="4"`) {
		t.Errorf("the settings page doesn't show the new limit")
	}
}
