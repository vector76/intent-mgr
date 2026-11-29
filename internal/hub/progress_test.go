package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The progress line on a work item's page (R-SP29, W-EWEG): the steps an item goes through,
// the current one, and any pause there, worked out from its state.

// progress builds the item's page as the UI does and returns its progress line.
func progress(t *testing.T, h *Hub, id string) *Progress {
	t.Helper()
	p, ok := h.buildPage("item", id)
	if !ok || p.Progress == nil {
		t.Fatalf("no progress line for %s", id)
	}
	return p.Progress
}

// line writes the line as "key:state" for each step, with the pause after a bar.
func line(pr *Progress) string {
	var parts []string
	for _, s := range pr.Steps {
		parts = append(parts, s.Key+":"+s.State)
	}
	out := strings.Join(parts, " ")
	if pr.Pause != nil {
		out += " | " + pr.Pause.Kind + " " + pr.Pause.Class()
	}
	return out
}

func wantLine(t *testing.T, what string, pr *Progress, want string) {
	t.Helper()
	if got := line(pr); got != want {
		t.Errorf("%s:\n got  %s\n want %s", what, got, want)
	}
}

// commitsEach makes the hub's test project a git repository that commits each item, with an
// intent-kit to audit against.
func commitsEach(t *testing.T, h *Hub) {
	t.Helper()
	dir := h.st.Projects[0].Path
	if _, err := git(dir, "init"); err != nil {
		t.Skip("git is not available: ", err)
	}
	os.MkdirAll(filepath.Join(dir, "intent-kit", "plan"), 0o700)
}

func TestProgressProposedAndApproved(t *testing.T) {
	h := waitHub(t, "W-AAAA", "W-BBBB")
	commitsEach(t, h)
	a := h.st.item("W-AAAA")
	a.Status, a.Worker = StProposed, ""
	wantLine(t, "proposed", progress(t, h, "W-AAAA"),
		"proposed:current approved:ahead files:ahead work:ahead review:ahead audit:ahead commit:ahead done:ahead")
	// Approved and waiting for a slot: the worker's estimate is next.
	b := h.st.item("W-BBBB")
	b.Status, b.ApprovedAt = StReady, now()
	wantLine(t, "approved, ready", progress(t, h, "W-BBBB"),
		"proposed:passed approved:passed files:current work:ahead review:ahead audit:ahead commit:ahead done:ahead")
	b.Status, b.GoAhead = StRunning, true
	wantLine(t, "working", progress(t, h, "W-BBBB"),
		"proposed:passed approved:passed files:passed work:current review:ahead audit:ahead commit:ahead done:ahead")
	b.ReviewRun = "run-9"
	wantLine(t, "in review", progress(t, h, "W-BBBB"),
		"proposed:passed approved:passed files:passed work:passed review:current audit:ahead commit:ahead done:ahead")
	b.CommitDue, b.Audit = true, "AU-1"
	wantLine(t, "commit turn due", progress(t, h, "W-BBBB"),
		"proposed:passed approved:passed files:passed work:passed review:passed audit:passed commit:current done:ahead")
}

// A project that commits by hand has no commit step, and one with no intent-kit no audit.
func TestProgressSkipsWhatTheHubSkips(t *testing.T) {
	h := expectHub(t, "W-AAAA")
	a := h.st.item("W-AAAA")
	a.GoAhead = true
	wantLine(t, "no git, no kit", progress(t, h, "W-AAAA"),
		"proposed:passed approved:passed files:passed work:current review:ahead done:ahead")
	commitsEach(t, h)
	h.st.Projects[0].CommitByHand = true
	wantLine(t, "commits by hand", progress(t, h, "W-AAAA"),
		"proposed:passed approved:passed files:passed work:current review:ahead audit:ahead done:ahead")
	// A commit task: started by the owner, its work is the commit.
	h.st.Items = append(h.st.Items, &Item{ID: "W-TASK", Project: "P-1", Title: "commit", CommitTask: true, Status: StRunning, ApprovedAt: now()})
	wantLine(t, "commit task", progress(t, h, "W-TASK"), "approved:passed commit:current done:ahead")
}

