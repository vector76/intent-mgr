package hub

import (
	"fmt"
	"sort"
	"strings"
)

// Waiting for a reserved file (R-G9EB). A worker that can't go on without a file another
// worker holds says so with `imgr wait`; the hub records the wait on its item. When the
// run ends the item is "blocked", not running, and its worker spends nothing while it
// waits. When every file it waits for is released, the hub reserves them for it and
// resumes it. Waits that form a cycle are reported as a deadlock and left for the owner:
// reservations stay advisory (I-MW5P), and the hub never releases one on its own.

// Wait records that the calling worker waits for files someone else holds. A file that is
// free is reserved for the worker at once instead.
func (h *Hub) Wait(worker string, paths []string, reason string) (string, error) {
	if len(paths) == 0 {
		return "", refuse(400, "give at least one path")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	w, it, err := h.activeWorker(worker)
	if err != nil {
		return "", err
	}
	// An item waiting to start claims nothing (expect.go, I-F97Q), so it can't wait for
	// files either: being given one would be a claim.
	if it.waitsToStart() {
		return "", refuse(409, "work item %s %s, so it can't wait for files yet. End your turn now, without a report; "+
			"you are started again when they have ended", it.ID, h.startWaitText(it))
	}
	root := h.st.project(it.Project).Path
	var b strings.Builder
	waiting := 0
	for _, p := range paths {
		key, disp := normPath(root, p)
		r := h.heldByOther(key, w.Name)
		switch {
		case r == nil && h.holds(key, w.Name):
			fmt.Fprintf(&b, "%s: already yours, nothing to wait for\n", disp)
		case r == nil:
			h.st.Reservations = append(h.st.Reservations, &Reservation{Key: key, Path: disp, Holder: w.Name, Item: it.ID, Reason: reason, At: now()})
			fmt.Fprintf(&b, "%s: free, so it is reserved for you now\n", disp)
		default:
			waiting++
			if x := it.wait(key); x != nil && x.Released == "" {
				fmt.Fprintf(&b, "%s: you already wait for it (held by %s%s)\n", disp, r.Holder, workingOn(r.Item))
				continue
			}
			it.dropWait(key)
			it.Waits = append(it.Waits, &Wait{Key: key, Path: disp, Holder: r.Holder, HolderItem: r.Item, Since: now()})
			h.st.log(it.ID, fmt.Sprintf("%s waits for %s, held by %s%s", w.Name, disp, r.Holder, workingOn(r.Item)))
			fmt.Fprintf(&b, "%s: held by %s%s; your wait is recorded\n", disp, r.Holder, workingOn(r.Item))
		}
	}
	h.changed()
	if waiting == 0 {
		b.WriteString("Nothing to wait for: carry on with work item " + it.ID + ".")
		return b.String(), nil
	}
	for _, c := range h.deadlocks() {
		if containsID(c, it.ID) {
			h.st.log(it.ID, "deadlock: "+h.cycleText(c))
			fmt.Fprintf(&b, "\nThese waits form a deadlock: %s. The owner is told and decides how it ends; "+
				"don't work around it.\n", h.cycleText(c))
		}
	}
	fmt.Fprintf(&b, "\nEnd your turn now, without a report. Work item %s shows as blocked until the files are released; "+
		"then they are reserved for you and you are started again. If part of the work doesn't need them and isn't done, "+
		"do it first, then end your turn.", it.ID)
	return b.String(), nil
}

func (it *Item) wait(key string) *Wait {
	for _, x := range it.Waits {
		if x.Key == key {
			return x
		}
	}
	return nil
}

func (it *Item) dropWait(key string) {
	kept := it.Waits[:0]
	for _, x := range it.Waits {
		if x.Key != key {
			kept = append(kept, x)
		}
	}
	it.Waits = kept
}

// pendingWaits are the waits not yet released.
func (it *Item) pendingWaits() []*Wait {
	var out []*Wait
	for _, x := range it.Waits {
		if x.Released == "" {
			out = append(out, x)
		}
	}
	return out
}

// heldByOther is the reservation of key by a worker other than name, if any. Callers hold h.mu.
func (h *Hub) heldByOther(key, name string) *Reservation {
	for _, r := range h.st.Reservations {
		if r.Key == key && r.Holder != name {
			return r
		}
	}
	return nil
}

func (h *Hub) holds(key, name string) bool {
	for _, r := range h.st.Reservations {
		if r.Key == key && r.Holder == name {
			return true
		}
	}
	return false
}

// settleWaiting ends a run whose worker said it waits for files: the item is blocked, or,
// if everything it waited for was released meanwhile, queued to resume. It reports whether
// the item had waits made in this run; older ones (left from a run that parked on a
// question) are dropped, since the worker says again what it still waits for.
// Callers hold h.mu (runner.go's settle).
func (h *Hub) settleWaiting(r *Run, it *Item, w *Worker) bool {
	kept := it.Waits[:0]
	for _, x := range it.Waits {
		if x.Since >= r.StartedAt {
			kept = append(kept, x)
		}
	}
	it.Waits = kept
	if len(it.Waits) == 0 {
		it.Waits = nil
		return false
	}
	h.wakeWaiters() // the item is still running, so this only gives it files released meanwhile
	pend := it.pendingWaits()
	if len(pend) == 0 {
		w.State = WParked // its run is over; it waits for a slot, not running
		h.resumeWaiter(it)
		r.Outcome, r.Detail = "waited", "the files it waited for were released during the run"
		return true
	}
	var paths []string
	for _, x := range pend {
		paths = append(paths, x.Path)
	}
	r.Outcome, r.Detail = "blocked", "waits for "+strings.Join(paths, ", ")
	it.Status, it.HoldReason = StBlocked, ""
	it.ReportStatus, it.Report = "", ""
	w.State = WBlocked
	h.st.log(it.ID, r.ID+" blocked: waits for "+strings.Join(paths, ", "))
	return true
}

// wakeWaiters gives each released file to the worker that has waited for it longest, and
// resumes every blocked item whose files are all released. A file another unended item
// expects isn't free until that item ends (expect.go). It also starts the items waiting to
// start whose waits are over. Call it after anything that releases reservations or ends an
// item; callers hold h.mu.
func (h *Hub) wakeWaiters() {
	defer h.wakeStarters()
	type pw struct {
		it *Item
		x  *Wait
	}
	var all []pw
	for _, it := range h.st.Items {
		if it.Ended() {
			continue
		}
		for _, x := range it.pendingWaits() {
			all = append(all, pw{it, x})
		}
	}
	if len(all) == 0 {
		return
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].x.Since < all[j].x.Since })
	for _, p := range all {
		if h.heldByOther(p.x.Key, p.it.Worker) != nil || len(h.expecters(p.it, p.x.Key)) > 0 {
			continue
		}
		if !h.holds(p.x.Key, p.it.Worker) {
			h.st.Reservations = append(h.st.Reservations, &Reservation{Key: p.x.Key, Path: p.x.Path, Holder: p.it.Worker,
				Item: p.it.ID, Reason: "waited for it (" + p.it.ID + ")", At: now()})
		}
		if p.it.GoAhead && !p.it.expects(p.x.Key) {
			p.it.Expected = append(p.it.Expected, &Expected{Key: p.x.Key, Path: p.x.Path, At: now()})
			h.claimedFromStarters(p.it, p.x.Key, p.x.Path)
		}
		p.x.Released = now()
		h.st.log(p.it.ID, p.x.Path+" released by "+p.x.Holder+"; reserved for "+p.it.Worker)
		h.changed()
	}
	for _, it := range h.st.Items {
		if it.Status == StBlocked && len(it.pendingWaits()) == 0 {
			h.resumeWaiter(it)
		}
	}
}

