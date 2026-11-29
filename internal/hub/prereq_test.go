package hub

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// Prerequisites between work items (prereq.go, R-HFT2, R-CETB): the acceptance checks of W-Q88S.

// prereqHub is a hub that isn't serving (limitHub: the scheduler is called by hand, a start
// stands in for claude) with a project P-1 and the items given, all proposed.
func prereqHub(t *testing.T, ids ...string) *Hub {
	t.Helper()
	dir := t.TempDir()
	h := limitHub(t, dir)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.st.Projects = append(h.st.Projects, &Project{ID: "P-1", Name: "notes", Path: dir},
		&Project{ID: "P-2", Name: "other", Path: t.TempDir()})
	for _, id := range ids {
		h.st.Items = append(h.st.Items, &Item{ID: id, Project: "P-1", Title: "item " + id, Goal: "g", Checks: "c", Status: StProposed})
	}
	return h
}

func (h *Hub) status(id string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.st.item(id).Status
}

func (h *Hub) setStatus(id, st string, uncommitted bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	it := h.st.item(id)
	it.Status, it.Uncommitted = st, uncommitted
}

func prInbox(h *Hub) string {
	rec := httptest.NewRecorder()
	h.uiPage("home")(rec, httptest.NewRequest("GET", "/", nil))
	return rec.Body.String()
}

func prItemPage(h *Hub, id string) string {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/items/"+id, nil)
	req.SetPathValue("id", id)
	h.uiPage("item")(rec, req)
	return rec.Body.String()
}

// Check 1: on a proposed item's page the owner adds W-A, then W-B; both are listed. Removing W-B
// leaves only W-A.
func TestPrereqsAddAndRemove(t *testing.T) {
	h := prereqHub(t, "W-ITEM", "W-AAAA", "W-BBBB")
	form := "application/x-www-form-urlencoded"
	if loc := uiPost(h, "/ui/items/W-ITEM/prereqs", form, strings.NewReader("back=/items/W-ITEM&add=W-AAAA")); strings.Contains(loc, "err=") {
		t.Fatalf("add W-AAAA: %s", loc)
	}
	if loc := uiPost(h, "/ui/items/W-ITEM/prereqs", form, strings.NewReader("back=/items/W-ITEM&add=w-bbbb")); strings.Contains(loc, "err=") {
		t.Fatalf("add W-BBBB: %s", loc)
	}
	if got := strings.Join(h.st.item("W-ITEM").Prereqs, ","); got != "W-AAAA,W-BBBB" {
		t.Fatalf("prerequisites %q", got)
	}
	page := prItemPage(h, "W-ITEM")
	mustHave(t, "the item's page", page, `href="/items/W-AAAA"`, `href="/items/W-BBBB"`, "Add prerequisite", `name="remove" value="W-BBBB"`)
	uiPost(h, "/ui/items/W-ITEM/prereqs", form, strings.NewReader("back=/items/W-ITEM&remove=W-BBBB"))
	if got := strings.Join(h.st.item("W-ITEM").Prereqs, ","); got != "W-AAAA" {
		t.Fatalf("after removing W-BBBB: %q", got)
	}
	mustHave(t, "imgr show", ok(t)(h.ItemText("W-ITEM")), "Prerequisites: W-AAAA (item W-AAAA, proposed)")
}

// Check 2: the item itself, an unknown identifier, an item of another project and a loop are
// refused, saying why, and nothing changes.
func TestPrereqsRefused(t *testing.T) {
	h := prereqHub(t, "W-ITEM", "W-AAAA", "W-BBBB")
	h.st.Items = append(h.st.Items, &Item{ID: "W-OTHR", Project: "P-2", Title: "elsewhere", Status: StProposed})
	ok(t)(h.ChangePrereqs("W-AAAA", []string{"W-ITEM"}, nil)) // W-AAAA waits for this item
	ok(t)(h.ChangePrereqs("W-BBBB", []string{"W-AAAA"}, nil)) // W-BBBB waits for W-AAAA, so for this item too
	for _, c := range []struct{ pre, why string }{
		{"W-ITEM", "prerequisite of itself"},
		{"W-NONE", "no work item W-NONE"},
		{"W-OTHR", "another project (other)"},
		{"W-AAAA", "would make a loop: W-AAAA waits for W-ITEM"},
		{"W-BBBB", "W-BBBB waits for W-AAAA waits for W-ITEM"},
	} {
		_, err := h.ChangePrereqs("W-ITEM", []string{c.pre}, nil)
		if err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("adding %s: %v, want %q", c.pre, err, c.why)
		}
		// The UI says the same, in its error banner.
		loc := uiPost(h, "/ui/items/W-ITEM/prereqs", "application/x-www-form-urlencoded", strings.NewReader("back=/items/W-ITEM&add="+c.pre))
		if !strings.Contains(loc, "err=") || !strings.Contains(loc, c.why) {
			t.Errorf("the UI adding %s: %s", c.pre, loc)
		}
	}
	if len(h.st.item("W-ITEM").Prereqs) != 0 {
		t.Errorf("a refused prerequisite was kept: %v", h.st.item("W-ITEM").Prereqs)
	}
	// A refusal among several changes nothing.
	if _, err := h.ChangePrereqs("W-ITEM", []string{"W-NONE"}, nil); err == nil {
		t.Error("unknown accepted")
	}
}