func TestProgressAuditFixTurn(t *testing.T) {
	h := expectHub(t, "W-AAAA")
	commitsEach(t, h)
	a := h.st.item("W-AAAA")
	a.GoAhead, a.ReviewRun, a.Audit = true, "run-2", "AU-1"
	pr := progress(t, h, "W-AAAA")
	if s := pr.Steps[pr.At]; s.Key != PsAudit || s.Note != "" {
		t.Errorf("during the audit: %+v", s)
	}
	a.AuditFixDue = true
	pr = progress(t, h, "W-AAAA")
	if s := pr.Steps[pr.At]; s.Key != PsAudit || s.State != PsCurrent || s.Note != "with its fix turn" {
		t.Errorf("fix turn due: %+v", s)
	}
	a.AuditFixDue, a.AuditFixRun = false, "run-4"
	pr = progress(t, h, "W-AAAA")
	if s := pr.Steps[pr.At]; s.Key != PsAudit || s.Note != "with its fix turn" {
		t.Errorf("fix turn running: %+v", s)
	}
	mustHave(t, "the item page", prItemPage(h, "W-AAAA"), "with its fix turn")
}

// Waiting to start pauses at the estimate and goes on by itself.
func TestProgressWaitingToStart(t *testing.T) {
	h := expectHub(t, "W-AAAA", "W-BBBB")
	ok(t)(h.expectReserve("w-aaaa", []string{"x.go"}, ""))
	ok(t)(h.Expect("w-bbbb", []string{"x.go", "y.go"}))
	h.runEnds(t, "W-BBBB")
	if s := h.status("W-BBBB"); s != StWaiting {
		t.Fatalf("W-BBBB is %s", s)
	}
	pr := progress(t, h, "W-BBBB")
	wantLine(t, "waiting to start", pr, "proposed:passed approved:passed files:current work:ahead review:ahead done:ahead | waiting self")
	if !strings.Contains(pr.Pause.Reason, "W-AAAA") || pr.Pause.Says() != "goes on by itself" {
		t.Errorf("the pause's reason: %+v", pr.Pause)
	}
	page := prItemPage(h, "W-BBBB")
	mustHave(t, "the item page", page, `class="progress p-self"`, `<div class="pause self" style="margin-left:41.67%"><b>waiting</b>, goes on by itself: `)
}

// Blocked on files another worker holds goes on by itself, at the work step.
func TestProgressBlocked(t *testing.T) {
	h := waitHub(t, "W-AAAA", "W-BBBB")
	ok(t)(h.expectReserve("w-aaaa", []string{"a.go"}, "mine"))
	h.st.item("W-BBBB").GoAhead, h.st.item("W-BBBB").ApprovedAt = true, now()
	ok(t)(h.Wait("w-bbbb", []string{"a.go"}, ""))
	h.testRunEnds(t, "W-BBBB")
	pr := progress(t, h, "W-BBBB")
	wantLine(t, "blocked", pr, "proposed:passed approved:passed files:passed work:current review:ahead done:ahead | blocked self")
	if !strings.Contains(pr.Pause.Reason, "a.go") || !strings.Contains(pr.Pause.Reason, "w-aaaa") {
		t.Errorf("the pause's reason: %q", pr.Pause.Reason)
	}
}

