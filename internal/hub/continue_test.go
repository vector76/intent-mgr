package hub

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func intentFiles(t *testing.T, root string) int {
	ents, err := os.ReadDir(filepath.Join(root, "intent-kit/intent/log"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return len(ents)
}

// stewardHeard reports whether any steward has been told anything.
func (th *testHub) stewardHeard() bool {
	th.mu.Lock()
	defer th.mu.Unlock()
	for _, s := range th.st.Stewards {
		if len(s.Inbox) > 0 || len(s.Batch) > 0 || s.Runs > 0 {
			return true
		}
	}
	return false
}

func (th *testHub) history(id string) string {
	th.mu.Lock()
	defer th.mu.Unlock()
	var b strings.Builder
	for _, e := range th.st.History {
		if e.Item == id {
			b.WriteString(e.Text + "\n")
		}
	}
	return b.String()
}

// Continue resumes a held item's worker in its own session, records nothing as intent and
// tells the steward nothing (R-5XFT).
func TestContinueHeldItem(t *testing.T) {
	th := newTestHub(t, "noreport")
	root := makeProject(t, true)
	id := th.addItem(root)
	held := th.waitStatus(id, StHeld)
	before := intentFiles(t, root)

	out := th.must("POST", "/v1/items/"+id+"/continue", nil)
	if !strings.Contains(out, "nothing was recorded as intent") {
		t.Fatalf("continue: %s", out)
	}
	done := th.waitStatus(id, StDone)
	if done.Worker != held.Worker {
		t.Errorf("a new worker %s took over from %s", done.Worker, held.Worker)
	}
	r := th.resumes()
	if len(r) != 1 || !strings.HasPrefix(r[0], "<hub-message>") ||
		!strings.Contains(r[0], "The owner lets you carry on, with no new instructions.") ||
		!strings.Contains(r[0], "without a report") {
		t.Fatalf("resume: %q", r)
	}
	if strings.Contains(r[0], "The block stands") {
		t.Errorf("no block, but the message says one stands: %s", r[0])
	}
	if n := intentFiles(t, root); n != before {
		t.Errorf("%d intent entries written", n-before)
	}
	if th.stewardHeard() {
		t.Error("the steward was told")
	}
	if h := th.history(id); !strings.Contains(h, "the owner let it continue") {
		t.Errorf("history:\n%s", h)
	}
}

// The inbox and the item's page show Continue beside the reply, and the UI's form continues
// the item as the REST route does, but only with the owner's token (R-5XFT, R-T91M).
func TestContinueFromTheUI(t *testing.T) {
	th := newTestHub(t, "noreport")
	root := makeProject(t, true)
	id := th.addItem(root)
	id2 := th.newItem(NewItem{Project: "notes", Title: "Second", Goal: "Another.", Checks: "it is done", Approve: true})
	th.waitStatus(id, StHeld)
	th.waitStatus(id2, StHeld)
	for _, p := range []string{"/", "/items/" + id} {
		page := th.page(p)
		for _, want := range []string{"/ui/items/" + id + "/reply", "Let it go on"} {
			if !strings.Contains(page, want) {
				t.Errorf("%s lacks %q", p, want)
			}
		}
		for _, bad := range []string{"/continue", ">Continue</button>", "recorded as intent"} {
			if strings.Contains(page, bad) {
				t.Errorf("%s still has %q", p, bad)
			}
		}
		if strings.Contains(page, `name="token"`) {
			t.Errorf("%s still asks for the owner's token", p)
		}
	}
	th.mu.Lock()
	th.st.Stewards = append(th.st.Stewards, &Steward{Project: th.st.project("notes").ID, Name: "steward-of-notes", Token: "steward-token"})
	th.mu.Unlock()
	for _, back := range []string{"/", "/items/" + id} {
		for _, tok := range []string{"", th.workerToken(), "steward-token", "made-up"} {
			loc := th.uiFormAs("/ui/items/"+id+"/continue", url.Values{"back": {back}}, tok)
			if !strings.Contains(loc, "err=") || !strings.Contains(loc, "owner") {
				t.Errorf("continue from %s with token %q: %s", back, tok, loc)
			}
		}
	}
	if it := th.item(id); it.Status != StHeld {
		t.Fatalf("continued without the owner's token: %s", it.Status)
	}
	for _, c := range []struct{ id, back string }{{id, "/"}, {id2, "/items/" + id2}} {
		loc := th.uiForm("/ui/items/"+c.id+"/continue", url.Values{"back": {c.back}})
		if strings.Contains(loc, "err=") {
			t.Fatalf("continue %s from %s: %s", c.id, c.back, loc)
		}
		th.waitStatus(c.id, StDone)
		if h := th.history(c.id); !strings.Contains(h, "the owner let it continue") {
			t.Errorf("history:\n%s", h)
		}
	}
	if intentFiles(t, root) != 0 {
		t.Error("an intent entry was written")
	}
}

func TestContinueAfterBlockSaysItStands(t *testing.T) {
	for _, mode := range []string{"guardblock", "refuse"} {
		t.Run(mode, func(t *testing.T) {
			th := newTestHub(t, mode)
			root := makeProject(t, true)
			id := th.addItem(root)
			th.waitStatus(id, StHeld)
			th.must("POST", "/v1/items/"+id+"/continue", nil)
			deadline := time.Now().Add(30 * time.Second)
			for len(th.messages("resume")) == 0 && time.Now().Before(deadline) {
				time.Sleep(50 * time.Millisecond)
			}
			r := th.resumes()
			if len(r) != 1 {
				t.Fatalf("%d resumes", len(r))
			}
			for _, want := range []string{"The owner lets you carry on, with no new instructions.", "The block stands",
				"anything that gets around it, another way", "imgr report --status blocked"} {
				if !strings.Contains(r[0], want) {
					t.Errorf("resume lacks %q:\n%s", want, r[0])
				}
			}
			if intentFiles(t, root) != 0 {
				t.Error("an intent entry was written")
			}
		})
	}
}

// Continue is only for a held item, and not while a question waits for its answer.
func TestContinueRefused(t *testing.T) {
	th := newTestHub(t, "guardask")
	root := makeProject(t, true)
	id := th.addItem(root)
	it := th.waitStatus(id, StHeld)
	if !strings.Contains(it.HoldReason, "question") {
		t.Fatalf("hold: %s", it.HoldReason)
	}
	code, msg := th.call("POST", "/v1/items/"+id+"/continue", nil, "")
	if code != 409 || !strings.Contains(msg, "answer") || !strings.Contains(msg, "Q-1") {
		t.Errorf("continue with a question waiting: %d %s", code, msg)
	}
	if th.item(id).Status != StHeld {
		t.Errorf("status %s", th.item(id).Status)
	}

	// proposed: not approved yet
	pid := th.newItem(NewItem{Project: "notes", Title: "Other", Goal: "g", Checks: "c"})
	// ready comes last: the scheduler may start it at once, so it may already be running
	for _, st := range []string{StProposed, StRunning, StParked, StDone, StStopped, StReady} {
		th.mu.Lock()
		th.st.item(pid).Status = st
		th.mu.Unlock()
		code, msg := th.call("POST", "/v1/items/"+pid+"/continue", nil, "")
		if code != 409 || !strings.Contains(msg, ", not held") || (st != StReady && !strings.Contains(msg, "is "+st+",")) {
			t.Errorf("continue on a %s item: %d %s", st, code, msg)
		}
	}
	if code, _ := th.call("POST", "/v1/items/W-NONE/continue", nil, ""); code != 404 {
		t.Errorf("unknown item: %d", code)
	}
}

// Only the owner continues an item.
func TestContinueOwnerOnly(t *testing.T) {
	th := newTestHub(t, "noreport")
	id := th.addItem(makeProject(t, true))
	th.waitStatus(id, StHeld)
	if code, _ := th.call("POST", "/v1/items/"+id+"/continue", nil, th.workerToken()); code != 403 {
		t.Errorf("worker's token: %d", code)
	}
	th.mu.Lock()
	tok := th.stewardFor(th.st.Projects[0]).Token
	th.mu.Unlock()
	if code, _ := th.call("POST", "/v1/items/"+id+"/continue", nil, tok); code != 403 {
		t.Errorf("steward's token: %d", code)
	}
	if th.item(id).Status != StHeld {
		t.Errorf("status %s", th.item(id).Status)
	}
}

// An item held as interrupted by a hub restart can be continued, and its worker resumes
// in the session it had.
func TestContinueInterrupted(t *testing.T) {
	dir := t.TempDir()
	root := makeProject(t, true)
	st := &State{Seq: map[string]int{}}
	st.Projects = []*Project{{ID: "P-1", Name: "notes", Path: root}}
	st.Items = []*Item{{ID: "W-AAAA", Project: "P-1", Title: "t", Goal: "g", Checks: "c", Status: StRunning, Worker: "amber-heron"}}
	st.Workers = []*Worker{{Name: "amber-heron", Item: "W-AAAA", Token: "tok-amber", SessionID: "11111111-2222-3333-4444-555555555555", State: WRunning, Runs: 1}}
	st.Runs = []*Run{{ID: "run-1", Worker: "amber-heron", Item: "W-AAAA"}}
	if err := saveState(filepath.Join(dir, "state.json"), st); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	t.Setenv("FAKECLAUDE_MODE", "noreport")
	t.Setenv("FAKECLAUDE_OUT", out)
	h, err := New(Config{Dir: dir, Addr: "127.0.0.1:0", MaxWorkers: 2, Model: "fake",
		Claude: os.Args[0], Imgr: os.Args[0], RunTimeout: 30 * time.Second, ForceGuard: true})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := h.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close(); h.Stop() })
	th := &testHub{h, t, out}
	if it := th.item("W-AAAA"); it.Status != StHeld || !strings.Contains(it.HoldReason, "interrupted") {
		t.Fatalf("item: %+v", it)
	}
	th.must("POST", "/v1/items/W-AAAA/continue", nil)
	done := th.waitStatus("W-AAAA", StDone)
	if done.Worker != "amber-heron" {
		t.Errorf("worker %s", done.Worker)
	}
	r := th.resumes()
	if len(r) != 1 || !strings.Contains(r[0], "interrupted") || !strings.Contains(r[0], "no new instructions") {
		t.Fatalf("resume: %q", r)
	}
}

