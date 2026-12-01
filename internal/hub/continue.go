package hub

import (
	"fmt"
	"strings"
)

// Continue (also an empty reply) lets a held item's worker carry on with no words from the owner (R-5XFT). Nothing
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

	reason := h.continueHeld(it)
	h.st.log(it.ID, "the owner let it continue, with no new instructions (nothing recorded as intent); it was held because: "+oneLine(reason, 300))
	h.changed()
	h.poke()
	return fmt.Sprintf("%s continues with no new instructions; nothing was recorded as intent. The worker resumes when a slot is free.", it.ID), nil
}

// continueHeld sends a held item's worker on with the words the owner's Continue sends: no
// new instructions, and, after a refused call or a guard block, that the block stands
// (R-5XFT, R-SP1X). It never says to try again. The owner's Continue and the automatic
// continue (R-QVRA) both go through it. It returns the reason the item was held. Callers
// hold h.mu.
func (h *Hub) continueHeld(it *Item) string {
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
	it.HoldFull, it.HoldOf = "", ""
	return reason
}

// autoContinuable says whether a run's refusals may use the item's one automatic continue
// (R-QVRA): the allowance is unused, and the run would be held only because Claude's auto
// mode refused tool calls. Every refusal must be the auto-mode classifier's, as the
// permission_denied event says (E-E79Q); one whose kind can't be told (a hook's, seen only in
// permission_denials), a deny rule's, a safety check's or the command guard's is never
// continued automatically. Nor is a run that had a guard block, left a question for the
// owner, reported blocked or failed, timed out, crashed, needs a file that would deadlock, or made the
// item wait for files or to start: each of those holds it, or parks it, for another reason.
// Callers hold h.mu.
func (h *Hub) autoContinuable(r *Run, it *Item, pr *proc, gotResult bool, open int) bool {
	if it.AutoContinue != nil || len(r.Refusals) == 0 || len(r.GuardBlocks) > 0 || open > 0 {
		return false
	}
	for _, f := range r.Refusals {
		if f.Kind != "auto mode classifier" {
			return false
		}
	}
	if !gotResult || (pr != nil && pr.timeout.Load()) || it.NeedsHold != "" || it.ReportStatus == "blocked" || it.ReportStatus == "failed" {
		return false
	}
	if !it.GoAhead && len(it.StartWaits) > 0 {
		return false
	}
	for _, x := range it.Waits {
		if x.Since >= r.StartedAt {
			return false
		}
	}
	return true
}

// autoContinue uses the item's one automatic continue on a run that was just held for auto
// mode's refusals (R-QVRA): the worker goes on exactly as after the owner's Continue, with
// the same words, and nothing is recorded as intent. The item's history says so, naming each
// refused call and the reason given. Callers hold h.mu.
func (h *Hub) autoContinue(r *Run, it *Item) {
	it.AutoContinue = &AutoContinue{Run: r.ID, At: now(), Refusals: append([]Refusal(nil), r.Refusals...)}
	h.continueHeld(it)
	r.Detail += "; continued automatically, the item's one automatic continue"
	h.st.log(it.ID, r.ID+" continued automatically, with no new instructions (nothing recorded as intent), "+
		"using the item's one automatic continue for a refusal by auto mode: "+refusalsText(r.Refusals)+
		". The next refusal holds it for the owner.")
}

// refusalsText names refused tool calls and the reasons given, on one line.
func refusalsText(rs []Refusal) string {
	var parts []string
	for _, f := range rs {
		s := f.Tool + " " + oneLine(f.Input, 200)
		if f.Reason != "" {
			s += " (reason given: " + oneLine(f.Reason, 200) + ")"
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, "; ")
}