// resumeWaiter queues a blocked item's worker to go on, with the files it waited for now
// reserved for it. Callers hold h.mu.
func (h *Hub) resumeWaiter(it *Item) {
	var paths []string
	for _, x := range it.Waits {
		paths = append(paths, x.Path)
	}
	it.Waits = nil
	msg := fmt.Sprintf("The files you waited for are free now, and reserved for you: %s.\n%s\nCarry on with work item %s.",
		strings.Join(paths, ", "), h.overturnsFor(it), it.ID)
	it.Pending = wrapHub(msg)
	it.Status, it.HoldReason = StReady, ""
	it.ReportStatus, it.Report = "", ""
	if w := h.st.worker(it.Worker); w != nil && w.State == WBlocked {
		w.State = WParked
	}
	h.st.log(it.ID, "unblocked: "+strings.Join(paths, ", ")+" released")
	h.changed()
	h.poke()
}

// --- what the owner sees ----------------------------------------------------------------

// WaitView is one file a blocked item waits for, as the views show it.
type WaitView struct {
	Path, Holder, HolderItem, HolderTitle, HolderState string
	NeedsOwner                                         bool   // the holder waits for the owner, so this wait won't end without them
	Text                                               string // the whole line, in words
}

// waitViews are the files an item still waits for, with who holds each now. Callers hold h.mu.
func (h *Hub) waitViews(it *Item) []WaitView {
	var out []WaitView
	for _, x := range it.pendingWaits() {
		v := WaitView{Path: x.Path, Holder: x.Holder, HolderItem: x.HolderItem}
		how := "held"
		r := h.heldByOther(x.Key, it.Worker)
		if r != nil {
			v.Holder, v.HolderItem = r.Holder, r.Item
		} else if ex := h.expecters(it, x.Key); len(ex) > 0 {
			v.Holder, v.HolderItem, how = ex[0].Worker, ex[0].ID, "expected"
		}
		var state string
		state, v.NeedsOwner = h.holderState(v.Holder, v.HolderItem)
		v.HolderState = state
		hi := h.st.item(v.HolderItem)
		if hi != nil {
			v.HolderTitle = hi.Title
		}
		v.Text = fmt.Sprintf("%s, %s by %s%s (%s)", v.Path, how, v.Holder, workingOn(v.HolderItem), statusLabel(state))
		// Still reserved, but for an item that has ended or for none: nobody releases it but
		// the owner (R-R7KW).
		if r != nil && (hi == nil || hi.Ended()) {
			v.NeedsOwner = true
			if hi != nil {
				v.Text = fmt.Sprintf("%s, held by %s, kept for %s (%s, %s), which has ended without releasing it; release it with imgr release %s",
					v.Path, v.Holder, hi.ID, hi.Title, statusLabel(hi.Status), v.Holder)
			} else {
				v.Text = fmt.Sprintf("%s, held by %s outside any work item; release it with imgr release %s", v.Path, v.Holder, v.Holder)
			}
		} else if v.NeedsOwner {
			v.Text = fmt.Sprintf("%s, %s by %s: waiting on %s, which %s", v.Path, how, v.Holder, v.HolderItem, needsOwnerText(state))
		}
		out = append(out, v)
	}
	return out
}

