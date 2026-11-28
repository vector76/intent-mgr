package hub

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// Expected files (expect.go, R-TSNS): the acceptance checks of W-QPTN, 1 to 7.

// expectHub is waitHub with the items approved in the order given, a second apart.
func expectHub(t *testing.T, items ...string) *Hub {
	t.Helper()
	h := waitHub(t, items...)
	for i, it := range h.st.Items {
		it.ApprovedAt = "2026-11-28T10:00:0" + string(rune('0'+i)) + "Z"
	}
	return h
}

// runEnds settles the item's current run as runner.go does when the worker ends its turn.
func (h *Hub) runEnds(t *testing.T, item string) *Run {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	it := h.st.item(item)
	r := &Run{ID: h.st.next("run"), Item: item, Worker: it.Worker, StartedAt: "2000-01-01T00:00:00Z"}
	h.st.Runs = append(h.st.Runs, r)
	h.settle(r, &proc{}, true, nil)
	return r
}

func mustHave(t *testing.T, what, text string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(text, w) {
			t.Errorf("%s lacks %q:\n%s", what, w, text)
		}
	}
}

// 1. The estimate comes first: reserving before it is refused, saying so.
func TestReserveBeforeExpectIsRefused(t *testing.T) {
	h := expectHub(t, "W-AAAA")
	_, err := h.Reserve("w-aaaa", []string{"a.go"}, "")
	if err == nil || !strings.Contains(err.Error(), "estimate first") || !strings.Contains(err.Error(), "imgr expect") {
		t.Fatalf("reserve before expect: %v", err)
	}
	out := ok(t)(h.Expect("w-aaaa", []string{"a.go", "./b.go"}))
	mustHave(t, "expect", out, "Estimate recorded: a.go, b.go", "go ahead")
	ok(t)(h.Reserve("w-aaaa", []string{"a.go"}, ""))
	if _, err := h.Reserve("w-aaaa", []string{"c.go"}, ""); err == nil || !strings.Contains(err.Error(), "outside your estimate") {
		t.Errorf("a file outside the estimate was reserved: %v", err)
	}
	// The packet puts the estimate first, before any reserving.
	p := Packet(h.st.project("P-1"), h.st.item("W-AAAA"), "w-aaaa")
	first, reserve := strings.Index(p, "**Your first step:**"), strings.Index(p, "Before you change a file, reserve it")
	if first < 0 || reserve < 0 || first > reserve || !strings.Contains(p, "imgr expect PATH...") || !strings.Contains(p, "--- imgr expect ---") {
		t.Error("the packet doesn't tell the worker to estimate first")
	}
}

// 2. Overlapping estimates don't run together: the first approved runs, the other waits to
// start, naming the item and the shared files.
func TestOverlapWaitsToStart(t *testing.T) {
	h := expectHub(t, "W-AAAA", "W-BBBB")
	ok(t)(h.Expect("w-aaaa", []string{"x.go"}))
	out := ok(t)(h.Expect("w-bbbb", []string{"x.go", "y.go"}))
	mustHave(t, "expect", out, "waits to start", "W-AAAA", "x.go", "End your turn")
	if strings.Contains(out, "go ahead") {
		t.Errorf("told to go ahead: %s", out)
	}
	if _, err := h.Reserve("w-bbbb", []string{"y.go"}, ""); err == nil || !strings.Contains(err.Error(), "can't reserve") {
		t.Errorf("a waiting item reserved a file: %v", err)
	}
	r := h.runEnds(t, "W-BBBB")
	b := h.st.item("W-BBBB")
	if b.Status != StWaiting || r.Outcome != "waiting to start" {
		t.Fatalf("item %s, run %s", b.Status, r.Outcome)
	}
	mustHave(t, "imgr items", h.ItemsText(""), "W-BBBB  waiting to start", "W-AAAA (item W-AAAA, running) to end (x.go)")
	mustHave(t, "imgr show", ok(t)(h.ItemText("W-BBBB")), "Status: waiting to start", "Expected files: x.go, y.go", "W-AAAA")
	mustHave(t, "the inbox", h.InboxText(), "W-BBBB (item W-BBBB) is waiting to start", "W-AAAA", "x.go")
	rec := httptest.NewRecorder()
	h.uiPage("home")(rec, httptest.NewRequest("GET", "/", nil))
	mustHave(t, "the inbox page", rec.Body.String(), "is waiting to start", "W-AAAA (item W-AAAA, running) to end (x.go)")
}