// Check 3: the steward proposes an item with prerequisites through imgr; the proposal page shows
// them before approval. revise-item changes them while it is proposed, and is refused a loop.
func TestStewardProposesWithPrereqs(t *testing.T) {
	th, approved, stok := reviseHub(t)
	code, out := th.call("POST", "/v1/items/propose", map[string]any{"title": "Export", "goal": "Add export.",
		"checks": "export writes a file", "after": []string{approved}}, stok)
	if code != 200 {
		t.Fatalf("propose: %d %s", code, out)
	}
	id := strings.Fields(out)[2]
	if got := th.item(id).Prereqs; len(got) != 1 || got[0] != approved {
		t.Fatalf("prerequisites %v", got)
	}
	page := prItemPage(th.Hub, id)
	mustHave(t, "the proposal's page", page, "Prerequisites", `href="/items/`+approved+`"`, "Approve the checks")
	mustHave(t, "the inbox's proposal", prInbox(th.Hub), "Prerequisites, waited for before it starts", approved)
	// An unknown one is refused, saying why.
	code, out = th.call("POST", "/v1/items/propose", map[string]any{"title": "X", "goal": "x", "after": []string{"W-ZZZZ"}}, stok)
	if code == 200 || !strings.Contains(out, "no work item W-ZZZZ") {
		t.Errorf("unknown prerequisite: %d %s", code, out)
	}
	// revise-item replaces them; an empty list removes them.
	other := th.propose(stok)
	code, out = th.call("POST", "/v1/items/"+id+"/revise", map[string]any{"after": []string{approved, other}}, stok)
	if code != 200 || !strings.Contains(out, "changed the prerequisites") {
		t.Fatalf("revise: %d %s", code, out)
	}
	code, out = th.call("POST", "/v1/items/"+other+"/revise", map[string]any{"after": []string{id}}, stok)
	if code == 200 || !strings.Contains(out, "loop") {
		t.Errorf("a loop through revise: %d %s", code, out)
	}
	code, out = th.call("POST", "/v1/items/"+id+"/revise", map[string]any{"after": []string{}}, stok)
	if code != 200 || len(th.item(id).Prereqs) != 0 {
		t.Errorf("clearing: %d %s %v", code, out, th.item(id).Prereqs)
	}
}

