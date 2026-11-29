package hub

import (
	"os"
	"strings"
	"testing"
	"time"
)

// fakeRefusal is a worker's turn for the automatic continue's tests (R-QVRA). The mode names
// the refusal and what the worker does with it; turn is "start", "resume" or "review":
//
//	refuseonce      auto mode refuses a call at the start, no report; later turns report done
//	refuse-review   the same, and auto mode refuses again in the review turn, then done
//	refuse-rule     a deny rule refuses the call at the start
//	refuse-safety   a built-in safety check refuses it
//	refuse-hook     a hook refuses it: no permission_denied event, only the turn's permission_denials
//	refuse-ask      auto mode refuses it, then the worker asks the owner a question
//	refuse-blocked  auto mode refuses it, then the worker reports blocked
func fakeRefusal(mode, turn string, say func(string)) []any {
	if turn == "resume" || (turn == "review" && mode != "refuse-review") {
		say(client("report", "--status", "done", "Carried on without it."))
		return nil
	}
	call := map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "id": "t1", "name": "Bash", "input": map[string]any{"command": "rm -rf data"}}}}}
	denied := func(kind, reason string) {
		emit(map[string]any{"type": "system", "subtype": "permission_denied", "tool_use_id": "t1", "decision_reason_type": kind, "decision_reason": reason})
	}
	emit(call)
	switch mode {
	case "refuse-rule":
		denied("subcommandResults", "denied by a rule")
	case "refuse-safety":
		denied("safetyCheck", "a safety check")
	case "refuse-hook":
	default:
		denied("classifier", "[Destructive or Unwanted Actions]")
	}
	switch mode {
	case "refuse-ask":
		say(client("ask", "May I delete the data folder?"))
	case "refuse-blocked":
		say(client("report", "--status", "blocked", "I can't go on without deleting it."))
	case "refuse-review":
		if turn == "review" {
			say(client("report", "--status", "done", "Reviewed; left the folder alone."))
		}
	}
	return []any{map[string]any{"tool_use_id": "t1", "tool_name": "Bash", "tool_input": map[string]any{"command": "rm -rf data"}}}
}

// One refusal by auto mode uses the item's automatic continue: the worker is resumed with the
// words the owner's Continue sends, nothing is recorded as intent, and the item reaches done.
// Its history, the digest, imgr show and the UI say so, naming the call and the reason.
func TestAutoContinueOnce(t *testing.T) {
	th := newTestHub(t, "refuseonce")
	root := makeProject(t, true)
	id := th.addItem(root)
	if s := th.ItemTextOrFail(id); !strings.Contains(s, "Automatic continue: unused") {
		t.Errorf("show before:\n%s", s)
	}
	th.waitStatus(id, StDone)

	r := th.resumes()
	if len(r) != 1 {
		t.Fatalf("%d resumes: %q", len(r), r)
	}
	for _, want := range []string{"<hub-message>", "The owner lets you carry on, with no new instructions.",
		"The block stands: don't run the refused tool call again", "imgr report --status blocked", "Carry on with work item " + id} {
		if !strings.Contains(r[0], want) {
			t.Errorf("resume lacks %q:\n%s", want, r[0])
		}
	}
	if l := strings.ToLower(r[0]); strings.Contains(l, "try again") || strings.Contains(l, "retry it") || strings.Contains(l, "run it again.") {
		t.Errorf("the resume asks to retry:\n%s", r[0])
	}
	if n := intentFiles(t, root); n != 0 {
		t.Errorf("%d intent entries written", n)
	}
	if th.stewardHeard() {
		t.Error("the steward was told")
	}

	it := th.item(id)
	if it.AutoContinue == nil || it.AutoContinue.Run == "" || len(it.AutoContinue.Refusals) != 1 {
		t.Fatalf("allowance: %+v", it.AutoContinue)
	}
	named := []string{"Bash", "rm -rf data", "[Destructive or Unwanted Actions]"}
	h := th.history(id)
	if !strings.Contains(h, it.AutoContinue.Run+" continued automatically") || !strings.Contains(h, "nothing recorded as intent") {
		t.Errorf("history:\n%s", h)
	}
	show := th.ItemTextOrFail(id)
	digest := th.must("GET", "/v1/digest", nil)
	page := th.page("/items/" + id)
	for _, want := range named {
		for what, text := range map[string]string{"history": h, "show": show, "digest": digest, "page": page} {
			if !strings.Contains(text, want) {
				t.Errorf("%s doesn't name %q:\n%s", what, want, text)
			}
		}
	}
	if !strings.Contains(show, "Automatic continue: used") {
		t.Errorf("show:\n%s", show)
	}
	if !strings.Contains(digest, "Continued automatically") || !strings.Contains(digest, id) {
		t.Errorf("digest:\n%s", digest)
	}
	if !strings.Contains(page, "Automatic continue: used") {
		t.Errorf("the item's page doesn't say the allowance is used")
	}
}