// 3. The first approved goes first among items waiting on each other, and a waiting item
// starts when what it waits for has ended, not when a file is released.
func TestWaitingStartsWhenHolderEnds(t *testing.T) {
	for _, end := range []string{StDone, StStopped, StFailed} {
		h := expectHub(t, "W-AAAA", "W-BBBB", "W-CCCC")
		ok(t)(h.expectReserve("w-aaaa", []string{"x.go"}, ""))
		// B and C, approved in that order, both overlap A; C estimates first.
		ok(t)(h.Expect("w-cccc", []string{"x.go"}))
		ok(t)(h.Expect("w-bbbb", []string{"x.go"}))
		h.runEnds(t, "W-CCCC")
		h.runEnds(t, "W-BBBB")
		ok(t)(h.Unreserve("w-aaaa", []string{"x.go"}))
		if b := h.st.item("W-BBBB"); b.Status != StWaiting {
			t.Fatalf("%s: started on a release: %s", end, b.Status)
		}
		h.mu.Lock()
		h.endItem(h.st.item("W-AAAA"), end)
		h.mu.Unlock()
		b, c := h.st.item("W-BBBB"), h.st.item("W-CCCC")
		if b.Status != StReady || !b.GoAhead || !strings.Contains(b.Pending, "What you waited for has ended: W-AAAA") ||
			!strings.Contains(b.Pending, "x.go") || len(b.Expected) != 1 {
			t.Fatalf("%s: B didn't start with its estimate: %s %q", end, b.Status, b.Pending)
		}
		if c.Status != StWaiting || len(c.StartWaits) != 1 || c.StartWaits[0].Item != "W-BBBB" {
			t.Fatalf("%s: C should now wait for B, the one approved first: %s %+v", end, c.Status, c.StartWaits)
		}
		if w := h.st.worker("w-bbbb"); w.State != WParked || w.SessionID != "s-w-bbbb" {
			t.Errorf("%s: B doesn't resume in its own session: %+v", end, w)
		}
	}
}

// 4. A held or parked item's expected files keep a later overlapping item waiting.
func TestHeldOrParkedExpectedFilesCount(t *testing.T) {
	for _, st := range []string{StHeld, StParked} {
		h := expectHub(t, "W-AAAA", "W-BBBB")
		ok(t)(h.Expect("w-aaaa", []string{"x.go"}))
		h.st.item("W-AAAA").Status = st
		out := ok(t)(h.Expect("w-bbbb", []string{"x.go"}))
		mustHave(t, st, out, "waits to start", "W-AAAA (item W-AAAA, "+st+") to end (x.go)")
		h.runEnds(t, "W-BBBB")
		h.mu.Lock()
		h.wakeWaiters()
		h.mu.Unlock()
		if b := h.st.item("W-BBBB"); b.Status != StWaiting {
			t.Errorf("%s: B is %s", st, b.Status)
		}
	}
}

// A file reserved outside any work item counts too, until its holder releases it.
func TestOutsideReservationCounts(t *testing.T) {
	h := expectHub(t, "W-AAAA")
	h.st.Reservations = append(h.st.Reservations, &Reservation{Key: "x.go", Path: "x.go", Holder: "someone", At: now()})
	mustHave(t, "expect", ok(t)(h.Expect("w-aaaa", []string{"x.go"})), "someone to release x.go")
	h.runEnds(t, "W-AAAA")
	if a := h.st.item("W-AAAA"); a.Status != StWaiting {
		t.Fatalf("A is %s", a.Status)
	}
	h.mu.Lock()
	h.st.Reservations = nil
	h.wakeWaiters()
	h.mu.Unlock()
	if a := h.st.item("W-AAAA"); a.Status != StReady || !a.GoAhead {
		t.Fatalf("A is %s", a.Status)
	}
}

