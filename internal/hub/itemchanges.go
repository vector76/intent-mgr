package hub

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Work items' state changes, listed in the steward's turns (R-WP0R, I-BDR1). Each time the
// hub saves its state it compares every item's state with the one it last saw, and stamps a
// change with the time and the hub's change count. A steward's turn then lists, before
// everything else it carries, each item of its project that changed since that chat's
// previous turn, one line each with only its latest state. The changes never start a turn by
// themselves: they are read when a turn starts for another reason.

// maxChangeLines is how many items a turn's list names before it points to imgr items.
const maxChangeLines = 30

// stateKey is what counts as an item's state: its status, and for a done item whether and
// where it was committed. Callers hold h.mu.
func stateKey(it *Item) string {
	k := it.Status
	if it.Status == StDone {
		switch {
		case it.Commit != "":
			k += " " + it.Commit
		case it.Uncommitted:
			k += " uncommitted"
		}
	}
	return k
}

// ItemState is an item's latest state change: its state as last seen, when it changed to
// that, and the hub's change count then (0 for a state from before the hub counted).
type ItemState struct {
	Key string
	At  string `json:",omitempty"`
	Seq int    `json:",omitempty"`
}

// trackItemStates stamps each item whose state changed since it was last seen, and forgets
// items that are gone. The first time (a new hub, or one from before this was counted) it
// takes the items' states as they are, so they aren't listed as changes. Callers hold h.mu.
func (h *Hub) trackItemStates() {
	if h.st.ItemStates == nil {
		h.st.ItemStates = map[string]*ItemState{}
	}
	at, seen := now(), map[string]bool{}
	for _, it := range h.st.Items {
		seen[it.ID] = true
		k := stateKey(it)
		if s := h.st.ItemStates[it.ID]; s != nil && s.Key == k {
			continue
		}
		s := &ItemState{Key: k}
		if h.st.StatesTracked {
			h.st.StateSeq++
			s.At, s.Seq = at, h.st.StateSeq
		}
		h.st.ItemStates[it.ID] = s
	}
	for id := range h.st.ItemStates {
		if !seen[id] {
			delete(h.st.ItemStates, id)
		}
	}
	h.st.StatesTracked = true
}

// stateText is an item's state in a few words: the commit for a committed item, why for one
// that failed, was stopped or is held. Callers hold h.mu.
func stateText(it *Item) string {
	switch it.Status {
	case StDone:
		switch {
		case it.Commit != "":
			return "committed as " + shortCommit(it.Commit)
		case it.Uncommitted:
			return "done, not committed yet (commit per item is off)"
		}
		return "done"
	case StFailed:
		if why := oneLine(it.Report, 120); why != "" {
			return "failed: " + why
		}
		return "failed"
	case StStopped:
		return "stopped by the owner"
	case StDropped:
		return "dropped before its checks were approved"
	case StHeld:
		if why := oneLine(it.HoldReason, 120); why != "" {
			return "held: " + why
		}
		return "held for the owner"
	case StParked:
		return "parked: a question waits for the owner"
	case StBlocked:
		return "blocked: its worker waits for files another holds"
	case StWaiting:
		return "waiting to start"
	case StReady:
		if it.Worker == "" {
			return "approved, ready to start"
		}
		return "ready to resume"
	case StProposed:
		return "proposed, checks not yet approved"
	}
	return it.Status
}

func shortCommit(c string) string {
	if len(c) > 10 {
		return c[:10]
	}
	return c
}

// changeTime is a change's time as the list shows it.
func changeTime(at string) string {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return at
	}
	return t.UTC().Format("2006-01-02 15:04 UTC")
}

// itemChanges is the list for a steward's turn: each item of the project whose state changed
// after the change count since, oldest change first, or "" when none did. Callers hold h.mu.
func (h *Hub) itemChanges(project string, since int) string {
	var its []*Item
	for _, it := range h.st.Items {
		if s := h.st.ItemStates[it.ID]; it.Project == project && s != nil && s.Seq > since {
			its = append(its, it)
		}
	}
	if len(its) == 0 {
		return ""
	}
	seq := func(it *Item) int { return h.st.ItemStates[it.ID].Seq }
	sort.SliceStable(its, func(i, j int) bool { return seq(its[i]) < seq(its[j]) })
	var b strings.Builder
	b.WriteString("Work items whose state changed since your previous turn (the latest change of each; " +
		"check with imgr items or imgr show ITEM before you say where an item stands):\n")
	more := 0
	if len(its) > maxChangeLines {
		more = len(its) - maxChangeLines
		its = its[more:]
		fmt.Fprintf(&b, "- (%d earlier changes not shown: imgr items lists every item)\n", more)
	}
	for _, it := range its {
		fmt.Fprintf(&b, "- %s %s %q: %s\n", changeTime(h.st.ItemStates[it.ID].At), it.ID, oneLine(it.Title, 80), stateText(it))
	}
	return strings.TrimRight(b.String(), "\n")
}