// The second refusal by auto mode, here in the review turn, holds the item for the owner as
// before, and the inbox shows it.
func TestAutoContinueSecondRefusalHolds(t *testing.T) {
	th := newTestHub(t, "refuse-review")
	id := th.addItem(makeProject(t, true))
	it := th.waitStatus(id, StHeld)
	if !strings.Contains(it.HoldReason, "refused (auto mode classifier: Bash") {
		t.Fatalf("hold: %s", it.HoldReason)
	}
	th.mu.Lock()
	runs := th.runsOf(id)
	reviewRun := it.ReviewRun
	th.mu.Unlock()
	if it.AutoContinue == nil || it.AutoContinue.Run != runs[0].ID || runs[len(runs)-1].ID != reviewRun {
		t.Errorf("allowance %+v; review run %s; runs %d", it.AutoContinue, reviewRun, len(runs))
	}
	if inbox := th.InboxText(); !strings.Contains(inbox, id) || !strings.Contains(inbox, "is held") {
		t.Errorf("inbox:\n%s", inbox)
	}
	if s := th.ItemTextOrFail(id); !strings.Contains(s, "Automatic continue: used") {
		t.Errorf("show:\n%s", s)
	}
	if page := th.page("/"); !strings.Contains(page, "/ui/items/"+id+"/continue") {
		t.Error("the inbox page doesn't offer Continue for the held item")
	}
}

// The allowance is kept in the hub's state: after a restart, an item that used it is held on
// its next refusal.
func TestAutoContinueSurvivesRestart(t *testing.T) {
	out := t.TempDir()
	t.Setenv("FAKECLAUDE_MODE", "refuse") // refuses on every turn
	t.Setenv("FAKECLAUDE_OUT", out)
	dir := t.TempDir()
	start := func() (*testHub, func()) {
		h, err := New(Config{Dir: dir, Addr: "127.0.0.1:0", MaxWorkers: 2, Model: "fake",
			Claude: os.Args[0], Imgr: os.Args[0], RunTimeout: 30 * time.Second, ForceGuard: true})
		if err != nil {
			t.Fatal(err)
		}
		srv, err := h.Start()
		if err != nil {
			t.Fatal(err)
		}
		return &testHub{h, t, out}, func() { srv.Close(); h.Stop() }
	}
	th, stop := start()
	id := th.addItem(makeProject(t, true))
	th.waitStatus(id, StHeld)
	used := th.item(id).AutoContinue
	if used == nil {
		t.Fatal("the first refusal didn't use the allowance")
	}
	stop()

	th2, stop2 := start()
	t.Cleanup(stop2)
	if a := th2.item(id).AutoContinue; a == nil || a.Run != used.Run {
		t.Fatalf("after the restart, allowance %+v", a)
	}
	n := len(th2.runsList(id))
	th2.must("POST", "/v1/items/"+id+"/continue", nil)
	deadline := time.Now().Add(30 * time.Second)
	for len(th2.runsList(id)) == n && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	it := th2.waitStatus(id, StHeld)
	time.Sleep(2 * time.Second) // a scheduler tick: nothing more should run
	if got := len(th2.runsList(id)); got != n+1 || it.AutoContinue.Run != used.Run {
		t.Errorf("%d runs after the owner's continue (want %d); allowance %+v", got, n+1, it.AutoContinue)
	}
}

// Blocks by a deny rule, a safety check or a hook, a worker's question to the owner and a
// worker's blocked report are never continued automatically, with the allowance unused.
// Nor is a command guard block.
func TestAutoContinueNotForOtherHolds(t *testing.T) {
	for _, c := range []struct{ mode, status, hold string }{
		{"refuse-rule", StHeld, "refused (rule: Bash"},
		{"refuse-safety", StHeld, "refused (safety check: Bash"},
		{"refuse-hook", StHeld, "refused (unknown: Bash"},
		{"refuse-ask", StHeld, "question(s) from the worker also wait"},
		{"refuse-blocked", StHeld, "reported blocked"},
		{"guardblock", StHeld, "the command guard blocked"},
	} {
		t.Run(c.mode, func(t *testing.T) {
			th := newTestHub(t, c.mode)
			id := th.addItem(makeProject(t, true))
			it := th.waitStatus(id, c.status)
			time.Sleep(2 * time.Second) // a scheduler tick: nothing more should run
			it = th.item(id)
			if it.Status != c.status || !strings.Contains(it.HoldReason, c.hold) {
				t.Errorf("%s: %s", it.Status, it.HoldReason)
			}
			if it.AutoContinue != nil || len(th.resumes()) != 0 || len(th.runsList(id)) != 1 {
				t.Errorf("continued automatically: %+v, %d resumes", it.AutoContinue, len(th.resumes()))
			}
			if s := th.ItemTextOrFail(id); !strings.Contains(s, "Automatic continue: unused") {
				t.Errorf("show:\n%s", s)
			}
		})
	}
}