// 5. A file outside the estimate that no one else expects or holds is added, and the worker goes on.
func TestOutsideEstimateFreeIsAdded(t *testing.T) {
	h := expectHub(t, "W-AAAA", "W-BBBB")
	ok(t)(h.Expect("w-aaaa", []string{"a.go"}))
	ok(t)(h.Expect("w-bbbb", []string{"b.go"}))
	out := ok(t)(h.Expect("w-aaaa", []string{"a.go", "z.go"}))
	mustHave(t, "expect", out, "a.go: already in your estimate", "z.go: added to your estimate")
	ok(t)(h.Reserve("w-aaaa", []string{"z.go"}, ""))
	if a := h.st.item("W-AAAA"); len(a.Waits) != 0 || a.NeedsHold != "" || !a.expects("z.go") {
		t.Errorf("not simply added: %+v", a)
	}
}

// 6. A file outside the estimate another item has: wait as blocked when that makes no
// cycle; held for the owner, naming the file and who has it, when it would.
func TestOutsideEstimateTakenWaitsOrHolds(t *testing.T) {
	h := expectHub(t, "W-AAAA", "W-BBBB")
	ok(t)(h.expectReserve("w-aaaa", []string{"a.go"}, ""))
	ok(t)(h.expectReserve("w-bbbb", []string{"b.go"}, ""))

	out := ok(t)(h.Expect("w-aaaa", []string{"b.go"}))
	mustHave(t, "A's expect", out, "b.go, held by w-bbbb", "you wait for it", "blocked")
	if r := h.runEnds(t, "W-AAAA"); r.Outcome != "blocked" || h.st.item("W-AAAA").Status != StBlocked {
		t.Fatalf("A: run %s, item %s", r.Outcome, h.st.item("W-AAAA").Status)
	}

	out = ok(t)(h.Expect("w-bbbb", []string{"a.go"}))
	mustHave(t, "B's expect", out, "a.go, held by w-aaaa", "deadlock", "held for the owner")
	r := h.runEnds(t, "W-BBBB")
	b := h.st.item("W-BBBB")
	if b.Status != StHeld || r.Outcome != "needs a file" {
		t.Fatalf("B: run %s, item %s", r.Outcome, b.Status)
	}
	mustHave(t, "B's hold reason", b.HoldReason, "a.go", "w-aaaa", "W-AAAA")
	h.mu.Lock()
	cycles := h.deadlocks()
	h.mu.Unlock()
	if len(cycles) != 0 || len(b.Waits) != 0 || b.expects("a.go") {
		t.Errorf("B's wait was recorded anyway: cycles %v, waits %v", cycles, b.Waits)
	}

	// A file only expected (not yet reserved) by another item counts as taken too.
	h2 := expectHub(t, "W-AAAA", "W-BBBB")
	ok(t)(h2.Expect("w-aaaa", []string{"a.go"}))
	ok(t)(h2.Expect("w-bbbb", []string{"b.go"}))
	mustHave(t, "expect", ok(t)(h2.Expect("w-aaaa", []string{"b.go"})), "b.go, expected by W-BBBB", "you wait for it")
	h2.runEnds(t, "W-AAAA")
	h2.mu.Lock()
	h2.endItem(h2.st.item("W-BBBB"), StDone)
	h2.mu.Unlock()
	if a := h2.st.item("W-AAAA"); a.Status != StReady || !a.expects("b.go") || !h2.holds("b.go", "w-aaaa") {
		t.Errorf("A didn't get b.go when B ended: %s", a.Status)
	}
}

