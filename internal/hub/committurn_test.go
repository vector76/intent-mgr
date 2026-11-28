package hub

import (
	"fmt"
	"strings"
	"testing"
)

// W-F5NW, R-BBA1: a work item's commit turn starts as soon as it is due, even with every
// worker slot taken, and takes no slot; every other run still waits for one.

// slotLaunch stands in for launch: the item is running and its run is live, a commit turn
// marked as launch marks it (a resume carrying the commit turn).
func slotLaunch(t *testing.T) {
	launch := launchRun
	launchRun = func(h *Hub, it *Item) error {
		commit := h.commitTurnReady(it)
		h.procs["run-"+it.ID] = &proc{item: it.ID, commitTurn: commit}
		h.st.Runs = append(h.st.Runs, &Run{ID: "run-" + it.ID, Worker: it.Worker, Item: it.ID, Project: it.Project, StartedAt: now()})
		if commit {
			it.CommitDue, it.CommitRun = false, "run-"+it.ID
		}
		if w := h.st.worker(it.Worker); w != nil {
			w.State = WRunning
		}
		it.Status, it.Pending = StRunning, ""
		return nil
	}
	t.Cleanup(func() { launchRun = launch })
}

func TestCommitTurnTakesNoSlot(t *testing.T) {
	slotLaunch(t)
	f := newCommitFixture(t)
	h := f.h
	it, w := f.item("proj", "a.txt")
	writeFile(t, f.root, "a.txt", "a changed\n")

	// The limit is full: two other items' runs are going. Ready behind it: a fresh start, a
	// review turn and a resume with the owner's reply.
	h.mu.Lock()
	h.cfg.MaxWorkers = 2
	for i := 0; i < 2; i++ {
		id := fmt.Sprintf("W-RUN%d", i)
		h.st.Items = append(h.st.Items, &Item{ID: id, Project: it.Project, Title: "going", Status: StRunning})
		h.procs[fmt.Sprintf("run-%d", i)] = &proc{item: id}
	}
	parked := func(id string) string {
		name := "parked-" + strings.ToLower(id)
		h.st.Workers = append(h.st.Workers, &Worker{Name: name, Item: id, SessionID: uuid(), State: WParked, Runs: 1})
		return name
	}
	h.st.Items = append(h.st.Items,
		&Item{ID: "W-FRSH", Project: it.Project, Title: "fresh", Status: StReady},
		&Item{ID: "W-REVW", Project: it.Project, Title: "review", Status: StReady, ReviewDue: true, Pending: ReviewTurn, Worker: parked("W-REVW")},
		&Item{ID: "W-RPLY", Project: it.Project, Title: "reply", Status: StReady, Pending: "The owner replied: go on.", Worker: parked("W-RPLY")})
	before := h.workerRuns()
	h.mu.Unlock()
	if before != 2 {
		t.Fatalf("%d runs hold slots, want 2", before)
	}
	waiting := []string{"W-FRSH", "W-REVW", "W-RPLY"}
	stillWaiting := func(when string) {
		t.Helper()
		for _, id := range waiting {
			if s := itemStatus(h, id); s != StReady {
				t.Errorf("%s: %s started beyond the limit (%s)", when, id, s)
			}
		}
	}

	// Check 1: the review turn's done queues the commit turn, and it starts at once.
	f.end(it, w, "done", "Reviewed: nothing to fix.")
	if !it.CommitDue {
		t.Fatalf("no commit turn due after the review's done: %s (%s)", it.Status, it.HoldReason)
	}
	if show, _ := h.ItemText(it.ID); !strings.Contains(show, "doesn't wait for a free worker slot") {
		t.Errorf("the item doesn't say its commit turn needs no slot:\n%s", show)
	}
	h.schedule()
	if s := itemStatus(h, it.ID); s != StRunning {
		t.Fatalf("with the limit full, the commit turn's item is %s, want running", s)
	}
	// Check 2: nothing else starts beyond the limit, then or on a later pass.
	stillWaiting("with the commit run going")
	h.schedule()
	stillWaiting("on the next pass")

	// Check 4: the commit run is among the live runs; the slots are as before.
	a := h.Activity()
	listed := false
	for _, r := range a.Running {
		listed = listed || r.Item == it.ID
	}
	if !listed || len(a.Running) != 3 {
		t.Errorf("live runs %+v; want 3, the commit run among them", a.Running)
	}
	if a.Queued != 3 || len(a.Soon) != 0 {
		t.Errorf("activity: queued %d, soon %v; want 3 queued, nothing soon", a.Queued, a.Soon)
	}
	h.mu.Lock()
	during := h.workerRuns()
	h.mu.Unlock()
	if during != before {
		t.Errorf("the commit run took a slot: %d held, want %d", during, before)
	}

	// Check 3: when the commit run ends, nothing is left counted, and nothing else started.
	h.mu.Lock()
	delete(h.procs, "run-"+it.ID)
	after := h.workerRuns()
	h.mu.Unlock()
	if after != before {
		t.Errorf("after the commit run, %d runs hold slots, want %d", after, before)
	}
	h.schedule()
	stillWaiting("after the commit run")

	// A slot frees: exactly one waiting item takes it.
	h.mu.Lock()
	delete(h.procs, "run-0")
	h.mu.Unlock()
	h.schedule()
	n := 0
	for _, id := range waiting {
		if itemStatus(h, id) == StRunning {
			n++
		}
	}
	if n != 1 {
		t.Errorf("one slot freed and %d waiting items started, want 1", n)
	}
}

// A commit turn due is listed as starting now, not queued, while the limit is full.
func TestCommitTurnSoonWithLimitFull(t *testing.T) {
	h := limitHub(t, t.TempDir())
	fill(h, t.TempDir(), 2, 1)
	h.mu.Lock()
	h.st.Workers = append(h.st.Workers, &Worker{Name: "amber-heron", Item: "W-CDUE", SessionID: uuid(), State: WParked, Runs: 2})
	h.st.Items = append(h.st.Items, &Item{ID: "W-CDUE", Project: "P-1", Title: "commit", Status: StReady,
		CommitDue: true, Pending: "commit now", Worker: "amber-heron"})
	h.mu.Unlock()
	a := h.Activity()
	if a.Queued != 1 || len(a.Soon) != 1 || !strings.Contains(a.Soon[0], "commit turn for W-CDUE") {
		t.Errorf("activity: queued %d, soon %v; want the fresh item queued and the commit turn soon", a.Queued, a.Soon)
	}
}
