package hub

import "fmt"

// Every worker reviews its own work before its item counts as done (R-KA7S). When a
// worker first reports done and its run ends, the hub doesn't end the item: it resumes the
// same session with one more turn: the owner's review prompt, word for word (I-25ZF), sent
// by the hub (I-BBGK), then a separate line from the hub asking for a new report. The
// worker's report after that turn settles the item as usual; a turn that ends without one
// is held as "no report", never taken as done from the earlier report. The turn is sent
// once per item, so it can't loop.

// ReviewPrompt is the owner's review prompt from I-25ZF, exactly as written (the double
// spaces are theirs). It is sent as it is, not wrapped or merged with the hub's words.
const ReviewPrompt = "Check the code for any mistakes or if there is a better way.  There's not necessarily anything wrong, so don't invent problems.  If you find any issues, fix them."

// ReviewHubLine is the hub's own line after the owner's prompt, labelled as the hub's.
const ReviewHubLine = "From the hub: when you've finished the review, report again with `imgr report --status done` (or blocked or failed), saying what the review found and what you changed. Your item ends only on that new report."

// ReviewTurn is the whole review turn's message: the owner's prompt, unchanged, then the
// hub's line in a paragraph of its own.
const ReviewTurn = ReviewPrompt + "\n\n" + ReviewHubLine

// sendReview queues the review turn for an item whose worker first reported done in run r,
// keeping that report so both are shown. Callers hold h.mu. launch sends it and records the
// run that did.
func (h *Hub) sendReview(r *Run, it *Item, w *Worker) {
	r.Outcome, r.Detail = "done, review next", oneLine(it.Report, 200)
	it.FirstReportStatus, it.FirstReport = it.ReportStatus, it.Report
	it.ReviewDue = true
	it.Pending = ReviewTurn
	it.Status = StReady
	w.State = WParked
	h.st.log(it.ID, fmt.Sprintf("%s done; the review turn (the owner's prompt, I-25ZF) goes to %s next", r.ID, w.Name))
}
