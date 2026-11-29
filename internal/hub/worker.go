package hub

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The worker's side: what a worker can do through the client. Each takes the calling
// worker's name, as the hub found it from the worker's token.

// activeWorker returns the worker and its item, refusing a worker whose item has ended.
func (h *Hub) activeWorker(name string) (*Worker, *Item, error) {
	w := h.st.worker(name)
	if w == nil {
		return nil, nil, refuse(403, "unknown worker %s", name)
	}
	it := h.st.item(w.Item)
	if it == nil || w.State == WEnded || it.Ended() {
		return nil, nil, refuse(409, "your work item has ended; there is nothing more to do")
	}
	return w, it, nil
}

func (h *Hub) currentRun(w *Worker) string {
	for i := len(h.st.Runs) - 1; i >= 0; i-- {
		if h.st.Runs[i].Worker == w.Name {
			return h.st.Runs[i].ID
		}
	}
	return ""
}

func (h *Hub) Ask(worker, text, rec string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", refuse(400, "the question is empty")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	w, it, err := h.activeWorker(worker)
	if err != nil {
		return "", err
	}
	q := &Question{ID: h.st.next("Q"), Item: it.ID, Worker: w.Name, Run: h.currentRun(w), Text: text,
		Recommendation: rec, AskedAt: now()}
	h.st.Questions = append(h.st.Questions, q)
	h.st.log(it.ID, q.ID+" asked by "+w.Name)
	h.tellStewardQuestion(it, q)
	h.changed()
	return fmt.Sprintf("Question %s recorded. The owner will answer it; that may take hours.\n"+
		"Stop now: end your turn without doing more on work item %s that depends on the answer. "+
		"If part of the work doesn't depend on it and is done, say so with: imgr report --status blocked. "+
		"You will be started again with the owner's answer.", q.ID, it.ID), nil
}

func (h *Hub) ProposeDecision(worker, text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", refuse(400, "the decision is empty")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	w, it, err := h.activeWorker(worker)
	if err != nil {
		return "", err
	}
	d := &Decision{ID: h.st.next("PD"), Item: it.ID, Worker: w.Name, Run: h.currentRun(w), Text: text, At: now(), Status: "unconfirmed"}
	h.st.Decisions = append(h.st.Decisions, d)
	h.st.log(it.ID, d.ID+" decided provisionally by "+w.Name)
	h.changed()
	return fmt.Sprintf("Decision %s recorded as unconfirmed. Carry on; the owner confirms or overturns it later.", d.ID), nil
}

func (h *Hub) AddNote(worker, text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", refuse(400, "the note is empty")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	w, it, err := h.activeWorker(worker)
	if err != nil {
		return "", err
	}
	n := &Note{ID: h.st.next("NT"), Item: it.ID, Worker: w.Name, Run: h.currentRun(w), Text: text, At: now()}
	h.st.Notes = append(h.st.Notes, n)
	h.changed()
	return "Note " + n.ID + " recorded.", nil
}

