package hub

import (
	"fmt"
	"strings"
)

// Prerequisites between work items (R-HFT2, R-CETB; I-DSX3, I-XEWB, I-FHHV). A work item can
// wait for other work items of its project, named by their identifiers. An approved item
// with a prerequisite whose work isn't committed yet doesn't start: it is waiting to start,
// the same state as an item whose expected files overlap other work (expect.go), and says
// which prerequisites it waits for and how each stands. A prerequisite's work is committed
// when it is done and not waiting to be committed by hand (commit.go): with commit per item
// off, a done but uncommitted prerequisite still holds it back. Once all are committed and
// nothing else holds it, it starts (wakeStarters). A prerequisite that failed, was stopped
// or dropped will never be committed: the waiting item shows under Blocked or waiting in the
// inbox, naming it, so the owner removes it or stops the item.
//
// The owner adds and removes prerequisites on a proposed item and on an approved item that
// hasn't started yet, a waiting one included; the steward gives them when it proposes an
// item and changes them while it is proposed (revise.go). A prerequisite on the item itself,
// on an unknown identifier or one of another project, or one that would make a loop, is
// refused.

// prereqCommitted says whether a prerequisite's work is committed. Callers hold h.mu.
func prereqCommitted(o *Item) bool { return o != nil && o.Status == StDone && !o.Uncommitted }

// prereqStuck says whether a prerequisite will never be committed on its own: it is no longer
// in the hub, or it ended without being done (failed, stopped or dropped).
func prereqStuck(o *Item) bool { return o == nil || o.Ended() && o.Status != StDone }

// prereqsPending are the item's prerequisites whose work isn't committed yet. Callers hold h.mu.
func (h *Hub) prereqsPending(it *Item) []string {
	var out []string
	for _, id := range it.Prereqs {
		if !prereqCommitted(h.st.item(id)) {
			out = append(out, id)
		}
	}
	return out
}

// prereqsStuck are the pending prerequisites that will never be committed. Callers hold h.mu.
func (h *Hub) prereqsStuck(it *Item) []string {
	var out []string
	for _, id := range h.prereqsPending(it) {
		if prereqStuck(h.st.item(id)) {
			out = append(out, id)
		}
	}
	return out
}

// notStarted says whether the item's prerequisites may still change: it is proposed, or
// approved and hasn't started (ready with no worker yet, or waiting to start for any reason).
func (it *Item) notStarted() bool {
	if it.Ended() || it.isCommitTask() {
		return false
	}
	switch it.Status {
	case StProposed, StWaiting:
		return true
	case StReady:
		return it.Worker == ""
	}
	return false
}

// prereqState is how a prerequisite stands, as the views say it: its status, and for a done
// one whether its work is committed.
func prereqState(o *Item) string {
	switch {
	case o == nil:
		return "no longer in the hub"
	case o.Status == StDone && o.Uncommitted:
		return "done, not committed"
	case o.Status == StDone:
		return "done, committed"
	}
	return statusLabel(o.Status)
}

// prereqDesc names a prerequisite with its title and state: "W-A (title, running)". Callers hold h.mu.
func (h *Hub) prereqDesc(id string) string {
	o := h.st.item(id)
	if o == nil {
		return id + " (no longer in the hub)"
	}
	return fmt.Sprintf("%s (%s, %s)", o.ID, o.Title, prereqState(o))
}

// prereqWaitParts are the parts of startWaitText for prerequisites. Callers hold h.mu.
func (h *Hub) prereqWaitParts(it *Item) []string {
	var parts []string
	for _, id := range h.prereqsPending(it) {
		if prereqStuck(h.st.item(id)) {
			parts = append(parts, h.prereqDesc(id)+", a prerequisite that will never be committed")
		} else {
			parts = append(parts, h.prereqDesc(id)+" to be committed")
		}
	}
	return parts
}

// prereqStuckText says, for the inbox, which prerequisites will never be committed and what
// the owner can do; empty when none. Callers hold h.mu.
func (h *Hub) prereqStuckText(it *Item) string {
	stuck := h.prereqsStuck(it)
	if len(stuck) == 0 {
		return ""
	}
	var ds []string
	for _, id := range stuck {
		ds = append(ds, h.prereqDesc(id))
	}
	return fmt.Sprintf("it waits for %s, which will never be committed. Remove it from %s's prerequisites, or stop %s",
		joinAnd(ds), it.ID, it.ID)
}