// An empty reply is Continue; a reply with words goes to the worker and to the steward as an
// owner's message the steward can capture, and writes nothing to the intent log (R-GJ61).
func TestReplyEmptyAndWithWords(t *testing.T) {
	th := newTestHub(t, "noreport")
	root := makeProject(t, true)
	id := th.addItem(root)
	id2 := th.newItem(NewItem{Project: "notes", Title: "Second", Goal: "Another.", Checks: "it is done", Approve: true})
	th.waitStatus(id, StHeld)
	th.waitStatus(id2, StHeld)

	out := th.must("POST", "/v1/items/"+id+"/reply", map[string]any{"text": "  \n"})
	if !strings.Contains(out, "no new instructions") || strings.Contains(out, "recorded as I-") {
		t.Errorf("empty reply: %s", out)
	}
	th.waitStatus(id, StDone)
	if h := th.history(id); !strings.Contains(h, "the owner let it continue, with no new instructions") {
		t.Errorf("history:\n%s", h)
	}
	if th.stewardHeard() {
		t.Error("an empty reply told the steward")
	}

	words := "Make the export CSV, not JSON."
	out = th.must("POST", "/v1/items/"+id2+"/reply", map[string]any{"text": words})
	if strings.Contains(out, "recorded as I-") {
		t.Errorf("reply: %s", out)
	}
	th.waitStatus(id2, StDone)
	if r := th.resumes(); len(r) != 2 || !strings.Contains(r[1], "The owner replied:\n"+words) {
		t.Errorf("resumes: %q", r)
	}
	if intentFiles(t, root) != 0 {
		t.Error("an intent entry was written")
	}
	th.mu.Lock()
	var msgID string
	for _, m := range th.st.Chat {
		if m.From == "owner" && m.Text == words {
			msgID = m.ID
		}
	}
	th.mu.Unlock()
	if msgID == "" {
		t.Fatal("the steward's queue has no owner message with the exact words")
	}
	// The steward's turn takes it as an owner message, so its reply is linked to it.
	if r := th.waitReply(msgID); r == "" {
		t.Error("the steward's reply isn't linked to the owner's message")
	}
}
