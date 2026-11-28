package hub

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The robot in the header counts every live claude process the hub started (R-N8PX):
// workers' runs and stewards' turns, and says what is about to start.
func TestActivityCountsLiveRuns(t *testing.T) {
	h, err := New(Config{Dir: t.TempDir(), Addr: "127.0.0.1:0", MaxWorkers: 2, Model: "fake", Claude: "claude-not-run"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	at := start.Add(3*time.Minute + 12*time.Second)

	h.mu.Lock()
	a := h.activity(at)
	h.mu.Unlock()
	if len(a.Running) != 0 || !a.Safe || a.Line != "Safe to restart: nothing is running" || a.Stop != "" {
		t.Fatalf("idle hub: %+v", a)
	}

	h.mu.Lock()
	h.st.Projects = append(h.st.Projects, &Project{ID: "P-1", Name: "notes"})
	h.st.Items = append(h.st.Items,
		&Item{ID: "W-AAAA", Project: "P-1", Title: "Add export", Status: StRunning},
		&Item{ID: "W-BBBB", Project: "P-1", Title: "Add import", Status: StReady},
		&Item{ID: "W-CCCC", Project: "P-1", Title: "Add search", Status: StReady})
	h.st.Runs = append(h.st.Runs,
		&Run{ID: "run-1", Worker: "amber-heron", Item: "W-AAAA", Project: "P-1", StartedAt: start.Format(time.RFC3339)},
		&Run{ID: "run-2", Worker: "steward-notes", Project: "P-1", StartedAt: start.Add(time.Minute).Format(time.RFC3339)},
		&Run{ID: "run-0", Worker: "old-wren", Item: "W-AAAA", Project: "P-1", StartedAt: start.Format(time.RFC3339), EndedAt: start.Format(time.RFC3339)})
	h.procs["run-1"] = &proc{item: "W-AAAA"}
	h.procs["run-2"] = &proc{} // a steward's turn holds no worker slot
	a = h.activity(at)
	h.mu.Unlock()

	if len(a.Running) != 2 || a.Safe || a.Line != "Not safe: 2 running" || a.Stop == "" {
		t.Fatalf("two live runs: %+v", a)
	}
	// Runs end with the hub however it ends (W-VGT9): the note no longer warns otherwise.
	if strings.Contains(a.Stop, "leaves runs going") || strings.Contains(a.Stop, "Task Manager") {
		t.Errorf("stop note still says runs can outlive the hub: %q", a.Stop)
	}
	w, s := a.Running[0], a.Running[1]
	if w.Kind != "worker" || w.Name != "amber-heron" || w.Item != "W-AAAA" || w.Title != "Add export" || w.For != "3m 12s" {
		t.Errorf("worker run: %+v", w)
	}
	if s.Kind != "steward" || s.Name != "steward-notes" || s.Project != "notes" || s.For != "2m 12s" {
		t.Errorf("steward run: %+v", s)
	}
	// One worker slot is free: one ready item is about to start, the other waits for a slot.
	if len(a.Soon) != 1 || !strings.Contains(a.Soon[0], "W-BBBB") || a.Queued != 1 {
		t.Errorf("about to start: %v, queued %d", a.Soon, a.Queued)
	}

	// Nothing running, but a ready item with a free slot: not safe, and it says why.
	h.mu.Lock()
	delete(h.procs, "run-1")
	delete(h.procs, "run-2")
	a = h.activity(at)
	h.mu.Unlock()
	if len(a.Running) != 0 || a.Safe || len(a.Soon) != 2 || !strings.Contains(a.Line, "2 about to start") {
		t.Errorf("about to start, nothing running: %+v", a)
	}

	// A queued steward turn is about to start too.
	h.mu.Lock()
	for _, it := range h.st.Items {
		it.Status = StDone
	}
	h.st.Stewards = append(h.st.Stewards, &Steward{Project: "P-1", Name: "steward-notes", State: "idle", Inbox: []string{"a note"}})
	a = h.activity(at)
	h.mu.Unlock()
	if a.Safe || len(a.Soon) != 1 || !strings.Contains(a.Soon[0], "steward of notes") {
		t.Errorf("queued steward turn: %+v", a)
	}

	// The page's poll carries it, and imgr status prints the same.
	h.mu.Lock()
	h.procs["run-1"] = &proc{item: "W-AAAA"}
	h.mu.Unlock()
	srv := httptest.NewServer(h.Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/ui/version")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Version  int64
		Activity Activity
	}
	err = json.NewDecoder(resp.Body).Decode(&got)
	resp.Body.Close()
	if err != nil || len(got.Activity.Running) != 1 || got.Activity.Running[0].Run != "run-1" {
		t.Errorf("/ui/version: %+v (%v)", got, err)
	}
	for _, page := range []string{"/", "/chat", "/digest", "/projects"} {
		resp, err := http.Get(srv.URL + page)
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		_, _ = io.Copy(&b, resp.Body)
		resp.Body.Close()
		if !strings.Contains(b.String(), `<span class="bot" id="bot">`) {
			t.Errorf("%s has no robot in its header", page)
		}
	}
	text := h.StatusText()
	for _, want := range []string{"Not safe: 1 running", "run-1: worker amber-heron on W-AAAA (Add export)", "1 about to start", "steward of notes", "Stopping the hub ends these runs"} {
		if !strings.Contains(text, want) {
			t.Errorf("imgr status lacks %q:\n%s", want, text)
		}
	}
}