// needsOwnerWait says whether a file the item waits for won't be released without the owner,
// so the inbox lists it as blocked. Callers hold h.mu.
func (h *Hub) needsOwnerWait(it *Item) bool {
	for _, v := range h.waitViews(it) {
		if v.NeedsOwner {
			return true
		}
	}
	return false
}

// holderState is the state of the item holding a file, and whether it waits for the owner.
func (h *Hub) holderState(holder, item string) (string, bool) {
	it := h.st.item(item)
	if it == nil {
		return "gone", false
	}
	if w := h.st.worker(holder); w != nil && w.State == WInterrupted && it.Status == StHeld {
		return "interrupted", true
	}
	switch it.Status {
	case StHeld, StParked, StProposed:
		return it.Status, true
	}
	return it.Status, false
}

func needsOwnerText(state string) string {
	switch state {
	case "interrupted":
		return "was interrupted and waits for you to resume it"
	case StParked:
		return "is parked on a question for you"
	case StProposed:
		return "waits for you to approve its acceptance checks"
	}
	return "is held for you"
}

// WaitSummary is one line about what a blocked item waits for, or "" if it waits for nothing.
func (h *Hub) waitSummary(it *Item) string {
	vs := h.waitViews(it)
	if len(vs) == 0 {
		return ""
	}
	var parts []string
	for _, v := range vs {
		parts = append(parts, v.Text)
	}
	s := "waits for " + strings.Join(parts, "; ")
	if c := h.deadlockOf(it.ID); c != nil {
		s += "; DEADLOCK: " + h.cycleText(c)
	}
	return s
}