// Checks 4 and 5: with W-A not committed, approving the item leaves it waiting to start, shown
// as waiting for W-A with W-A's state, even with a free slot. Once W-A's work is committed it
// starts by itself. With commit per item off, W-A done but not committed keeps it waiting.
func TestPrereqHoldsStartUntilCommitted(t *testing.T) {
	h := prereqHub(t, "W-ITEM", "W-AAAA")
	h.setStatus("W-AAAA", StRunning, false)
	ok(t)(h.ChangePrereqs("W-ITEM", []string{"W-AAAA"}, nil))
	out := ok(t)(h.Approve("W-ITEM"))
	mustHave(t, "approve", out, "waiting to start", "W-AAAA (item W-AAAA, running) to be committed")
	h.schedule()
	if s := h.status("W-ITEM"); s != StWaiting {
		t.Fatalf("with a free slot it is %s", s)
	}
	mustHave(t, "imgr show", ok(t)(h.ItemText("W-ITEM")), "Status: waiting to start", "waits for W-AAAA (item W-AAAA, running)")
	// A prerequisite still on its way: the work list says so, the inbox doesn't (R-R7KW).
	notInInbox(t, h, "W-ITEM", "a running prerequisite")
	mustHave(t, "imgr items", h.ItemsText(""), "W-ITEM  waiting to start", "waits for W-AAAA (item W-AAAA, running) to be committed")
	_, list := splitHome(prInbox(h))
	mustHave(t, "the work list", list, "Waiting to start: it waits for W-AAAA (item W-AAAA, running) to be committed.")

	// Done but not committed (commit per item off): still waiting.
	h.mu.Lock()
	h.st.item("W-AAAA").Status, h.st.item("W-AAAA").Uncommitted = StDone, true
	h.wakeStarters()
	h.mu.Unlock()
	h.schedule()
	if s := h.status("W-ITEM"); s != StWaiting {
		t.Fatalf("with W-AAAA done but not committed it is %s", s)
	}
	mustHave(t, "imgr show", ok(t)(h.ItemText("W-ITEM")), "W-AAAA (item W-AAAA, done, not committed)")
	notInInbox(t, h, "W-ITEM", "a done but uncommitted prerequisite")
	_, list = splitHome(prInbox(h))
	mustHave(t, "the work list", list, "W-AAAA (item W-AAAA, done, not committed) to be committed")

	// Committed (as a commit task's settle does): it starts with no action by the owner.
	h.mu.Lock()
	h.st.item("W-AAAA").Uncommitted = false
	h.wakeWaiters() // what endItem calls
	h.mu.Unlock()
	if s := h.status("W-ITEM"); s != StReady {
		t.Fatalf("after W-AAAA is committed it is %s", s)
	}
	h.schedule()
	if s := h.status("W-ITEM"); s != StRunning {
		t.Fatalf("it didn't start: %s", s)
	}
}

// Check 6: when W-A fails or is stopped, the waiting item shows in the inbox naming W-A and its
// state; removing W-A then lets it start.
func TestPrereqStuckShowsInInbox(t *testing.T) {
	for _, end := range []string{StFailed, StStopped, StDropped} {
		h := prereqHub(t, "W-ITEM", "W-AAAA")
		h.setStatus("W-AAAA", StRunning, false)
		ok(t)(h.ChangePrereqs("W-ITEM", []string{"W-AAAA"}, nil))
		ok(t)(h.Approve("W-ITEM"))
		h.setStatus("W-AAAA", end, false)
		mustHave(t, "the inbox ("+end+")", h.InboxText(), "W-ITEM (item W-ITEM) is blocked waiting to start",
			"W-AAAA (item W-AAAA, "+end+")", "never be committed", "imgr prereqs W-ITEM --remove W-AAAA", "imgr stop W-ITEM")
		page := prInbox(h)
		mustHave(t, "the inbox page ("+end+")", page, "Blocked or waiting", "a prerequisite that will never be committed",
			"W-AAAA (item W-AAAA, "+end+")", "Remove W-AAAA", "Stop W-ITEM")
		loc := uiPost(h, "/ui/items/W-ITEM/prereqs", "application/x-www-form-urlencoded", strings.NewReader("back=/&remove=W-AAAA"))
		if strings.Contains(loc, "err=") {
			t.Fatalf("remove: %s", loc)
		}
		if s := h.status("W-ITEM"); s != StReady {
			t.Fatalf("after removing W-AAAA (%s) it is %s", end, s)
		}
		h.schedule()
		if s := h.status("W-ITEM"); s != StRunning {
			t.Fatalf("it didn't start: %s", s)
		}
	}
}

// Check 7: an item waiting only on overlapping files can be given a prerequisite, and then waits
// for both; a running item can't.
func TestPrereqOnFileWaitingItem(t *testing.T) {
	h := expectHub(t, "W-AAAA", "W-BBBB", "W-CCCC")
	ok(t)(h.Expect("w-aaaa", []string{"x.go"}))
	ok(t)(h.Expect("w-bbbb", []string{"x.go"}))
	h.runEnds(t, "W-BBBB")
	if s := h.status("W-BBBB"); s != StWaiting {
		t.Fatalf("W-BBBB is %s", s)
	}
	if _, err := h.ChangePrereqs("W-AAAA", []string{"W-CCCC"}, nil); err == nil || !strings.Contains(err.Error(), "running") {
		t.Errorf("a running item took a prerequisite: %v", err)
	}
	ok(t)(h.ChangePrereqs("W-BBBB", []string{"W-CCCC"}, nil))
	mustHave(t, "imgr show", ok(t)(h.ItemText("W-BBBB")), "W-CCCC (item W-CCCC, running) to be committed", "W-AAAA (item W-AAAA, running) to end (x.go)")
	// W-AAAA ends: W-BBBB still waits, for W-CCCC.
	h.mu.Lock()
	h.endItem(h.st.item("W-AAAA"), StDone)
	h.mu.Unlock()
	if s := h.status("W-BBBB"); s != StWaiting {
		t.Fatalf("with W-CCCC not committed, W-BBBB is %s", s)
	}
	text := ok(t)(h.ItemText("W-BBBB"))
	mustHave(t, "imgr show", text, "W-CCCC (item W-CCCC, running) to be committed")
	if strings.Contains(text, "W-AAAA (item W-AAAA, done) to end") {
		t.Errorf("an ended file wait is still shown:\n%s", text)
	}
	// W-CCCC done and committed: W-BBBB resumes in its own session, told what came before.
	h.mu.Lock()
	h.endItem(h.st.item("W-CCCC"), StDone)
	b := h.st.item("W-BBBB")
	h.mu.Unlock()
	if b.Status != StReady || !b.GoAhead {
		t.Fatalf("W-BBBB is %s (go ahead %v)", b.Status, b.GoAhead)
	}
	mustHave(t, "the resume", b.Pending, "go ahead with work item W-BBBB", "Work it comes after", "W-CCCC: item W-CCCC")
}

