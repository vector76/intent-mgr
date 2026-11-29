package hub

import (
	"fmt"
	"sort"
	"strings"
)

// Expected files (R-TSNS, I-76GF, I-CRHT). Before a worker changes or reserves anything it
// records the files it expects to touch with `imgr expect`: its item's estimate. The hub
// compares the estimate with every other unended item's expected and reserved files and
// with every current reservation. With no overlap the item goes ahead; with one, its run
// ends and it waits to start until the items it overlaps have ended (done, stopped or
// failed: releasing a file isn't enough), then starts again in the same session, keeping
// its estimate, after the overlap is checked again. Among items waiting on each other the
// one approved first goes first. A held or parked item's expected files count. A file found
// later outside the estimate is added if no one else expects or holds it; otherwise the item
// waits for it as blocked (wait.go) if that makes no cycle of waits, and is held for the
// owner if it would. Expected files are dropped when the item ends, like reservations.
//
// An item still waiting to start claims nothing (I-F97Q): its expected files don't count
// against an item that has started, so a running item can add one of them and go on. When
// what the waiting item waits for ends, its estimate is checked again before it starts
// (wakeStarters), and it waits for any started item that has claimed or expects its files
// meanwhile. Among items waiting to start, the one approved first still goes first.

func (it *Item) expects(key string) bool {
	for _, e := range it.Expected {
		if e.Key == key {
			return true
		}
	}
	return false
}

// waitsToStart says whether the item's estimate overlapped other work and it hasn't gone
// ahead: waiting to start, or told to and still ending its run.
func (it *Item) waitsToStart() bool { return !it.GoAhead && len(it.StartWaits) > 0 }

func (it *Item) expectedPaths() []string {
	var out []string
	for _, e := range it.Expected {
		out = append(out, e.Path)
	}
	return out
}

// itemHolds reports whether a reservation of key belongs to item o. Callers hold h.mu.
func (h *Hub) itemHolds(o *Item, key string) bool {
	for _, r := range h.st.Reservations {
		if r.Key == key && r.Item == o.ID {
			return true
		}
	}
	return false
}

// claims says whether the item's expected files count against others: it hasn't ended and
// it has started. An item waiting to start claims nothing (I-F97Q); a held or parked item
// that has started still claims its files.
func (it *Item) claims() bool { return !it.Ended() && !it.waitsToStart() }

// expecters are the other items of it's project that expect key and claim it: unended
// and not waiting to start. Callers hold h.mu.
func (h *Hub) expecters(it *Item, key string) []*Item {
	var out []*Item
	for _, o := range h.st.Items {
		if o != it && o.claims() && o.Project == it.Project && o.expects(key) {
			out = append(out, o)
		}
	}
	return out
}

// approvedBefore says whether a was approved before b; items approved in the same second
// go in the order they were added.
func (h *Hub) approvedBefore(a, b *Item) bool {
	if a.ApprovedAt != b.ApprovedAt {
		return a.ApprovedAt < b.ApprovedAt
	}
	ia, ib := 0, 0
	for i, x := range h.st.Items {
		switch x {
		case a:
			ia = i
		case b:
			ib = i
		}
	}
	return ia < ib
}

// startOverlaps is what an item's estimate overlaps: other unended items that expect or
// hold one of its files, and reservations held outside any unended item. An item that is
// itself waiting to start counts only if it was approved first, so the first approved goes
// first; it can't be the other way round, since a started item never waits on an item
// waiting to start (expecters). Callers hold h.mu.
func (h *Hub) startOverlaps(it *Item) []*StartWait {
	var out []*StartWait
	add := func(item, holder string, e *Expected) {
		for _, s := range out {
			if s.Item == item && s.Holder == holder {
				if !containsID(s.Keys, e.Key) {
					s.Keys, s.Paths = append(s.Keys, e.Key), append(s.Paths, e.Path)
				}
				return
			}
		}
		out = append(out, &StartWait{Item: item, Holder: holder, Keys: []string{e.Key}, Paths: []string{e.Path}})
	}
	for _, e := range it.Expected {
		for _, o := range h.st.Items {
			if o == it || o.Ended() || o.Project != it.Project {
				continue
			}
			later := o.waitsToStart() && !h.approvedBefore(o, it)
			if (o.expects(e.Key) && !later) || h.itemHolds(o, e.Key) {
				add(o.ID, "", e)
			}
		}
		for _, r := range h.st.Reservations {
			if r.Key != e.Key || r.Holder == it.Worker || r.Item == it.ID {
				continue
			}
			if ri := h.st.item(r.Item); ri != nil && !ri.Ended() {
				continue // that item's own reservation, counted above
			}
			add("", r.Holder, e)
		}
	}
	return out
}