// 7. Expected and reserved files are shown apart, and dropped when the item ends.
func TestExpectedAndReservedShownApart(t *testing.T) {
	h := expectHub(t, "W-AAAA")
	ok(t)(h.expectReserve("w-aaaa", []string{"a.go"}, "edit"))
	ok(t)(h.Expect("w-aaaa", []string{"b.go"}))
	res := h.ReservationsText()
	mustHave(t, "imgr reservations", res, "a.go  reserved  held by w-aaaa", "a.go  expected  by W-AAAA", "b.go  expected  by W-AAAA")
	if strings.Contains(res, "b.go  reserved") {
		t.Errorf("b.go shows as reserved:\n%s", res)
	}
	mustHave(t, "imgr show", ok(t)(h.ItemText("W-AAAA")), "Expected files: a.go, b.go", "Reserved files: a.go")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/items/W-AAAA", nil)
	req.Host, req.RemoteAddr = "127.0.0.1", "127.0.0.1:5000"
	h.Handler().ServeHTTP(rec, req)
	page := rec.Body.String()
	if !regexp.MustCompile(`(?s)Expected \(its estimate\).*a\.go, b\.go.*Reserved</div>\s*<div class="mono">a\.go</div>`).MatchString(page) {
		t.Errorf("the item page doesn't show expected and reserved files apart:\n%s", page)
	}
	h.mu.Lock()
	h.endItem(h.st.item("W-AAAA"), StDone)
	h.mu.Unlock()
	if a := h.st.item("W-AAAA"); len(a.Expected) != 0 || h.ReservationsText() != "No files are reserved or expected." {
		t.Errorf("expected files kept after the end: %v", a.Expected)
	}
}

// Checks 2 to 4 end to end, with real runs: the first item goes ahead and parks on a
// question; the second, overlapping it, waits to start; it starts on its own once the first
// has ended, in its own session, and finishes.
func TestOverlapEndToEnd(t *testing.T) {
	th := newTestHub(t, "overlap")
	root := makeProject(t, false)
	th.must("POST", "/v1/projects", map[string]any{"path": root, "name": "notes"})
	add := func(title string) string {
		out := th.must("POST", "/v1/items", map[string]any{"project": "notes", "title": title, "goal": "Change shared.go.",
			"checks": "shared.go changed", "approve": true})
		return regexp.MustCompile(`W-[0-9A-Z]{4}`).FindString(out)
	}
	first := add("first")
	th.waitStatus(first, StParked)
	second := add("second")
	th.waitStatus(second, StWaiting)
	mustHave(t, "imgr items", th.ItemsText(""), second+"  waiting to start", first+" (first, parked) to end (shared.go)")

	th.must("POST", "/v1/questions/Q-1/answer", map[string]any{"answer": "Yes."})
	th.waitStatus(first, StDone)
	it := th.waitStatus(second, StDone)
	if !strings.Contains(it.FirstReport, "Started once the other item had ended") {
		t.Errorf("second's report: %q", it.FirstReport)
	}
	th.mu.Lock()
	defer th.mu.Unlock()
	var kinds []string
	for _, r := range th.runsOf(second) {
		kinds = append(kinds, r.Kind)
	}
	if strings.Join(kinds, ",") != "start,resume,resume" {
		t.Errorf("second's runs: %v (it should resume its own session, then get the review turn)", kinds)
	}
}

// Items waiting to start claim nothing (I-F97Q), the acceptance checks of W-V79T.

// 1 and 6. A running item needs a file outside its estimate that an item waiting to start
// (waiting on it) expects: it gets the file and goes on, with no hold and no deadlock. The
// waiting item's expected files show as blocking no one.
func TestWaitingToStartClaimsNothing(t *testing.T) {
	h := expectHub(t, "W-AAAA", "W-BBBB")
	ok(t)(h.expectReserve("w-aaaa", []string{"x.go"}, ""))
	ok(t)(h.Expect("w-bbbb", []string{"x.go", "y.go"}))
	h.runEnds(t, "W-BBBB")
	out := ok(t)(h.Expect("w-aaaa", []string{"y.go"}))
	mustHave(t, "A's expect", out, "y.go: added to your estimate")
	ok(t)(h.Reserve("w-aaaa", []string{"y.go"}, ""))
	a := h.st.item("W-AAAA")
	h.mu.Lock()
	cycles := h.deadlocks()
	h.mu.Unlock()
	if a.Status != StRunning || a.NeedsHold != "" || len(a.Waits) != 0 || len(cycles) != 0 {
		t.Fatalf("A was held or made to wait: %s %q %v %v", a.Status, a.NeedsHold, a.Waits, cycles)
	}
	if r := h.runEnds(t, "W-AAAA"); r.Outcome == "needs a file" || r.Outcome == "blocked" {
		t.Fatalf("A's run: %s", r.Outcome)
	}
	mustHave(t, "imgr reservations", h.ReservationsText(),
		"y.go  expected  by W-BBBB (waiting to start, worker w-bbbb)", "not blocking any started item until it starts")
	for _, l := range strings.Split(h.ReservationsText(), "\n") {
		if strings.Contains(l, "W-AAAA") && strings.Contains(l, "not blocking") {
			t.Errorf("a running item's file is shown as not blocking: %s", l)
		}
	}
	mustHave(t, "the inbox", h.InboxText(), "W-BBBB (item W-BBBB) is waiting to start", notBlockingText)
	mustHave(t, "imgr show", ok(t)(h.ItemText("W-BBBB")), notBlockingText)
	rec := httptest.NewRecorder()
	h.uiPage("home")(rec, httptest.NewRequest("GET", "/", nil))
	mustHave(t, "the inbox page", rec.Body.String(), "is waiting to start", "don&#39;t block any item that has started")
	if strings.Contains(ok(t)(h.ItemText("W-AAAA")), notBlockingText) {
		t.Error("a running item is said not to block")
	}
}

