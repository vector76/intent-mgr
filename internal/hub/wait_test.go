package hub

import (
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// waitHub is a hub with one project and the given items, each with its own worker named
// after it ("w-" + the item's last four characters), without starting any runs.
func waitHub(t *testing.T, items ...string) *Hub {
	t.Helper()
	dir := t.TempDir()
	h, err := New(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	h.st.Projects = []*Project{{ID: "P-1", Name: "p", Path: dir}}
	for _, id := range items {
		w := "w-" + strings.ToLower(id[2:])
		h.st.Items = append(h.st.Items, &Item{ID: id, Project: "P-1", Title: "item " + id, Status: StRunning, Worker: w})
		h.st.Workers = append(h.st.Workers, &Worker{Name: w, Item: id, State: WRunning, SessionID: "s-" + w, Runs: 1})
	}
	return h
}

// expectReserve is what a worker does before changing files: add them to its estimate
// (expect.go), then reserve them.
func (h *Hub) expectReserve(worker string, paths []string, reason string) (string, error) {
	if out, err := h.Expect(worker, paths); err != nil {
		return out, err
	}
	return h.Reserve(worker, paths, reason)
}

func (h *Hub) testRunEnds(t *testing.T, item string) *Run {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	it := h.st.item(item)
	r := &Run{ID: h.st.next("run"), Item: item, Worker: it.Worker}
	h.st.Runs = append(h.st.Runs, r)
	if !h.settleWaiting(r, it, h.st.worker(it.Worker)) {
		t.Fatalf("%s had no waits to settle", item)
	}
	return r
}

// ok(t)(call()) fails the test if the call returns an error, and gives its text.
func ok(t *testing.T) func(string, error) string {
	return func(s string, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
}

func TestWaitBlocksThenUnblocksOnRelease(t *testing.T) {
	h := waitHub(t, "W-AAAA", "W-BBBB")
	ok(t)(h.expectReserve("w-aaaa", []string{"a.go"}, "mine"))
	out := ok(t)(h.Wait("w-bbbb", []string{"a.go", "free.go"}, ""))
	if !strings.Contains(out, "held by w-aaaa") || !strings.Contains(out, "free.go: free, so it is reserved") || !strings.Contains(out, "End your turn") {
		t.Errorf("wait said: %s", out)
	}
	r := h.testRunEnds(t, "W-BBBB")
	it := h.st.item("W-BBBB")
	if it.Status != StBlocked || r.Outcome != "blocked" || h.st.worker("w-bbbb").State != WBlocked {
		t.Fatalf("not blocked: item %s, run %s", it.Status, r.Outcome)
	}
	h.mu.Lock()
	line := h.waitSummary(it)
	show := h.waitText(it)
	h.mu.Unlock()
	for _, want := range []string{"a.go", "w-aaaa", "W-AAAA", "running"} {
		if !strings.Contains(line, want) || !strings.Contains(show, want) {
			t.Errorf("views don't name %q:\n%s\n%s", want, line, show)
		}
	}

	// A file nobody else wants is released: nothing changes.
	ok(t)(h.Unreserve("w-bbbb", []string{"free.go"}))
	h.mu.Lock()
	h.wakeWaiters()
	h.mu.Unlock()
	if it.Status != StBlocked {
		t.Fatalf("unblocked too early: %s", it.Status)
	}

	// The holder releases it: the waiter gets it and resumes.
	ok(t)(h.Unreserve("w-aaaa", []string{"a.go"}))
	h.mu.Lock()
	h.wakeWaiters()
	h.mu.Unlock()
	if it.Status != StReady || !strings.Contains(it.Pending, "a.go") || len(it.Waits) != 0 {
		t.Fatalf("not resumed: %s %q %v", it.Status, it.Pending, it.Waits)
	}
	if !h.holds("a.go", "w-bbbb") {
		t.Error("the released file wasn't reserved for the waiter")
	}
}

func TestWaitUnblocksWhenHolderEnds(t *testing.T) {
	h := waitHub(t, "W-AAAA", "W-BBBB")
	ok(t)(h.expectReserve("w-aaaa", []string{"a.go"}, ""))
	ok(t)(h.Wait("w-bbbb", []string{"a.go"}, ""))
	h.testRunEnds(t, "W-BBBB")
	h.mu.Lock()
	h.endItem(h.st.item("W-AAAA"), StDone)
	h.wakeWaiters()
	h.mu.Unlock()
	if it := h.st.item("W-BBBB"); it.Status != StReady {
		t.Fatalf("still %s", it.Status)
	}
}

func TestWaitReleasedDuringRunResumes(t *testing.T) {
	h := waitHub(t, "W-AAAA", "W-BBBB")
	ok(t)(h.expectReserve("w-aaaa", []string{"a.go"}, ""))
	ok(t)(h.Wait("w-bbbb", []string{"a.go"}, ""))
	ok(t)(h.Unreserve("w-aaaa", []string{"a.go"}))
	r := h.testRunEnds(t, "W-BBBB")
	if it := h.st.item("W-BBBB"); it.Status != StReady || r.Outcome != "waited" {
		t.Fatalf("item %s, run %s", it.Status, r.Outcome)
	}
}

func TestWaitOnHeldHolderNeedsOwner(t *testing.T) {
	h := waitHub(t, "W-AAAA", "W-BBBB")
	ok(t)(h.expectReserve("w-aaaa", []string{"a.go"}, ""))
	ok(t)(h.Wait("w-bbbb", []string{"a.go"}, ""))
	h.testRunEnds(t, "W-BBBB")
	for _, c := range []struct{ status, worker, want string }{
		{StHeld, WHeld, "W-AAAA, which is held for you"},
		{StParked, WParked, "parked on a question for you"},
		{StHeld, WInterrupted, "interrupted"},
	} {
		h.st.item("W-AAAA").Status, h.st.worker("w-aaaa").State = c.status, c.worker
		h.mu.Lock()
		show, inbox := h.waitText(h.st.item("W-BBBB")), h.waitInboxText()
		h.mu.Unlock()
		if !strings.Contains(show, c.want) || !strings.Contains(inbox, "W-BBBB") || !strings.Contains(inbox, c.want) {
			t.Errorf("%s/%s: want %q in\n%s\ninbox:\n%s", c.status, c.worker, c.want, show, inbox)
		}
	}
	h.st.item("W-AAAA").Status, h.st.worker("w-aaaa").State = StRunning, WRunning
	h.mu.Lock()
	inbox := h.waitInboxText()
	h.mu.Unlock()
	if inbox != "" {
		t.Errorf("a running holder needs nothing from the owner: %s", inbox)
	}
}

func TestTwoItemDeadlock(t *testing.T) {
	h := waitHub(t, "W-AAAA", "W-BBBB", "W-CCCC")
	ok(t)(h.expectReserve("w-aaaa", []string{"a.go"}, ""))
	ok(t)(h.expectReserve("w-bbbb", []string{"b.go"}, ""))
	ok(t)(h.Wait("w-aaaa", []string{"b.go"}, ""))
	out := ok(t)(h.Wait("w-bbbb", []string{"a.go"}, ""))
	if !strings.Contains(out, "deadlock") {
		t.Errorf("the second waiter isn't told of the deadlock: %s", out)
	}
	h.testRunEnds(t, "W-AAAA")
	h.testRunEnds(t, "W-BBBB")
	h.mu.Lock()
	cycles := h.deadlocks()
	inbox, items := h.waitInboxText(), h.deadlocksText()
	h.mu.Unlock()
	if len(cycles) != 1 || strings.Join(cycles[0], ",") != "W-AAAA,W-BBBB" {
		t.Fatalf("cycles: %v", cycles)
	}
	want := "W-AAAA waits for W-BBBB (b.go), which waits for W-AAAA (a.go)"
	if !strings.Contains(inbox, want) || !strings.Contains(items, want) {
		t.Errorf("cycle not named:\ninbox: %s\nitems: %s", inbox, items)
	}
	for _, id := range []string{"W-AAAA", "W-BBBB"} {
		h.mu.Lock()
		s := h.waitSummary(h.st.item(id))
		h.mu.Unlock()
		if !strings.Contains(s, "DEADLOCK") {
			t.Errorf("%s: %s", id, s)
		}
	}
	// The hub breaks nothing: both stay blocked, both keep their files.
	if h.st.item("W-AAAA").Status != StBlocked || h.st.item("W-BBBB").Status != StBlocked ||
		!h.holds("a.go", "w-aaaa") || !h.holds("b.go", "w-bbbb") {
		t.Error("the hub changed something in the deadlock")
	}
	// The "Inbox & work" page names the cycle too.
	rec := httptest.NewRecorder()
	h.uiPage("home")(rec, httptest.NewRequest("GET", "/", nil))
	if body := rec.Body.String(); !strings.Contains(body, "Deadlock") || !strings.Contains(body, want) {
		t.Errorf("the inbox page doesn't name the deadlock")
	}
	// The owner releases one worker's files: the other goes on.
	ok(t)(h.ReleaseWorker("w-aaaa"))
	h.mu.Lock()
	h.wakeWaiters()
	h.mu.Unlock()
	if h.st.item("W-BBBB").Status != StReady || h.st.item("W-AAAA").Status != StBlocked {
		t.Errorf("after release: %s, %s", h.st.item("W-AAAA").Status, h.st.item("W-BBBB").Status)
	}
}

func TestWaitForOwnOrFreeFile(t *testing.T) {
	h := waitHub(t, "W-AAAA")
	ok(t)(h.expectReserve("w-aaaa", []string{"a.go"}, ""))
	out := ok(t)(h.Wait("w-aaaa", []string{"a.go", "b.go"}, ""))
	if !strings.Contains(out, "Nothing to wait for") || len(h.st.item("W-AAAA").Waits) != 0 {
		t.Errorf("%s", out)
	}
}

func TestBlockedInViewsAndPacket(t *testing.T) {
	h := waitHub(t, "W-AAAA", "W-BBBB")
	ok(t)(h.expectReserve("w-aaaa", []string{"a.go"}, ""))
	ok(t)(h.expectReserve("w-bbbb", []string{"b.go"}, ""))
	ok(t)(h.Wait("w-aaaa", []string{"b.go"}, ""))
	ok(t)(h.Wait("w-bbbb", []string{"a.go"}, ""))
	h.testRunEnds(t, "W-AAAA")
	h.testRunEnds(t, "W-BBBB")
	items := h.ItemsText("")
	show := ok(t)(h.ItemText("W-AAAA"))
	inbox := h.InboxText()
	cycle := "W-AAAA waits for W-BBBB (b.go), which waits for W-AAAA (a.go)"
	if !strings.Contains(items, "W-AAAA  blocked") || !strings.Contains(items, cycle) {
		t.Errorf("items:\n%s", items)
	}
	if !strings.Contains(show, "Status: blocked") || !strings.Contains(show, "b.go, held by w-bbbb") || !strings.Contains(show, cycle) {
		t.Errorf("show:\n%s", show)
	}
	if !strings.Contains(inbox, "Deadlock: "+cycle) {
		t.Errorf("inbox:\n%s", inbox)
	}
	// Stopping one item ends the deadlock: the other is given the file and resumes.
	ok(t)(h.StopItem("W-BBBB"))
	if it := h.st.item("W-AAAA"); it.Status != StReady || !h.holds("b.go", "w-aaaa") {
		t.Errorf("after stop: %s", it.Status)
	}
	if p := Packet(h.st.project("P-1"), h.st.item("W-AAAA"), "w-aaaa"); !strings.Contains(p, "imgr wait PATH...") {
		t.Error("the packet doesn't tell workers to report a wait")
	}
}

// A worker started with the goal packet hits a file a held item has reserved: it reports the
// wait, its item shows as blocked on every view, and when the owner releases the holder's
// files it resumes with the file and finishes, with nothing else done by the owner.
func TestWaitEndToEnd(t *testing.T) {
	th := newTestHub(t, "wait")
	root := makeProject(t, false)
	th.must("POST", "/v1/projects", map[string]any{"path": root, "name": "notes"})
	th.mu.Lock()
	pid := th.st.project("notes").ID
	th.st.Items = append(th.st.Items, &Item{ID: "W-HOLD", Project: pid, Title: "holder", Status: StHeld, Worker: "old-heron", HoldReason: "a refusal"})
	th.st.Workers = append(th.st.Workers, &Worker{Name: "old-heron", Item: "W-HOLD", State: WHeld})
	th.st.Reservations = append(th.st.Reservations, &Reservation{Key: "shared.go", Path: "shared.go", Holder: "old-heron", Item: "W-HOLD", At: now()})
	th.mu.Unlock()
	out := th.must("POST", "/v1/items", map[string]any{"project": "notes", "title": "Change shared", "goal": "Change shared.go.",
		"checks": "shared.go changed", "approve": true})
	id := regexp.MustCompile(`W-[0-9A-Z]{4}`).FindString(out)
	th.waitStatus(id, StBlocked)

	want := "waiting on W-HOLD, which is held for you"
	if s := th.ItemsText(""); !strings.Contains(s, id+"  blocked") || !strings.Contains(s, want) {
		t.Errorf("imgr items:\n%s", s)
	}
	if s, _ := th.ItemText(id); !strings.Contains(s, "Status: blocked") || !strings.Contains(s, want) {
		t.Errorf("imgr show:\n%s", s)
	}
	if s := th.InboxText(); !strings.Contains(s, id) || !strings.Contains(s, want) {
		t.Errorf("inbox:\n%s", s)
	}
	for _, p := range []string{"/", "/items/" + id} {
		resp, err := http.Get(th.URL() + p)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if !strings.Contains(string(body), want) || !strings.Contains(string(body), `class="st blocked"`) {
			t.Errorf("%s doesn't show the item as blocked on W-HOLD", p)
		}
	}

	th.must("POST", "/v1/workers/old-heron/release", nil)
	it := th.waitStatus(id, StDone)
	if !strings.Contains(it.FirstReport, "once it was free") {
		t.Errorf("report: %q", it.FirstReport)
	}
}
