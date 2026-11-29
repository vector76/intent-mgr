package hub

import (
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"strings"
)

// The progress line near the top of a work item's page (R-SP29, I-VYT7): the whole process as
// a row of dots, like a delivery tracker, and where the item is in it. It is worked out from
// the item's state, runs and history as the hub keeps them, and drawn by item.html in HTML and
// CSS, so it changes when the page does. The inbox doesn't show it.

// The steps, in order.
const (
	PsProposed = "proposed"
	PsApproved = "approved"
	PsFiles    = "files"
	PsWork     = "work"
	PsReview   = "review"
	PsAudit    = "audit"
	PsCommit   = "commit"
	PsDone     = "done"
)

var progressLabels = map[string]string{
	PsProposed: "Proposed", PsApproved: "Approved", PsFiles: "Files checked", PsWork: "Work",
	PsReview: "Review", PsAudit: "Audit", PsCommit: "Commit", PsDone: "Done",
}

var progressOrder = []string{PsProposed, PsApproved, PsFiles, PsWork, PsReview, PsAudit, PsCommit, PsDone}

// The state of a step on the line.
const (
	PsPassed  = "passed"
	PsCurrent = "current"
	PsAhead   = "ahead"
	PsEnded   = "ended" // where a failed, stopped or dropped item ended
)

// ProgressStep is one dot on the line.
type ProgressStep struct {
	Key, Label string
	State      string // PsPassed, PsCurrent, PsAhead or PsEnded
	Note       string // a word under the label: the audit's fix turn, when it has one
}

// ProgressPause hangs off the current dot: a pause at that step, or the end of an item that
// ended there.
type ProgressPause struct {
	Kind       string // waiting, blocked, parked, held; or failed, stopped, dropped for an ended item
	Reason     string // the reason the hub has, shortened
	NeedsOwner bool   // it won't go on without the owner (parked, held, or a wait that is stuck)
}

// Progress is the whole line.
type Progress struct {
	Steps []ProgressStep
	At    int            // the index of the current (or ended) step; len(Steps)-1 when done
	Pause *ProgressPause // nil when the item isn't paused or ended short of done
	Done  bool
}

// Class is the pause's style: by itself (amber), needs the owner (red), or ended.
func (p *ProgressPause) Class() string {
	switch {
	case p.Kind == StFailed || p.Kind == StStopped || p.Kind == StDropped:
		return "ended"
	case p.NeedsOwner:
		return "owner"
	}
	return "self"
}

// Says is the words after the pause's name: whether it goes on by itself.
func (p *ProgressPause) Says() string {
	switch p.Class() {
	case "ended":
		return "ended here"
	case "owner":
		return "needs you"
	}
	return "goes on by itself"
}

// PauseStyle places the pause's branch under the current dot: from the dot rightwards in the
// line's left half, leftwards in its right half, so its reason has room. Each step takes an
// equal share of the width, so the dot is at the middle of its share.
func (pr *Progress) PauseStyle() template.CSS {
	n := len(pr.Steps)
	if n == 0 {
		return ""
	}
	if pr.At*2 < n {
		return template.CSS(fmt.Sprintf("margin-left:%.2f%%", (float64(pr.At)+0.5)*100/float64(n)))
	}
	return template.CSS(fmt.Sprintf("margin-right:%.2f%%", (float64(n-pr.At)-0.5)*100/float64(n)))
}

// PauseRight says the pause's branch goes leftwards from the dot (the dot is in the right half).
func (pr *Progress) PauseRight() bool { return pr.At*2 >= len(pr.Steps) }

// progressReasonMax is how long a pause's reason may be on the line; the full text is in the
// cards below it.
const progressReasonMax = 160

// reachedStep is the step the item is at, or ended at, from what the hub has recorded of it,
// whatever its status.
func reachedStep(it *Item) string {
	switch {
	case it.ApprovedAt == "" && !it.isCommitTask():
		return PsProposed
	case it.isCommitTask():
		return PsCommit // a commit task's work is the commit
	case it.CommitDue || it.CommitRun != "":
		return PsCommit
	case it.Audit != "":
		return PsAudit
	case it.ReviewDue || it.ReviewRun != "" || it.FirstReport != "":
		return PsReview
	case it.GoAhead:
		return PsWork
	}
	return PsFiles
}