// dependents are the items that list id among their prerequisites, in the order they were added.
// Callers hold h.mu.
func (h *Hub) dependents(id string) []*Item {
	var out []*Item
	for _, o := range h.st.Items {
		if containsID(o.Prereqs, id) {
			out = append(out, o)
		}
	}
	return out
}

// prereqPath finds a chain of prerequisites from "from" to "to" (from waits for ... waits for
// to), or nil. Callers hold h.mu.
func (h *Hub) prereqPath(from, to string) []string {
	seen := map[string]bool{}
	var walk func(id string) []string
	walk = func(id string) []string {
		if id == to {
			return []string{id}
		}
		if seen[id] {
			return nil
		}
		seen[id] = true
		o := h.st.item(id)
		if o == nil {
			return nil
		}
		for _, p := range o.Prereqs {
			if rest := walk(p); rest != nil {
				return append([]string{id}, rest...)
			}
		}
		return nil
	}
	return walk(from)
}

// checkPrereq says why pre can't be a prerequisite of it, or nil. Callers hold h.mu.
func (h *Hub) checkPrereq(it *Item, pre string) error {
	if pre == it.ID {
		return refuse(400, "%s can't be a prerequisite of itself", it.ID)
	}
	o := h.st.item(pre)
	if o == nil {
		return refuse(404, "there is no work item %s", pre)
	}
	if o.Project != it.Project {
		pn := o.Project
		if p := h.st.project(o.Project); p != nil {
			pn = p.Name
		}
		return refuse(400, "%s belongs to another project (%s); a prerequisite must be of the same project", o.ID, pn)
	}
	if o.isCommitTask() {
		return refuse(400, "%s is a commit task, not a work item", o.ID)
	}
	if path := h.prereqPath(pre, it.ID); path != nil {
		chain := strings.Join(path, " waits for ")
		return refuse(409, "%s would make a loop: %s, so %s can't also wait for %s", pre, chain, it.ID, pre)
	}
	return nil
}