// Check 8: W-A's page lists the item as waiting on it.
func TestPrereqDependentsListed(t *testing.T) {
	h := prereqHub(t, "W-ITEM", "W-AAAA")
	ok(t)(h.ChangePrereqs("W-ITEM", []string{"W-AAAA"}, nil))
	mustHave(t, "W-AAAA's page", prItemPage(h, "W-AAAA"), "Waited on by", `href="/items/W-ITEM"`)
	mustHave(t, "imgr show W-AAAA", ok(t)(h.ItemText("W-AAAA")), "Waited on by: W-ITEM (item W-ITEM, proposed)")
}

// Check 9: a worker started for an item with prerequisites has them in its brief.
func TestPrereqsInBrief(t *testing.T) {
	h := prereqHub(t, "W-ITEM", "W-AAAA")
	h.setStatus("W-AAAA", StDone, false)
	ok(t)(h.ChangePrereqs("W-ITEM", []string{"W-AAAA"}, nil))
	h.mu.Lock()
	it := h.st.item("W-ITEM")
	p := Packet(h.st.project("P-1"), it, "w", h.priorsOf(it)...)
	h.mu.Unlock()
	mustHave(t, "the packet", p, "### Work it comes after", "- W-AAAA: item W-AAAA")
	if strings.Contains(Packet(h.st.project("P-1"), h.st.item("W-AAAA"), "w"), "Work it comes after") {
		t.Error("an item without prerequisites lists some")
	}
}

// Check 10: prerequisites survive a hub restart, and so does the wait.
func TestPrereqsSurviveRestart(t *testing.T) {
	h := prereqHub(t, "W-ITEM", "W-AAAA")
	h.setStatus("W-AAAA", StRunning, false)
	ok(t)(h.ChangePrereqs("W-ITEM", []string{"W-AAAA"}, nil))
	ok(t)(h.Approve("W-ITEM"))
	if err := h.save(); err != nil {
		t.Fatal(err)
	}
	h2, err := New(Config{Dir: h.cfg.Dir, Addr: "127.0.0.1:0", MaxWorkers: 2, Model: "fake", Claude: "claude-not-run"})
	if err != nil {
		t.Fatal(err)
	}
	it := h2.st.item("W-ITEM")
	if it == nil || strings.Join(it.Prereqs, ",") != "W-AAAA" || it.Status != StWaiting {
		t.Fatalf("after a restart: %+v", it)
	}
}

// Adding a prerequisite to an approved item that hasn't started (ready, no worker yet) puts it
// back to waiting; the scheduler never starts a ready item whose prerequisite isn't committed.
func TestPrereqOnReadyItem(t *testing.T) {
	h := prereqHub(t, "W-ITEM", "W-AAAA")
	h.setStatus("W-AAAA", StRunning, false)
	h.setStatus("W-ITEM", StReady, false)
	ok(t)(h.ChangePrereqs("W-ITEM", []string{"W-AAAA"}, nil))
	if s := h.status("W-ITEM"); s != StWaiting {
		t.Fatalf("ready item given a prerequisite is %s", s)
	}
	// A ready item whose prerequisite isn't committed (as a state file might hold) isn't started.
	h.setStatus("W-ITEM", StReady, false)
	h.schedule()
	if s := h.status("W-ITEM"); s != StWaiting {
		t.Fatalf("the scheduler left it %s", s)
	}
}