// progressSteps are the steps the item goes through, as the hub does it for its project and
// kind. Callers hold h.mu.
func (h *Hub) progressSteps(it *Item) []string {
	p := h.st.project(it.Project)
	if it.isCommitTask() {
		// The owner starts a commit task directly, approved: it has no proposal, no estimate, and
		// no review, audit or commit turn of its own; its work is the commit (commit.go, R-8HK1).
		return []string{PsApproved, PsCommit, PsDone}
	}
	audit := it.Audit != "" || (!it.Ended() && p != nil && auditable(p))
	commit := it.CommitDue || it.CommitRun != "" || (!it.Ended() && p != nil && commitPerItem(p) && inGitTree(p.Path))
	var out []string
	for _, s := range progressOrder {
		if (s == PsAudit && !audit) || (s == PsCommit && !commit) {
			continue
		}
		out = append(out, s)
	}
	return out
}

// inGitTree says whether root is inside a git work tree: it or a folder above it has a .git
// (a folder, or a file in a worktree). It stands in for isGitRepo on the item page, which is
// built under h.mu on every live update, so it runs no git process.
func inGitTree(root string) bool {
	dir, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
}

// progressOf works out the item's progress line. Callers hold h.mu; ui is the item as the
// page shows it (its waits worked out by mkItem).
func (h *Hub) progressOf(ui *uiItem) *Progress {
	it := &ui.Item
	keys := h.progressSteps(it)
	at := len(keys) - 1
	if it.Status != StDone {
		reached := reachedStep(it)
		at = 0
		for i, k := range keys {
			if k == reached {
				at = i
			}
		}
	}
	pr := &Progress{At: at, Done: it.Status == StDone}
	ended := it.Ended() && !pr.Done
	if ended {
		keys = keys[:at+1] // an item that ended short of done shows the line up to where it ended
	}
	for i, k := range keys {
		s := ProgressStep{Key: k, Label: progressLabels[k]}
		switch {
		case pr.Done || i < at:
			s.State = PsPassed
		case i == at && ended:
			s.State = PsEnded
		case i == at:
			s.State = PsCurrent
		default:
			s.State = PsAhead
		}
		if k == PsAudit && (it.AuditFixDue || it.AuditFixRun != "") {
			s.Note = "with its fix turn"
		}
		pr.Steps = append(pr.Steps, s)
	}
	if ended {
		reason := ""
		if it.Status == StFailed {
			reason = it.Report
		}
		pr.Pause = &ProgressPause{Kind: it.Status, Reason: oneLine(reason, progressReasonMax)}
	} else if !pr.Done {
		pr.Pause = h.progressPause(ui)
	}
	return pr
}

// progressPause is the pause the item is in at its current step, if any, with the reason the
// hub already has. Callers hold h.mu.
func (h *Hub) progressPause(ui *uiItem) *ProgressPause {
	it := &ui.Item
	short := func(s string) string { return oneLine(s, progressReasonMax) }
	switch it.Status {
	case StWaiting:
		// A wait to start goes on by itself, unless what it waits for won't end without the
		// owner (a prerequisite that will never be committed, or files held by an item that
		// waits for them: R-R7KW).
		if ui.PrereqStuck != "" {
			return &ProgressPause{Kind: StWaiting, Reason: short("a prerequisite will never be committed: " + ui.PrereqStuck), NeedsOwner: true}
		}
		if ui.StartStuck != "" {
			return &ProgressPause{Kind: StWaiting, Reason: short(ui.StartStuck), NeedsOwner: true}
		}
		return &ProgressPause{Kind: StWaiting, Reason: short(ui.StartWait)}
	case StBlocked:
		if ui.Deadlock != "" {
			return &ProgressPause{Kind: StBlocked, Reason: short("deadlock: " + ui.Deadlock), NeedsOwner: true}
		}
		var texts []string
		for _, v := range ui.WaitsFor {
			texts = append(texts, v.Text)
		}
		return &ProgressPause{Kind: StBlocked, Reason: short(strings.Join(texts, "; ")), NeedsOwner: ui.NeedsOwner}
	case StParked:
		var qs []string
		for _, q := range h.st.Questions {
			if q.Item == it.ID && q.Waiting() {
				qs = append(qs, q.ID+": "+q.Text)
			}
		}
		reason := "a question waits for your answer"
		if len(qs) > 0 {
			reason = strings.Join(qs, "; ")
		}
		return &ProgressPause{Kind: StParked, Reason: short(reason), NeedsOwner: true}
	case StHeld:
		return &ProgressPause{Kind: StHeld, Reason: short(it.HoldReason), NeedsOwner: true}
	}
	return nil
}