func (h *Hub) Followup(worker, title, body string) (string, error) {
	if strings.TrimSpace(title) == "" {
		return "", refuse(400, "a follow-up needs a title")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	w, it, err := h.activeWorker(worker)
	if err != nil {
		return "", err
	}
	f := &Followup{ID: h.st.next("FU"), Item: it.ID, Worker: w.Name, Title: title, Body: body, At: now()}
	h.st.Followups = append(h.st.Followups, f)
	h.tellStewardFollowup(it, f)
	h.changed()
	return "Follow-up " + f.ID + " proposed. The owner decides whether it becomes a work item; carry on with yours.", nil
}

// Report records the worker's outcome. The hub acts on it when the run ends (runner.go).
func (h *Hub) Report(worker, status, summary string) (string, error) {
	switch status {
	case "done", "blocked", "failed":
	default:
		return "", refuse(400, "--status must be done, blocked or failed, not %q", status)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	w, it, err := h.activeWorker(worker)
	if err != nil {
		return "", err
	}
	it.ReportStatus, it.Report = status, summary
	h.st.log(it.ID, "reported "+status+" by "+w.Name)
	h.changed()
	switch status {
	case "done":
		return "Report recorded: done. End your turn now.", nil
	case "blocked":
		return "Report recorded: blocked. End your turn now; you will be started again when the owner has answered.", nil
	}
	return "Report recorded: failed. End your turn now.", nil
}

func (h *Hub) Claim(worker string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	w, it, err := h.activeWorker(worker)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Work item %s is already yours, %s. Nothing to do.", it.ID, w.Name), nil
}

func (h *Hub) Whoami(worker string) (string, error) {
	if worker == "" {
		return "You are the owner.", nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if s := h.st.stewardByName(worker); s != nil {
		return fmt.Sprintf("You are %s, the steward of project %s.", s.Name, h.st.project(s.Project).Name), nil
	}
	if a := h.st.audit(worker); a != nil {
		if a.Item != "" {
			return fmt.Sprintf("You are auditor %s, auditing work item %s in project %s. You only read.", a.ID, a.Item, h.st.project(a.Project).Name), nil
		}
		return fmt.Sprintf("You are auditor %s, auditing the whole of project %s. You only read.", a.ID, h.st.project(a.Project).Name), nil
	}
	w := h.st.worker(worker)
	if w == nil {
		return "", refuse(403, "unknown worker %s", worker)
	}
	it := h.st.item(w.Item)
	return fmt.Sprintf("You are worker %s, working on %s (%s) in project %s.", w.Name, it.ID, it.Title, h.st.project(it.Project).Name), nil
}

func (h *Hub) Reserve(worker string, paths []string, reason string) (string, error) {
	if len(paths) == 0 {
		return "", refuse(400, "give at least one path")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	w, it, err := h.activeWorker(worker)
	if err != nil {
		return "", err
	}
	root := h.st.project(it.Project).Path
	// Estimate first (R-TSNS, expect.go): no reservation before the item's estimate is
	// recorded and cleared, and none of a file outside it.
	if !it.GoAhead && len(it.Expected) == 0 {
		return "", refuse(409, "estimate first: before you reserve any file, read the code and record the files you expect "+
			"to touch with imgr expect PATH... (work item %s has no estimate yet)", it.ID)
	}
	if !it.GoAhead {
		return "", refuse(409, "work item %s %s, so it can't reserve files yet. End your turn now, without a report; "+
			"you are started again when they have ended. (imgr expect checks again now.)", it.ID, h.startWaitText(it))
	}
	var outside []string
	for _, p := range paths {
		if key, disp := normPath(root, p); !it.expects(key) {
			outside = append(outside, disp)
		}
	}
	if len(outside) > 0 {
		return "", refuse(409, "%s %s outside your estimate; add it first with imgr expect %s, then reserve it",
			strings.Join(outside, ", "), isAre(len(outside)), strings.Join(outside, " "))
	}
	var b strings.Builder
	for _, p := range paths {
		key, disp := normPath(root, p)
		var other *Reservation
		mine := false
		for _, r := range h.st.Reservations {
			if r.Key == key {
				if r.Holder == w.Name {
					mine = true
				} else {
					other = r
				}
			}
		}
		switch {
		case mine:
			fmt.Fprintf(&b, "%s: already yours\n", disp)
		case other != nil:
			fmt.Fprintf(&b, "%s: held by %s%s since %s%s. Leave it alone unless your work item says otherwise.\n",
				disp, other.Holder, workingOn(other.Item), other.At, reasonText(other.Reason))
		default:
			h.st.Reservations = append(h.st.Reservations, &Reservation{Key: key, Path: disp, Holder: w.Name, Item: it.ID, Reason: reason, At: now()})
			fmt.Fprintf(&b, "%s: reserved for you\n", disp)
		}
	}
	h.changed()
	return strings.TrimRight(b.String(), "\n"), nil
}

func (h *Hub) Unreserve(worker string, paths []string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	w, it, err := h.activeWorker(worker)
	if err != nil {
		return "", err
	}
	root := h.st.project(it.Project).Path
	var b strings.Builder
	for _, p := range paths {
		key, disp := normPath(root, p)
		found := false
		kept := h.st.Reservations[:0]
		for _, r := range h.st.Reservations {
			if r.Key == key && r.Holder == w.Name {
				found = true
				continue
			}
			kept = append(kept, r)
		}
		h.st.Reservations = kept
		// A file released is no longer needed, so it leaves the estimate too: otherwise a
		// worker waiting for it would wait until this item ends (expect.go).
		if found {
			ex := it.Expected[:0]
			for _, e := range it.Expected {
				if e.Key != key {
					ex = append(ex, e)
				}
			}
			it.Expected = ex
		}
		if found {
			fmt.Fprintf(&b, "%s: released\n", disp)
		} else {
			fmt.Fprintf(&b, "%s: you didn't hold it\n", disp)
		}
	}
	h.wakeWaiters()
	h.changed()
	return strings.TrimRight(b.String(), "\n"), nil
}

func isAre(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

// ReadIntent shows requirements by ID, or the vision.
func (h *Hub) ReadIntent(worker string, ids []string) (string, error) {
	h.mu.Lock()
	_, it, err := h.activeWorker(worker)
	if err != nil {
		h.mu.Unlock()
		return "", err
	}
	root := h.st.project(it.Project).Path
	h.mu.Unlock()
	if len(ids) == 0 {
		data, err := os.ReadFile(filepath.Join(root, "intent-kit", "intent", "vision.md"))
		if err != nil {
			return "", refuse(404, "this project has no vision (intent-kit/intent/vision.md)")
		}
		return strings.TrimRight(string(data), "\n"), nil
	}
	var b strings.Builder
	for _, id := range ids {
		text := requirementText(root, id)
		if text == "" {
			text = id + ": not found in intent-kit/plan/requirements.md"
		}
		b.WriteString(text + "\n\n")
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

// ======================================================================================
// The owner's words going back to a worker: answers, replies, overturned decisions.
// Each is recorded as intent first (record.go), and only then given to the worker.
// ======================================================================================

// Answer records the owner's answer to a question. When every open question of the item's
// worker has a recorded answer, the item is queued to resume with them.
func (h *Hub) Answer(id, text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", refuse(400, "the answer is empty")
	}
	h.mu.Lock()
	q := h.st.question(id)
	if q == nil {
		h.mu.Unlock()
		return "", notFound("question", id)
	}
	if q.MergedInto != "" && q.Waiting() {
		h.mu.Unlock()
		return "", refuse(409, "%s was merged into %s; answer %s and both workers get it", q.ID, q.MergedInto, q.MergedInto)
	}
	if !q.Open() {
		h.mu.Unlock()
		return "", refuse(409, "%s is already answered", q.ID)
	}
	it := h.st.item(q.Item)
	if it.Ended() {
		h.mu.Unlock()
		return "", refuse(409, "%s has ended (%s); the answer would reach no one", it.ID, it.Status)
	}
	q.Answer, q.AnsweredAt = text, now()
	root := h.st.project(it.Project).Path
	session := h.sessionOf(it.Worker)
	qc := *q
	h.changed()
	h.mu.Unlock()

	intentID, cerr := h.captureIntent(root, session, "answer-"+strings.ToLower(qc.ID), text, qc.AnsweredAt,
		fmt.Sprintf("hub, answer to %s on work item %s", qc.ID, qc.Item),
		"the worker's question these words answer, as the hub received it.", qc.Text, []string{"answer"})

	h.mu.Lock()
	defer h.mu.Unlock()
	q = h.st.question(id)
	if cerr != nil {
		q.CaptureError = cerr.Error()
		h.changed()
		return "", refuse(500, "your answer is saved but was NOT recorded as intent, so the worker hasn't been given it: %v\n"+
			"Fix that and answer again to retry.", cerr)
	}
	q.IntentID, q.CaptureError = intentID, ""
	h.st.log(it.ID, q.ID+" answered by the owner"+recorded(intentID))
	msg := q.ID + " answered" + recorded(intentID) + "."
	if h.queueResume(it) {
		msg += " The worker resumes when a slot is free."
	} else {
		msg += " The worker resumes once its other questions are answered."
	}
	// Questions the steward merged into this one get the same answer.
	for _, x := range h.st.Questions {
		if x.MergedInto == q.ID && x.Waiting() {
			x.Answer, x.AnsweredAt, x.IntentID = q.Answer, q.AnsweredAt, intentID
			h.st.log(x.Item, x.ID+" answered through "+q.ID)
			if xi := h.st.item(x.Item); xi != nil && !xi.Ended() {
				h.queueResume(xi)
			}
			msg += " It also answers " + x.ID + "."
		}
	}
	h.tellStewardOwnerWords(it.Project, fmt.Sprintf("answered %s, from worker %s on %s (it asked: %s)", q.ID, q.Worker, it.ID, oneLine(q.Text, 300)), intentID, text)
	h.changed()
	return msg, nil
}

func recorded(intentID string) string {
	if intentID == "" || intentID == "hub-only" {
		return " (kept in the hub only: the project has no intent-kit)"
	}
	return " and recorded as " + intentID
}

// queueResume builds the resume message for an item whose worker's questions all have
// recorded answers, and marks it ready. Callers hold h.mu.
func (h *Hub) queueResume(it *Item) bool {
	if it.Status != StParked && it.Status != StHeld {
		return false
	}
	var qs []*Question
	for _, q := range h.st.Questions {
		if q.Item == it.ID && q.Worker == it.Worker && !q.Delivered {
			if q.IntentID == "" {
				return false
			}
			qs = append(qs, q)
		}
	}
	if len(qs) == 0 {
		return false
	}
	var b strings.Builder
	b.WriteString("The owner has answered.\n")
	for _, q := range qs {
		fmt.Fprintf(&b, "\n%s (you asked: %s)\nAnswer: %s\n", q.ID, oneLine(q.Text, 160), q.Answer)
		q.Delivered = true
	}
	b.WriteString(h.overturnsFor(it))
	fmt.Fprintf(&b, "\nAnything the answer doesn't cover is your call: decide it and record it with `imgr propose-decision`. "+
		"Carry on with work item %s.", it.ID)
	it.Pending, it.AnswerDue = wrapHub(b.String()), true
	it.Status, it.HoldReason = StReady, ""
	h.poke()
	return true
}

// Reply records the owner's words about a held item, then queues the worker to resume with them.
func (h *Hub) Reply(id, text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", refuse(400, "the reply is empty")
	}
	h.mu.Lock()
	it := h.st.item(id)
	if it == nil {
		h.mu.Unlock()
		return "", notFound("work item", id)
	}
	if it.Status != StHeld {
		h.mu.Unlock()
		return "", refuse(409, "%s is %s, not held; a reply is for a held item (a question is answered with imgr answer)", it.ID, it.Status)
	}
	reason := it.HoldReason
	root := h.st.project(it.Project).Path
	session := h.sessionOf(it.Worker)
	h.mu.Unlock()

	at := now()
	intentID, cerr := h.captureIntent(root, session, "reply-"+strings.ToLower(it.ID), text, at,
		fmt.Sprintf("hub, reply about held work item %s", id),
		"why the work item was held, as the hub put it to the owner.", reason, []string{"reply"})
	if cerr != nil {
		return "", refuse(500, "your reply was NOT recorded as intent, so the worker hasn't been given it: %v", cerr)
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	it = h.st.item(id)
	if it.Status != StHeld {
		return "", refuse(409, "%s changed to %s meanwhile; your words are recorded%s but not sent", it.ID, it.Status, recorded(intentID))
	}
	msg := fmt.Sprintf("The work stopped (%s).\n\nThe owner replied:\n%s\n%s\nCarry on with work item %s.",
		reason, text, h.overturnsFor(it), it.ID)
	w := h.st.worker(it.Worker)
	if w == nil || w.SessionID == "" || w.Runs == 0 {
		it.Pending = "" // nothing to resume: a fresh worker starts, and the reply is in its packet's history
	} else {
		it.Pending = wrapHub(msg)
	}
	// The owner's reply gets through the quota throttle like an answer (Q-3 on W-NDNF).
	it.Status, it.HoldReason, it.AnswerDue = StReady, "", true
	it.ReportStatus, it.Report = "", ""
	h.st.log(it.ID, "owner replied"+recorded(intentID))
	h.tellStewardOwnerWords(it.Project, fmt.Sprintf("replied about held work item %s (held because: %s)", it.ID, oneLine(reason, 300)), intentID, text)
	h.changed()
	h.poke()
	return fmt.Sprintf("Reply recorded%s. The worker resumes when a slot is free.", recorded(intentID)), nil
}

// Overturn records the owner's words against a provisional decision. If the item's worker
// is still active, they go with its next resume.
func (h *Hub) Overturn(id, text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", refuse(400, "say what you want instead")
	}
	h.mu.Lock()
	d := h.st.decision(id)
	if d == nil {
		h.mu.Unlock()
		return "", notFound("decision", id)
	}
	if d.Status != "unconfirmed" {
		h.mu.Unlock()
		return "", refuse(409, "%s is already %s", d.ID, d.Status)
	}
	it := h.st.item(d.Item)
	root := h.st.project(it.Project).Path
	session := h.sessionOf(it.Worker)
	dc := *d
	h.mu.Unlock()

	at := now()
	intentID, cerr := h.captureIntent(root, session, "overturn-"+strings.ToLower(dc.ID), text, at,
		fmt.Sprintf("hub, overturning decision %s on work item %s", dc.ID, dc.Item),
		"the decision a worker made on the owner's behalf, which these words overturn.", dc.Text, []string{"overturn"})
	if cerr != nil {
		return "", refuse(500, "your words were NOT recorded as intent; the decision is unchanged: %v", cerr)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	d = h.st.decision(id)
	d.Status, d.OwnerText, d.IntentID, d.DecidedAt = "overturned", text, intentID, at
	h.st.log(d.Item, d.ID+" overturned by the owner"+recorded(intentID))
	msg := d.ID + " overturned" + recorded(intentID) + "."
	it = h.st.item(d.Item)
	h.tellStewardOwnerWords(it.Project, fmt.Sprintf("overturned decision %s on %s (the decision: %s)", d.ID, it.ID, oneLine(d.Text, 300)), intentID, text)
	switch {
	case it.Ended():
		msg += fmt.Sprintf(" %s has ended (%s), so no worker is told; it may need a follow-up work item.", it.ID, it.Status)
	case it.Status == StRunning:
		msg += " Its worker is running; it is told when it next resumes."
	default:
		msg += " Its worker is told when it next resumes."
	}
	h.changed()
	return msg, nil
}

// overturnsFor is the part of a resume message about overturned decisions not yet given to
// the item's worker; it marks them given. Callers hold h.mu.
func (h *Hub) overturnsFor(it *Item) string {
	var b strings.Builder
	for _, d := range h.st.Decisions {
		if d.Item == it.ID && d.Status == "overturned" && !d.Delivered {
			fmt.Fprintf(&b, "\nThe owner overturned decision %s (%s):\n%s\n", d.ID, oneLine(d.Text, 160), d.OwnerText)
			d.Delivered = true
		}
	}
	return b.String()
}

// The fixed tags that mark a turn as written by the hub, so the kit's extractor doesn't take
// it for the owner's own words (founding design 4.3). The owner's words inside are already
// recorded as intent by the hub.
const (
	packetTag = "goal-packet"
	hubTag    = "hub-message"
)

func wrapHub(s string) string { return "<" + hubTag + ">\n" + s + "\n</" + hubTag + ">" }