// Expect records files the calling worker expects to touch. Before its item has gone ahead,
// they are its estimate and the overlap is checked; after, each is a file found outside the
// estimate (R-TSNS).
func (h *Hub) Expect(worker string, paths []string) (string, error) {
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
	if !it.GoAhead {
		return h.estimate(w, it, root, paths), nil
	}
	return h.expectMore(w, it, root, paths), nil
}

// estimate records an item's estimate and checks it for overlap. Callers hold h.mu.
func (h *Hub) estimate(w *Worker, it *Item, root string, paths []string) string {
	for _, p := range paths {
		key, disp := normPath(root, p)
		if !it.expects(key) {
			it.Expected = append(it.Expected, &Expected{Key: key, Path: disp, At: now()})
		}
	}
	files := strings.Join(it.expectedPaths(), ", ")
	it.StartWaits = h.startOverlaps(it)
	defer h.changed()
	if len(it.StartWaits) == 0 {
		it.GoAhead = true
		h.st.log(it.ID, w.Name+" expects "+files+"; no overlap with other work, so it goes ahead")
		return fmt.Sprintf("Estimate recorded: %s.\nNo other work item expects or holds these files: go ahead with work item %s. "+
			"Reserve each file before you change it (imgr reserve). If you find you need a file outside this estimate, "+
			"add it first with imgr expect PATH.", files, it.ID)
	}
	text := h.startWaitText(it)
	h.st.log(it.ID, w.Name+" expects "+files+"; "+text)
	return fmt.Sprintf("Estimate recorded: %s.\nIt overlaps other work, so work item %s waits to start: %s.\n"+
		"End your turn now, without a report, and without changing or reserving any file. Your item shows as waiting to start; "+
		"when those items have ended you are started again in this session, with your estimate kept. "+
		"If you missed files, add them with imgr expect before you end your turn.", files, it.ID, text)
}

// expectMore adds files found outside an item's estimate after it went ahead. Callers hold h.mu.
func (h *Hub) expectMore(w *Worker, it *Item, root string, paths []string) string {
	var b strings.Builder
	var waits []*Wait
	for _, p := range paths {
		key, disp := normPath(root, p)
		if it.expects(key) {
			fmt.Fprintf(&b, "%s: already in your estimate\n", disp)
			continue
		}
		x := &Wait{Key: key, Path: disp, Since: now()}
		if r := h.heldByOther(key, w.Name); r != nil {
			x.Holder, x.HolderItem = r.Holder, r.Item
		} else if ex := h.expecters(it, key); len(ex) > 0 {
			x.Holder, x.HolderItem = ex[0].Worker, ex[0].ID
		} else {
			it.Expected = append(it.Expected, &Expected{Key: key, Path: disp, At: now()})
			h.st.log(it.ID, w.Name+" added "+disp+" to its estimate")
			h.claimedFromStarters(it, key, disp)
			fmt.Fprintf(&b, "%s: added to your estimate; reserve it before you change it\n", disp)
			continue
		}
		waits = append(waits, x)
	}
	defer h.changed()
	if len(waits) == 0 {
		return strings.TrimRight(b.String(), "\n")
	}
	// Wait for them only if that makes no cycle (wait.go's deadlock check).
	for _, x := range waits {
		it.dropWait(x.Key)
		it.Waits = append(it.Waits, x)
	}
	cycle := h.deadlockOf(it.ID)
	var needs []string
	for _, x := range waits {
		needs = append(needs, h.needText(it, x))
	}
	if cycle != nil {
		text := h.cycleText(cycle)
		for _, x := range waits {
			it.dropWait(x.Key)
		}
		it.NeedsHold = fmt.Sprintf("it needs %s, outside its estimate; waiting would deadlock: %s. "+
			"Decide which gives way: release a worker's files (imgr release WORKER), stop an item, or reply to say how to go on",
			strings.Join(needs, "; "), text)
		h.st.log(it.ID, w.Name+" needs "+strings.Join(needs, "; ")+"; waiting would deadlock, so it is held for the owner")
		fmt.Fprintf(&b, "You need %s. Waiting for it would deadlock: %s.\n"+
			"End your turn now, without a report and without working around it: work item %s is held for the owner, "+
			"who decides how it goes on.", strings.Join(needs, "; "), text, it.ID)
		return b.String()
	}
	h.st.log(it.ID, w.Name+" waits for "+strings.Join(needs, "; ")+" (outside its estimate)")
	fmt.Fprintf(&b, "You need %s, so you wait for it.\n"+
		"End your turn now, without a report. Work item %s shows as blocked until it is free; then it is reserved for you, "+
		"added to your estimate, and you are started again. If part of the work doesn't need it and isn't done, do it first, "+
		"then end your turn.", strings.Join(needs, "; "), it.ID)
	return b.String()
}