// Parked and held need the owner, with the question or the hold reason.
func TestProgressParkedAndHeld(t *testing.T) {
	h := waitHub(t, "W-AAAA", "W-BBBB")
	a := h.st.item("W-AAAA")
	a.Status, a.GoAhead, a.ApprovedAt, a.ReviewRun = StParked, true, now(), "run-3"
	h.st.Questions = append(h.st.Questions, &Question{ID: "Q-1", Item: "W-AAAA", Text: "Which colour for the dots?"})
	pr := progress(t, h, "W-AAAA")
	wantLine(t, "parked", pr, "proposed:passed approved:passed files:passed work:passed review:current done:ahead | parked owner")
	if pr.Pause.Reason != "Q-1: Which colour for the dots?" || pr.Pause.Says() != "needs you" {
		t.Errorf("parked: %+v", pr.Pause)
	}
	// The review is in the right half: the branch goes leftwards.
	mustHave(t, "the item page", prItemPage(h, "W-AAAA"), `class="progress p-owner"`, `<div class="pause owner right" style="margin-right:25.00%"><b>parked</b>, needs you: Q-1: Which colour for the dots?</div>`)
	b := h.st.item("W-BBBB")
	b.Status, b.ApprovedAt, b.HoldReason = StHeld, now(), "refused: auto mode refused a tool call "+strings.Repeat("x", 300)
	pr = progress(t, h, "W-BBBB")
	wantLine(t, "held", pr, "proposed:passed approved:passed files:current work:ahead review:ahead done:ahead | held owner")
	if !strings.HasPrefix(pr.Pause.Reason, "refused: auto mode") || len([]rune(pr.Pause.Reason)) > progressReasonMax+3 {
		t.Errorf("held reason not shortened: %q", pr.Pause.Reason)
	}
}

// A done item has every step passed; one that failed, stopped or was dropped ends where it did.
func TestProgressEnded(t *testing.T) {
	h := waitHub(t, "W-DONE", "W-FAIL", "W-STOP", "W-DROP", "W-COMM")
	commitsEach(t, h)
	d := h.st.item("W-DONE")
	d.Status, d.ApprovedAt, d.GoAhead, d.ReviewRun, d.EndedAt = StDone, now(), true, "run-2", now()
	wantLine(t, "done without audit or commit", progress(t, h, "W-DONE"),
		"proposed:passed approved:passed files:passed work:passed review:passed done:passed")
	c := h.st.item("W-COMM")
	c.Status, c.ApprovedAt, c.GoAhead, c.ReviewRun, c.Audit, c.CommitRun = StDone, now(), true, "run-2", "AU-1", "run-5"
	wantLine(t, "done with audit and commit", progress(t, h, "W-COMM"),
		"proposed:passed approved:passed files:passed work:passed review:passed audit:passed commit:passed done:passed")
	f := h.st.item("W-FAIL")
	f.Status, f.ApprovedAt, f.GoAhead, f.Report = StFailed, now(), true, "it can't be done as asked"
	pr := progress(t, h, "W-FAIL")
	wantLine(t, "failed", pr, "proposed:passed approved:passed files:passed work:ended | failed ended")
	if pr.Pause.Reason != "it can't be done as asked" || pr.Pause.Says() != "ended here" {
		t.Errorf("failed: %+v", pr.Pause)
	}
	s := h.st.item("W-STOP")
	s.Status, s.ApprovedAt = StStopped, now()
	wantLine(t, "stopped", progress(t, h, "W-STOP"), "proposed:passed approved:passed files:ended | stopped ended")
	dr := h.st.item("W-DROP")
	dr.Status = StDropped
	wantLine(t, "dropped", progress(t, h, "W-DROP"), "proposed:ended | dropped ended")
	mustHave(t, "the dropped item's page", prItemPage(h, "W-DROP"), `<b>dropped</b>, ended here`)
}

// The line is on the item's page, near the top, and not on the inbox.
func TestProgressOnItemPageOnly(t *testing.T) {
	h := waitHub(t, "W-AAAA")
	h.st.item("W-AAAA").Status = StHeld
	page := prItemPage(h, "W-AAAA")
	i, j := strings.Index(page, `data-part="progress"`), strings.Index(page, "<h2>Goal</h2>")
	if i < 0 || j < 0 || i > j {
		t.Errorf("the progress line isn't near the top of the item page (at %d, goal at %d)", i, j)
	}
	for _, l := range []string{"Proposed", "Approved", "Files checked", "Work", "Review", "Done"} {
		mustHave(t, "the item page", page, `<span class="lbl">`+l+`</span>`)
	}
	if home := prInbox(h); strings.Contains(home, `data-part="progress"`) || strings.Contains(home, `class="psteps"`) {
		t.Errorf("the inbox shows a progress line")
	}
}
