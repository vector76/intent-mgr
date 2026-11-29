package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The owner's review prompt is I-25ZF's words exactly, where the kit's log is at hand.
func TestReviewPromptIsTheOwnersWords(t *testing.T) {
	ents, _ := filepath.Glob(filepath.Join("..", "..", "intent-kit", "intent", "log", "I-25ZF-*.md"))
	if len(ents) == 0 {
		t.Skip("I-25ZF isn't in this checkout")
	}
	data, err := os.ReadFile(ents[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"`+ReviewPrompt+`"`) {
		t.Fatalf("ReviewPrompt isn't I-25ZF's words: %q", ReviewPrompt)
	}
}

// Checks 1, 3 and 4: the first done gets the review turn in the same session, exactly the
// owner's prompt, once; the done after it ends the item, and both reports are kept.
func TestReviewTurnAfterFirstDone(t *testing.T) {
	th := newTestHub(t, "review")
	id := th.addItem(makeProject(t, true))
	done := th.waitStatus(id, StDone)

	if starts := th.messages("start"); len(starts) != 1 {
		t.Fatalf("%d fresh starts", len(starts))
	}
	res := th.messages("resume")
	if len(res) != 1 || res[0] != ReviewTurn {
		t.Fatalf("resumes: %q", res)
	}
	// W-7MY8 check 2: the owner's prompt exactly, then the hub's line on its own.
	owner, hub, ok := strings.Cut(res[0], "\n\n")
	if !ok || owner != ReviewPrompt || !strings.HasPrefix(hub, "From the hub: ") || !strings.Contains(hub, "imgr report") {
		t.Fatalf("review turn: %q", res[0])
	}
	th.mu.Lock()
	runs := th.runsOf(id)
	th.mu.Unlock()
	// then the item's audit (R-H0WT): its own run, with no finding about the item here
	if len(runs) != 3 || runs[0].Outcome != "done, review next" || runs[1].Kind != "resume" || runs[1].Worker != runs[0].Worker ||
		runs[1].Outcome != "done, audit next" || runs[2].Kind != "audit" || runs[2].Worker == runs[0].Worker {
		t.Fatalf("runs: %+v", runs)
	}
	if done.ReviewRun != runs[1].ID || done.ReviewDue {
		t.Errorf("review run %q, due %v", done.ReviewRun, done.ReviewDue)
	}
	if done.FirstReportStatus != "done" || done.FirstReport != "First pass." || done.Report != "Reviewed: nothing to fix." {
		t.Errorf("reports: %q %q / %q", done.FirstReportStatus, done.FirstReport, done.Report)
	}
	if h := th.history(id); !strings.Contains(h, runs[1].ID+": review turn sent") {
		t.Errorf("history:\n%s", h)
	}
	show := th.must("GET", "/v1/items/"+id, nil)
	for _, want := range []string{"Report before the review (done):\n  First pass.", "Review turn sent in " + runs[1].ID,
		"Report after the review (done):\n  Reviewed: nothing to fix."} {
		if !strings.Contains(show, want) {
			t.Errorf("imgr show lacks %q:\n%s", want, show)
		}
	}
	page := th.page("/items/" + id)
	for _, want := range []string{"Report before the review (done)", "First pass.", "Review turn sent in", "Report after the review (done)", "Reviewed: nothing to fix."} {
		if !strings.Contains(page, want) {
			t.Errorf("item page lacks %q", want)
		}
	}
}

// Checks 2 and 3: after the review turn, blocked holds the item as today; once the owner
// lets it go on, the next done ends it with no second review turn.
func TestReviewThenBlockedThenDone(t *testing.T) {
	th := newTestHub(t, "reviewblocked")
	id := th.addItem(makeProject(t, true))
	held := th.waitStatus(id, StHeld)
	if !strings.Contains(held.HoldReason, "the worker reported it is blocked: The review found a bug") {
		t.Fatalf("hold: %s", held.HoldReason)
	}
	if held.FirstReport != "First pass." {
		t.Errorf("first report: %q", held.FirstReport)
	}
	th.must("POST", "/v1/items/"+id+"/continue", nil)
	done := th.waitStatus(id, StDone)
	if done.Report != "Fixed after the reply." {
		t.Errorf("report: %q", done.Report)
	}
	n := 0
	for _, m := range th.messages("resume") {
		if m == ReviewTurn {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d review turns", n)
	}
	if c := strings.Count(th.history(id), "review turn sent"); c != 1 {
		t.Errorf("history says the review turn was sent %d times", c)
	}
}

// W-7MY8 check 3: the history shows both reports, the review turn between them, and the
// item ends done on the second.
func TestReviewHistoryShowsBothReports(t *testing.T) {
	th := newTestHub(t, "review")
	id := th.addItem(makeProject(t, true))
	th.waitStatus(id, StDone)
	h := th.history(id)
	first, review, second := strings.Index(h, "reported done"), strings.Index(h, "review turn sent"), strings.LastIndex(h, "reported done")
	if strings.Count(h, "reported done") != 2 || !(first < review && review < second) {
		t.Errorf("history:\n%s", h)
	}
}

// W-7MY8 check 4: a review turn that ends without a report is held as "no report", not
// taken as done from the report before it.
func TestReviewWithoutReportIsHeld(t *testing.T) {
	th := newTestHub(t, "reviewnoreport")
	id := th.addItem(makeProject(t, true))
	it := th.waitStatus(id, StHeld)
	if !strings.Contains(it.HoldReason, "the run ended without a report") {
		t.Fatalf("hold: %s", it.HoldReason)
	}
	if it.FirstReport != "First pass." || it.Report != "" {
		t.Errorf("reports: %q / %q", it.FirstReport, it.Report)
	}
}

// W-7MY8 check 1: the goal packet says a review prompt follows the first done report and
// that the worker reports again after it.
func TestPacketTellsWorkerToReportAfterReview(t *testing.T) {
	for _, want := range []string{"After your first done report", "review prompt from the owner", "report again with `imgr report --status done`", "\"no report\""} {
		if !strings.Contains(packetRules, want) {
			t.Errorf("packet rules lack %q", want)
		}
	}
}

// Check 2: a failed report after the review ends the item as failed.
func TestReviewThenFailed(t *testing.T) {
	th := newTestHub(t, "reviewfailed")
	id := th.addItem(makeProject(t, true))
	it := th.waitStatus(id, StFailed)
	if it.Report != "The review showed it can't be done as asked." {
		t.Errorf("report: %q", it.Report)
	}
}

// Check 2: a guard block during the review holds the item, even though the worker then
// reported done.
func TestReviewThenGuardBlock(t *testing.T) {
	th := newTestHub(t, "reviewguard")
	id := th.addItem(makeProject(t, true))
	it := th.waitStatus(id, StHeld)
	if !strings.Contains(it.HoldReason, "the command guard blocked") || !strings.Contains(it.HoldReason, "reported done: Reviewed; cleaned up another way.") {
		t.Fatalf("hold: %s", it.HoldReason)
	}
}

// Check 5: the steward's runs get no review turn.
func TestStewardGetsNoReviewTurn(t *testing.T) {
	th := newTestHub(t, "review")
	root := makeProject(t, true)
	id := th.addItem(root)
	th.waitStatus(id, StDone)
	m := strings.Fields(th.must("POST", "/v1/chat", map[string]any{"project": "notes", "text": "I want an export."}))[0]
	th.waitReply(m)
	for _, kind := range []string{"steward-start", "steward-resume"} {
		for _, msg := range th.messages(kind) {
			if strings.Contains(msg, ReviewPrompt) {
				t.Errorf("a steward turn carries the review prompt: %q", msg)
			}
		}
	}
	th.mu.Lock()
	defer th.mu.Unlock()
	for _, r := range th.st.Runs {
		if r.Item == "" && strings.Contains(r.Outcome, "review") {
			t.Errorf("steward run %s: %s", r.ID, r.Outcome)
		}
	}
}