// Only every refusal being auto mode's lets the allowance be used; a run that also timed
// out, crashed or waits for files is held for that reason.
func TestAutoContinuableNeedsOnlyAutoModeRefusals(t *testing.T) {
	h := &Hub{st: &State{}}
	auto := Refusal{Tool: "Bash", Kind: "auto mode classifier", Input: "{}", Reason: "[x]"}
	pr := &proc{}
	for _, c := range []struct {
		name string
		r    Run
		it   Item
		got  bool
		open int
		want bool
	}{
		{"auto mode", Run{Refusals: []Refusal{auto}}, Item{}, true, 0, true},
		{"two by auto mode", Run{Refusals: []Refusal{auto, auto}}, Item{}, true, 0, true},
		{"used", Run{Refusals: []Refusal{auto}}, Item{AutoContinue: &AutoContinue{Run: "run-1"}}, true, 0, false},
		{"mixed", Run{Refusals: []Refusal{auto, {Kind: "rule"}}}, Item{}, true, 0, false},
		{"unknown kind", Run{Refusals: []Refusal{{Kind: "unknown"}}}, Item{}, true, 0, false},
		{"guard", Run{Refusals: []Refusal{auto}, GuardBlocks: []GuardBlock{{}}}, Item{}, true, 0, false},
		{"question", Run{Refusals: []Refusal{auto}}, Item{}, true, 1, false},
		{"blocked", Run{Refusals: []Refusal{auto}}, Item{ReportStatus: "blocked"}, true, 0, false},
		{"failed", Run{Refusals: []Refusal{auto}}, Item{ReportStatus: "failed"}, true, 0, false},
		{"crashed", Run{Refusals: []Refusal{auto}}, Item{}, false, 0, false},
		{"needs a file", Run{Refusals: []Refusal{auto}}, Item{NeedsHold: "x"}, true, 0, false},
		{"waits for files", Run{Refusals: []Refusal{auto}, StartedAt: "2026-01-01"}, Item{Waits: []*Wait{{Since: "2026-01-02"}}}, true, 0, false},
		{"waits to start", Run{Refusals: []Refusal{auto}}, Item{StartWaits: []*StartWait{{}}}, true, 0, false},
		{"none", Run{}, Item{}, true, 0, false},
	} {
		if got := h.autoContinuable(&c.r, &c.it, pr, c.got, c.open); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	pr.timeout.Store(true)
	if h.autoContinuable(&Run{Refusals: []Refusal{auto}}, &Item{}, pr, true, 0) {
		t.Error("timed out: continued")
	}
}

func (th *testHub) ItemTextOrFail(id string) string {
	th.t.Helper()
	s, err := th.ItemText(id)
	if err != nil {
		th.t.Fatal(err)
	}
	return s
}

func (th *testHub) runsList(id string) []*Run {
	th.mu.Lock()
	defer th.mu.Unlock()
	return th.runsOf(id)
}

// A commit task is a work item like any other: it has its own allowance, and imgr show, the
// item's page and the digest say whether it is used (R-QVRA, AF-50).
func TestAutoContinueShownForCommitTask(t *testing.T) {
	th := newTestHub(t, "noreport")
	th.must("POST", "/v1/projects", map[string]any{"path": makeProject(t, true), "name": "notes"})
	th.mu.Lock()
	ct := &Item{ID: "W-CTSK", Project: th.st.project("notes").ID, Title: "Commit the done items", Status: StHeld,
		HoldReason: "held for a test", CommitTask: true, CommitFor: []string{"W-DONE"}}
	th.st.Items = append(th.st.Items, ct)
	th.mu.Unlock()
	if s := th.ItemTextOrFail(ct.ID); !strings.Contains(s, "Automatic continue: unused") {
		t.Errorf("show, unused:\n%s", s)
	}
	if page := th.page("/items/" + ct.ID); !strings.Contains(page, "Automatic continue: unused") {
		t.Error("the commit task's page doesn't show its unused allowance")
	}
	th.mu.Lock()
	ct.AutoContinue = &AutoContinue{Run: "run-9", At: now(), Refusals: []Refusal{{Tool: "Bash", Kind: "auto mode classifier", Input: `{"command":"git push"}`, Reason: "[Unauthorized Access]"}}}
	th.mu.Unlock()
	show := th.ItemTextOrFail(ct.ID)
	page := th.page("/items/" + ct.ID)
	digest := th.must("GET", "/v1/digest", nil)
	for what, text := range map[string]string{"show": show, "page": page, "digest": digest} {
		if !strings.Contains(text, "run-9") || !strings.Contains(text, "[Unauthorized Access]") {
			t.Errorf("%s doesn't show the commit task's used allowance:\n%s", what, text)
		}
	}
	if !strings.Contains(show, "Automatic continue: used") || !strings.Contains(page, "Automatic continue: used") {
		t.Errorf("show or page doesn't say the allowance is used:\n%s", show)
	}
}