// normIDs upper-cases and trims identifiers, dropping empty ones and repeats.
func normIDs(ids []string) []string {
	var out []string
	for _, id := range ids {
		id = strings.ToUpper(strings.TrimSpace(id))
		if id != "" && id != "NONE" && !containsID(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// setPrereqs replaces the item's prerequisites, after checking each; nothing changes if one is
// refused. It reports whether they changed. Callers hold h.mu.
func (h *Hub) setPrereqs(it *Item, ids []string) (bool, error) {
	ids = normIDs(ids)
	for _, id := range ids {
		if err := h.checkPrereq(it, id); err != nil {
			return false, err
		}
	}
	if strings.Join(ids, ",") == strings.Join(it.Prereqs, ",") {
		return false, nil
	}
	it.Prereqs = ids
	return true, nil
}

// prereqsListText is "W-A (title, running), W-B (...)", or "none". Callers hold h.mu.
func (h *Hub) prereqsListText(ids []string) string {
	if len(ids) == 0 {
		return "none"
	}
	var ds []string
	for _, id := range ids {
		ds = append(ds, h.prereqDesc(id))
	}
	return strings.Join(ds, ", ")
}

// holdForPrereqs puts an approved item that hasn't started into waiting to start when a
// prerequisite isn't committed. Callers hold h.mu.
func (h *Hub) holdForPrereqs(it *Item) bool {
	if it.Status != StReady || it.Worker != "" || len(h.prereqsPending(it)) == 0 {
		return false
	}
	it.Status = StWaiting
	h.st.log(it.ID, "waiting to start: "+h.startWaitText(it))
	return true
}

// ChangePrereqs adds and removes an item's prerequisites, the owner's change (R-HFT2). Each is
// checked before anything changes; a refusal says why, and then nothing changes.
func (h *Hub) ChangePrereqs(id string, add, remove []string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	it := h.st.item(id)
	if it == nil {
		return "", notFound("work item", id)
	}
	add, remove = normIDs(add), normIDs(remove)
	if len(add) == 0 && len(remove) == 0 {
		return h.prereqsShowText(it), nil
	}
	if !it.notStarted() {
		return "", refuse(409, "%s is %s: prerequisites can be changed only on a proposed item or one that hasn't started yet", it.ID, statusLabel(it.Status))
	}
	next := append([]string(nil), it.Prereqs...)
	for _, r := range remove {
		if !containsID(next, r) {
			return "", refuse(409, "%s isn't a prerequisite of %s", r, it.ID)
		}
		next = withoutIDs(next, []string{r})
	}
	for _, a := range add {
		if containsID(next, a) {
			return "", refuse(409, "%s is already a prerequisite of %s", a, it.ID)
		}
		if err := h.checkPrereq(it, a); err != nil {
			return "", err
		}
		next = append(next, a)
	}
	it.Prereqs = next
	var did []string
	if len(add) > 0 {
		did = append(did, "added "+strings.Join(add, ", "))
	}
	if len(remove) > 0 {
		did = append(did, "removed "+strings.Join(remove, ", "))
	}
	h.st.log(it.ID, "prerequisites changed by the owner: "+strings.Join(did, "; "))
	h.holdForPrereqs(it)
	h.wakeStarters() // a removed prerequisite may have been all it waited for
	h.changed()
	h.poke()
	return fmt.Sprintf("%s: %s. %s", it.ID, strings.Join(did, "; "), strings.TrimRight(h.prereqsShowText(it), "\n")), nil
}

// withoutIDs is ids without any in drop.
func withoutIDs(ids, drop []string) []string {
	var out []string
	for _, id := range ids {
		if !containsID(drop, id) {
			out = append(out, id)
		}
	}
	return out
}

// prereqsShowText is what an item's prerequisites and dependents are, for the CLI. Callers hold h.mu.
func (h *Hub) prereqsShowText(it *Item) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Prerequisites of %s: %s\n", it.ID, h.prereqsListText(it.Prereqs))
	var ds []string
	for _, o := range h.dependents(it.ID) {
		ds = append(ds, o.ID)
	}
	fmt.Fprintf(&b, "Waited on by: %s\n", h.prereqsListText(ds))
	return b.String()
}

// prereqItemText is what `imgr show` says about prerequisites; empty when there are none either
// way. Callers hold h.mu.
func (h *Hub) prereqItemText(it *Item) string {
	var b strings.Builder
	if len(it.Prereqs) > 0 {
		fmt.Fprintf(&b, "Prerequisites: %s\n", h.prereqsListText(it.Prereqs))
	}
	var ds []string
	for _, o := range h.dependents(it.ID) {
		ds = append(ds, o.ID)
	}
	if len(ds) > 0 {
		fmt.Fprintf(&b, "Waited on by: %s\n", h.prereqsListText(ds))
	}
	return b.String()
}

// prereqView is one prerequisite, or one item waiting on this one, as the item's page shows it.
type prereqView struct {
	ID, Title, State string
	Committed, Stuck bool
}

// prereqViews are the views of the items named. Callers hold h.mu.
func (h *Hub) prereqViews(ids []string) []prereqView {
	var out []prereqView
	for _, id := range ids {
		o := h.st.item(id)
		v := prereqView{ID: id, State: prereqState(o), Committed: prereqCommitted(o), Stuck: prereqStuck(o)}
		if o != nil {
			v.Title = o.Title
		}
		out = append(out, v)
	}
	return out
}

// dependentViews are the items that wait on it, as its page shows them; a dependent's state is
// its own status. Callers hold h.mu.
func (h *Hub) dependentViews(id string) []prereqView {
	var out []prereqView
	for _, o := range h.dependents(id) {
		out = append(out, prereqView{ID: o.ID, Title: o.Title, State: statusLabel(o.Status)})
	}
	return out
}

// Prior is a prerequisite a worker's item came after, for its brief (packet.go).
type Prior struct{ ID, Title string }

// priorsOf are the item's prerequisites, for its worker's brief. Callers hold h.mu.
func (h *Hub) priorsOf(it *Item) []Prior {
	var out []Prior
	for _, id := range it.Prereqs {
		p := Prior{ID: id}
		if o := h.st.item(id); o != nil {
			p.Title = o.Title
		}
		out = append(out, p)
	}
	return out
}

// prereqBrief is the part of a worker's brief that lists the prerequisites its item came
// after (R-CETB), so it knows that work is already in place; empty when there are none.
func prereqBrief(after []Prior) string {
	if len(after) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("### Work it comes after\n\nThis item waited for these work items, its prerequisites. Their work is committed and already in place; build on it rather than redoing it:\n\n")
	for _, p := range after {
		if p.Title != "" {
			fmt.Fprintf(&b, "- %s: %s\n", p.ID, p.Title)
		} else {
			fmt.Fprintf(&b, "- %s\n", p.ID)
		}
	}
	return b.String() + "\n"
}