// claimedFromStarters logs, on each item waiting to start that expects key, that it (which
// has started) claimed it: the waiting item checks again before it starts. Callers hold h.mu.
func (h *Hub) claimedFromStarters(it *Item, key, disp string) {
	for _, o := range h.st.Items {
		if o != it && o.Project == it.Project && !o.Ended() && o.waitsToStart() && o.expects(key) { // claims() is false
			h.st.log(o.ID, fmt.Sprintf("%s claimed %s, which this item expects; it waits to start, so it claims nothing yet, "+
				"and checks again before it starts", it.ID, disp))
		}
	}
}

// needText names a file an item needs and who has it. Callers hold h.mu.
func (h *Hub) needText(it *Item, x *Wait) string {
	if h.heldByOther(x.Key, it.Worker) != nil {
		return fmt.Sprintf("%s, held by %s%s", x.Path, x.Holder, workingOn(x.HolderItem))
	}
	return fmt.Sprintf("%s, expected by %s (worker %s)", x.Path, x.HolderItem, x.Holder)
}

// settleStartWait ends a run whose estimate overlapped other work: the item waits to start.
// Callers hold h.mu (runner.go's settle).
func (h *Hub) settleStartWait(r *Run, it *Item, w *Worker) bool {
	if it.GoAhead || len(it.StartWaits) == 0 {
		return false
	}
	it.Status, it.HoldReason = StWaiting, ""
	it.ReportStatus, it.Report = "", ""
	w.State = WParked
	r.Outcome, r.Detail = "waiting to start", h.startWaitText(it)
	h.st.log(it.ID, r.ID+" waiting to start: "+r.Detail)
	h.wakeStarters() // the items it waits for may have ended during the run
	return true
}

// startWaitsOver says whether everything an item waits to start for has ended. Callers hold h.mu.
func (h *Hub) startWaitsOver(it *Item) bool {
	for _, s := range it.StartWaits {
		if s.Item != "" {
			if o := h.st.item(s.Item); o != nil && !o.Ended() {
				return false
			}
			continue
		}
		for _, r := range h.st.Reservations {
			if r.Holder == s.Holder && containsID(s.Keys, r.Key) {
				return false
			}
		}
	}
	return true
}

// wakeStarters starts each item waiting to start whose waits are over, first approved
// first, after checking its estimate again. Callers hold h.mu.
func (h *Hub) wakeStarters() {
	var ws []*Item
	for _, it := range h.st.Items {
		if it.Status == StWaiting {
			ws = append(ws, it)
		}
	}
	sort.SliceStable(ws, func(i, j int) bool { return h.approvedBefore(ws[i], ws[j]) })
	for _, it := range ws {
		if !h.startWaitsOver(it) || len(h.prereqsPending(it)) > 0 {
			continue // its prerequisites must be committed too (prereq.go)
		}
		if it.Worker == "" && len(it.StartWaits) == 0 {
			// It waited only for its prerequisites and never started: a fresh start.
			it.Status, it.HoldReason = StReady, ""
			h.st.log(it.ID, "starts: its prerequisites are committed ("+strings.Join(it.Prereqs, ", ")+")")
			h.changed()
			h.poke()
			continue
		}
		var ended []string
		for _, s := range it.StartWaits {
			if s.Item != "" {
				ended = append(ended, s.Item)
			} else {
				ended = append(ended, s.Holder+"'s reservation")
			}
		}
		after := ""
		if len(it.Prereqs) > 0 {
			ended = append(ended, "the work of its prerequisites ("+strings.Join(it.Prereqs, ", ")+") is committed")
			after = prereqBrief(h.priorsOf(it))
		}
		it.StartWaits = h.startOverlaps(it)
		if len(it.StartWaits) > 0 {
			h.st.log(it.ID, "still waiting to start: "+h.startWaitText(it))
			h.changed()
			continue
		}
		it.GoAhead = true
		msg := fmt.Sprintf("What you waited for has ended: %s. Your estimate is kept (%s), and no other work expects or holds "+
			"those files now: go ahead with work item %s. Reserve each file before you change it (imgr reserve); "+
			"add any file outside the estimate first with imgr expect PATH.\n%s%s",
			strings.Join(ended, ", "), strings.Join(it.expectedPaths(), ", "), it.ID, after, h.overturnsFor(it))
		it.Pending = wrapHub(strings.TrimRight(msg, "\n"))
		it.Status, it.HoldReason = StReady, ""
		if w := h.st.worker(it.Worker); w != nil && w.State != WEnded {
			w.State = WParked
		}
		h.st.log(it.ID, "starts: "+strings.Join(ended, ", ")+" ended")
		h.changed()
		h.poke()
	}
}

// --- what the owner sees ----------------------------------------------------------------

