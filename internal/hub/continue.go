package hub

import (
	"fmt"
	"strings"
)

// Continue lets a held item's worker carry on with no words from the owner (R-5XFT). Nothing
// is recorded as intent, nothing is committed and the steward isn't told: there are no
// owner's words to bring into the projections. The item's history says the owner let it go on.
func (h *Hub) Continue(id string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	it := h.st.item(id)
	if it == nil {
		return "", notFound("work item", id)
	}
	if it.Status != StHeld {
		return "", refuse(409, "%s is %s, not held; only a held item can be continued", it.ID, it.Status)
	}
	var waiting []string
	for _, q := range h.st.Questions {
		if q.Item == it.ID && q.Worker == it.Worker && q.Waiting() {
			waiting = append(waiting, q.ID)
		}
	}
	if len(waiting) > 0 {
		return "", refuse(409, "%s still waits for your answer to %s; answer it instead (imgr answer %s), "+
			"since an answer is how a question is settled", it.ID, strings.Join(waiting, ", "), waiting[0])
	}

	reason := it.HoldReason
	var b strings.Builder
	fmt.Fprintf(&b, "The work stopped (%s).\n\nThe owner lets you carry on, with no new instructions.\n", reason)
	if runs := h.runsOf(it.ID); len(runs) > 0 {
		switch last := runs[len(runs)-1]; last.Outcome {
		case "guard block", "refused":
			what := "the refused tool call"
			if last.Outcome == "guard block" {
				what = "the command the guard blocked"
			}
			fmt.Fprintf(&b, "\nThe block stands: don't run %s again, and don't run it, or anything that gets around it, "+
				"another way. If the work can't go on without it, report that with `imgr report --status blocked`.\n", what)
		}
	}
	b.WriteString(h.overturnsFor(it))
	fmt.Fprintf(&b, "\nCarry on with work item %s.", it.ID)

	w := h.st.worker(it.Worker)
	if w == nil || w.SessionID == "" || w.Runs == 0 {
		it.Pending = "" // nothing to resume: a fresh worker starts with the goal packet
	} else {
		it.Pending = wrapHub(b.String())
	}
	// No new words from the owner: it waits for the quota throttle like any run (R-S53C).
	it.Status, it.HoldReason, it.AnswerDue = StReady, "", false
	it.ReportStatus, it.Report = "", ""
	h.st.log(it.ID, "the owner let it continue, with no new instructions (nothing recorded as intent); it was held because: "+oneLine(reason, 300))
	h.changed()
	h.poke()
	return fmt.Sprintf("%s continues with no new instructions; nothing was recorded as intent. The worker resumes when a slot is free.", it.ID), nil
}