// waitText is what `imgr show` says about an item's waits, or "".
func (h *Hub) waitText(it *Item) string {
	vs := h.waitViews(it)
	if len(vs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Blocked: waits for files other workers hold:\n")
	for _, v := range vs {
		b.WriteString("  " + v.Text + "\n")
	}
	if c := h.deadlockOf(it.ID); c != nil {
		fmt.Fprintf(&b, "Deadlock: %s.\n", h.cycleText(c))
	}
	return b.String()
}

// waitInboxText is what the inbox says about waits that need the owner: deadlocks, and
// blocked items whose holder waits for the owner. Callers hold h.mu.
func (h *Hub) waitInboxText() string {
	var b strings.Builder
	cycles := h.deadlocks()
	inCycle := map[string]bool{}
	for _, c := range cycles {
		for _, id := range c {
			inCycle[id] = true
		}
		fmt.Fprintf(&b, "Deadlock: %s. None of them can go on, and the hub doesn't break it. "+
			"Decide which gives way: release a worker's files (imgr release WORKER), or stop an item (imgr stop ID).\n\n", h.cycleText(c))
	}
	for _, it := range h.st.Items {
		if it.Ended() || inCycle[it.ID] {
			continue
		}
		for _, v := range h.waitViews(it) {
			if v.NeedsOwner {
				fmt.Fprintf(&b, "%s (%s) is blocked: %s.\n\n", it.ID, it.Title, v.Text)
			}
		}
	}
	return b.String()
}

// DeadlocksText is the deadlock lines the items list ends with, or "".
func (h *Hub) deadlocksText() string {
	var b strings.Builder
	for _, c := range h.deadlocks() {
		fmt.Fprintf(&b, "Deadlock: %s.\n", h.cycleText(c))
	}
	return b.String()
}

// waitsOn maps each waiting item to the items holding or expecting the files it waits for,
// and each item not yet gone ahead to the items it waits to start after (expect.go).
// Callers hold h.mu.
func (h *Hub) waitsOn() map[string][]string {
	g := map[string][]string{}
	edge := func(from, to string) {
		if to != "" && to != from && !containsID(g[from], to) {
			g[from] = append(g[from], to)
		}
	}
	for _, it := range h.st.Items {
		if it.Ended() {
			continue
		}
		for _, x := range it.pendingWaits() {
			for _, b := range h.waitBlockers(it, x.Key) {
				edge(it.ID, b)
			}
		}
		if it.waitsToStart() {
			for _, s := range it.StartWaits {
				edge(it.ID, s.Item)
			}
		}
	}
	return g
}

// waitBlockers are the items a wait for key by it waits on: the one whose worker holds the
// file, and the others that expect it. Callers hold h.mu.
func (h *Hub) waitBlockers(it *Item, key string) []string {
	var out []string
	if r := h.heldByOther(key, it.Worker); r != nil && r.Item != "" && r.Item != it.ID {
		out = append(out, r.Item)
	}
	for _, o := range h.expecters(it, key) {
		if !containsID(out, o.ID) {
			out = append(out, o.ID)
		}
	}
	return out
}

// deadlocks are the cycles of waits, each starting at its smallest item ID, each once.
func (h *Hub) deadlocks() [][]string {
	g := h.waitsOn()
	var starts []string
	for id := range g {
		starts = append(starts, id)
	}
	sort.Strings(starts)
	seen := map[string]bool{}
	var out [][]string
	for _, s := range starts {
		// Cycles through s whose other members all sort after s: each cycle is found once,
		// from its smallest member.
		var path []string
		on := map[string]bool{}
		var dfs func(n string)
		dfs = func(n string) {
			path = append(path, n)
			on[n] = true
			for _, m := range g[n] {
				switch {
				case m == s:
					c := append([]string(nil), path...)
					if k := strings.Join(c, ">"); !seen[k] {
						seen[k] = true
						out = append(out, c)
					}
				case !on[m] && m > s && len(path) < 20:
					dfs(m)
				}
			}
			on[n] = false
			path = path[:len(path)-1]
		}
		dfs(s)
	}
	return out
}

// deadlockOf is the first cycle the item is in, or nil.
func (h *Hub) deadlockOf(id string) []string {
	for _, c := range h.deadlocks() {
		if containsID(c, id) {
			return c
		}
	}
	return nil
}

// cycleText names a cycle: "W-A waits for W-B (a.go), which waits for W-A (b.go)". A wait
// to start reads "waits to start after".
func (h *Hub) cycleText(c []string) string {
	var b strings.Builder
	for i, id := range c {
		next := c[(i+1)%len(c)]
		verb := "waits for "
		if it := h.st.item(id); it != nil && it.waitsToStart() {
			verb = "waits to start after "
		}
		if i == 0 {
			b.WriteString(id + " " + verb)
		} else {
			b.WriteString(", which " + verb)
		}
		b.WriteString(next)
		if files := h.filesBetween(id, next); files != "" {
			b.WriteString(" (" + files + ")")
		}
	}
	return b.String()
}

func (h *Hub) filesBetween(waiter, holder string) string {
	it := h.st.item(waiter)
	if it == nil {
		return ""
	}
	var out []string
	for _, x := range it.pendingWaits() {
		if containsID(h.waitBlockers(it, x.Key), holder) {
			out = append(out, x.Path)
		}
	}
	if it.waitsToStart() {
		for _, s := range it.StartWaits {
			if s.Item == holder {
				out = append(out, s.Paths...)
			}
		}
	}
	return strings.Join(out, ", ")
}

func containsID(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}