// startWaitText names what an item waits for before it starts: "W-A (title, running) to
// end (a.go, b.go)". Callers hold h.mu.
func (h *Hub) startWaitText(it *Item) string {
	parts := h.prereqWaitParts(it) // its prerequisites not yet committed (prereq.go)
	prereqs := len(parts) > 0
	for _, s := range it.StartWaits {
		if o := h.st.item(s.Item); prereqs && o != nil && o.Ended() {
			continue // over; it still waits for its prerequisites
		}
		files := strings.Join(s.Paths, ", ")
		if s.Item == "" {
			parts = append(parts, fmt.Sprintf("%s to release %s (reserved outside any work item)", s.Holder, files))
			continue
		}
		desc := s.Item
		if o := h.st.item(s.Item); o != nil {
			desc = fmt.Sprintf("%s (%s, %s)", o.ID, o.Title, statusLabel(o.Status))
		}
		parts = append(parts, fmt.Sprintf("%s to end (%s)", desc, files))
	}
	if len(parts) == 0 {
		return ""
	}
	return "waits for " + strings.Join(parts, "; ")
}

// startStuckParts are the parts of what a waiting-to-start item waits for that won't end
// without the owner (R-R7KW): files an item holds or expects while it waits for the owner
// (held, after a failed or interrupted run, parked on a question, or proposed), and files
// still reserved for an item that has ended or for no item, which nobody releases but the
// owner. Files a live item holds while it works aren't among them: that wait ends on its own.
// Callers hold h.mu.
func (h *Hub) startStuckParts(it *Item) []string {
	if it.Status != StWaiting {
		return nil
	}
	var parts []string
	for _, s := range it.StartWaits {
		files := strings.Join(s.Paths, ", ")
		if s.Item != "" {
			o := h.st.item(s.Item)
			if o == nil || o.Ended() {
				continue // over: its files are released, and the item starts on its own
			}
			if state, needs := h.holderState(o.Worker, o.ID); needs {
				parts = append(parts, fmt.Sprintf("%s (%s, %s) to end (%s), which %s", o.ID, o.Title, statusLabel(state), files, needsOwnerText(state)))
			}
			continue
		}
		for _, r := range h.st.Reservations {
			if r.Holder != s.Holder || !containsID(s.Keys, r.Key) {
				continue
			}
			if ri := h.st.item(r.Item); ri != nil {
				parts = append(parts, fmt.Sprintf("%s to release %s, kept for %s (%s, %s), which has ended without releasing them; release them with imgr release %s",
					s.Holder, files, ri.ID, ri.Title, statusLabel(ri.Status), s.Holder))
			} else {
				parts = append(parts, fmt.Sprintf("%s to release %s, reserved outside any work item; release them with imgr release %s", s.Holder, files, s.Holder))
			}
			break
		}
	}
	return parts
}

// startStuckText says, for the inbox, which of a waiting-to-start item's file waits won't end
// without the owner; empty when none. Callers hold h.mu.
func (h *Hub) startStuckText(it *Item) string {
	parts := h.startStuckParts(it)
	if len(parts) == 0 {
		return ""
	}
	return "it waits for " + strings.Join(parts, "; ")
}

// notBlockingText says that a waiting-to-start item's expected files block no item that has
// started (I-F97Q). They can still keep a later-approved item waiting to start (startOverlaps).
const notBlockingText = "While it waits to start, its expected files don't block any item that has started; before it starts it checks them again."

// statusLabel is how a status reads in the views.
func statusLabel(s string) string {
	if s == StWaiting {
		return "waiting to start"
	}
	return s
}

// reservedOf are the item's reservations, by path. Callers hold h.mu.
func (h *Hub) reservedOf(it *Item) []Reservation {
	var out []Reservation
	for _, r := range h.st.Reservations {
		if r.Item == it.ID {
			out = append(out, *r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// filesText is what `imgr show` says about an item's expected and reserved files. Callers hold h.mu.
func (h *Hub) filesText(it *Item) string {
	var b strings.Builder
	if len(it.Expected) > 0 {
		fmt.Fprintf(&b, "Expected files: %s\n", strings.Join(it.expectedPaths(), ", "))
	} else if !it.Ended() && it.Status != StProposed {
		b.WriteString("Expected files: no estimate yet\n")
	}
	var res []string
	for _, r := range h.reservedOf(it) {
		res = append(res, r.Path)
	}
	if len(res) > 0 {
		fmt.Fprintf(&b, "Reserved files: %s\n", strings.Join(res, ", "))
	}
	if it.Status == StWaiting {
		fmt.Fprintf(&b, "Waiting to start: %s. It starts on its own when nothing holds it back.\n", h.startWaitText(it))
	}
	if it.waitsToStart() && len(it.Expected) > 0 {
		b.WriteString(notBlockingText + "\n")
	}
	return b.String()
}