// 2. B waits on C; A, running, claims a file B expects. When C ends B doesn't start: it
// waits on A, naming the file, and starts on its own once A has ended.
func TestWaitingRechecksClaimsWhenFree(t *testing.T) {
	h := expectHub(t, "W-AAAA", "W-BBBB", "W-CCCC")
	ok(t)(h.Expect("w-cccc", []string{"c.go"}))
	ok(t)(h.Expect("w-aaaa", []string{"a.go"}))
	ok(t)(h.Expect("w-bbbb", []string{"c.go", "y.go"}))
	h.runEnds(t, "W-BBBB")
	mustHave(t, "A's expect", ok(t)(h.Expect("w-aaaa", []string{"y.go"})), "y.go: added to your estimate")
	h.mu.Lock()
	h.endItem(h.st.item("W-CCCC"), StDone)
	h.mu.Unlock()
	b := h.st.item("W-BBBB")
	if b.Status != StWaiting || b.GoAhead || len(b.StartWaits) != 1 || b.StartWaits[0].Item != "W-AAAA" {
		t.Fatalf("B should wait on A: %s %+v", b.Status, b.StartWaits)
	}
	mustHave(t, "imgr show", ok(t)(h.ItemText("W-BBBB")), "W-AAAA (item W-AAAA, running) to end (y.go)")
	h.mu.Lock()
	h.endItem(h.st.item("W-AAAA"), StDone)
	h.mu.Unlock()
	if b.Status != StReady || !b.GoAhead || !strings.Contains(b.Pending, "What you waited for has ended: W-AAAA") {
		t.Fatalf("B didn't start once A ended: %s %q", b.Status, b.Pending)
	}
}

// 4. A held or parked item that has started still claims its files against a running item.
func TestStartedHeldOrParkedStillClaims(t *testing.T) {
	for _, st := range []string{StHeld, StParked} {
		h := expectHub(t, "W-AAAA", "W-BBBB")
		ok(t)(h.Expect("w-aaaa", []string{"x.go"}))
		ok(t)(h.Expect("w-bbbb", []string{"b.go"}))
		h.st.item("W-AAAA").Status = st
		mustHave(t, st, ok(t)(h.Expect("w-bbbb", []string{"x.go"})), "x.go, expected by W-AAAA", "you wait for it")
		if strings.Contains(h.ReservationsText(), "not blocking") {
			t.Errorf("%s: a started item's files are shown as not blocking", st)
		}
	}
}

// A waiting item can't take files with imgr wait: that would be a claim.
func TestWaitingToStartCantWait(t *testing.T) {
	h := expectHub(t, "W-AAAA", "W-BBBB")
	ok(t)(h.expectReserve("w-aaaa", []string{"x.go"}, ""))
	ok(t)(h.Expect("w-bbbb", []string{"x.go"}))
	if _, err := h.Wait("w-bbbb", []string{"free.go"}, ""); err == nil || !strings.Contains(err.Error(), "can't wait for files yet") {
		t.Errorf("a waiting item waited: %v", err)
	}
	if h.holds("free.go", "w-bbbb") {
		t.Error("a waiting item got a reservation")
	}
}
