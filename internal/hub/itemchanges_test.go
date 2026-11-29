package hub

import (
	"strings"
	"testing"
	"time"
)

// Steward turns list each work item's latest state change since the chat's previous turn
// (R-WP0R).

const changesHead = "Work items whose state changed since your previous turn"

// setItem changes an item as the hub would, then saves, which is where changes are seen.
func (th *testHub) setItem(id string, f func(it *Item)) {
	th.mu.Lock()
	defer th.mu.Unlock()
	f(th.st.item(id))
	th.changed()
}

// turnWith is the steward turn's message that carries the owner's message id.
func (th *testHub) turnWith(kind, id string) string {
	th.t.Helper()
	for _, m := range th.messages("steward-" + kind) {
		if strings.Contains(m, "Message "+id+" from the owner:") {
			return m
		}
	}
	th.t.Fatalf("no steward %s turn carries %s", kind, id)
	return ""
}

func TestStewardTurnListsItemChanges(t *testing.T) {
	th := newTestHub(t, "noreport")
	root := makeProject(t, true)
	th.must("POST", "/v1/projects", map[string]any{"path": root, "name": "notes"})
	th.mu.Lock()
	th.st.Settings.Stopped = true // the test moves items itself; no worker starts (the steward still runs)
	th.mu.Unlock()
	add := func(title string) string {
		return th.newItem(NewItem{Project: "notes", Title: title, Goal: "Do it.", Checks: "it works", Cites: []string{"R-AB12"}})
	}
	a, b, c, d := add("Add export"), add("Add import"), add("Add search"), add("Add tags")

	// The first turn of a chat carries no list, though the items are new.
	m1 := th.send("Hello.")
	th.waitReply(m1)
	if first := th.turnWith("start", m1); strings.Contains(first, changesHead) {
		t.Errorf("the first turn carries a list:\n%s", first)
	}

	// a is approved, starts and is committed; b fails; d is stopped; c doesn't change.
	for _, st := range []string{StReady, StRunning} {
		th.setItem(a, func(it *Item) { it.Status, it.ApprovedAt = st, now() })
	}
	th.setItem(a, func(it *Item) { it.Status, it.Commit, it.EndedAt = StDone, "abc1234def5678", now() })
	th.setItem(b, func(it *Item) { it.Status, it.Report = StRunning, "" })
	th.setItem(b, func(it *Item) { it.Status, it.Report = StFailed, "the tests would not build" })
	th.setItem(d, func(it *Item) { it.Status = StStopped })

	// State changes alone start no turn.
	runs := th.steward().Runs
	time.Sleep(300 * time.Millisecond)
	if s := th.steward(); s.Runs != runs || s.State != "idle" || len(s.Inbox) != 0 {
		t.Fatalf("a state change started a turn or queued something: %+v", s)
	}

	m2 := th.send("Where are we?")
	th.waitReply(m2)
	turn := th.turnWith("resume", m2)
	open, list, msg := strings.Index(turn, "<"+hubTag+">"), strings.Index(turn, changesHead), strings.Index(turn, "Message "+m2)
	if open < 0 || list < open || msg < list || !strings.Contains(turn[msg:], "</"+hubTag+">") {
		t.Fatalf("the list isn't inside the hub message, before the owner's:\n%s", turn)
	}
	lines := turn[list:msg]
	for _, want := range []string{
		a + ` "Add export": committed as abc1234def`,
		b + ` "Add import": failed: the tests would not build`,
		d + ` "Add tags": stopped by the owner`,
		time.Now().UTC().Format("2006-01-02"),
	} {
		if !strings.Contains(lines, want) {
			t.Errorf("the list lacks %q:\n%s", want, lines)
		}
	}
	if strings.Contains(lines, c) {
		t.Errorf("an item that didn't change is listed:\n%s", lines)
	}
	if strings.Count(lines, a) != 1 || strings.Count(lines, b) != 1 || strings.Contains(lines, "running") {
		t.Errorf("not only the latest change per item:\n%s", lines)
	}
	if strings.Index(lines, a) > strings.Index(lines, d) {
		t.Errorf("not in the order they changed:\n%s", lines)
	}

	// The owner's stored words are only what the owner typed.
	th.mu.Lock()
	stored := th.st.chat(m2).Text
	th.mu.Unlock()
	if stored != "Where are we?" {
		t.Errorf("the owner's message holds more than their words: %q", stored)
	}

	// No changes, no list.
	m3 := th.send("Thanks.")
	th.waitReply(m3)
	if turn := th.turnWith("resume", m3); strings.Contains(turn, changesHead) {
		t.Errorf("a turn with no changes carries a list:\n%s", turn)
	}

	// A new chat: the old chat's pending lines aren't carried, and its first turn has none.
	th.setItem(c, func(it *Item) { it.Status, it.ApprovedAt = StReady, now() })
	th.must("POST", "/v1/chat", map[string]any{"project": "notes", "new": true})
	m4 := th.send("Fresh start.")
	th.waitReply(m4)
	if turn := th.turnWith("start", m4); strings.Contains(turn, changesHead) {
		t.Errorf("a new chat's first turn carries a list:\n%s", turn)
	}
	m5 := th.send("And now?")
	th.waitReply(m5)
	if turn := th.turnWith("resume", m5); strings.Contains(turn, changesHead) {
		t.Errorf("the old chat's change was carried into the new chat:\n%s", turn)
	}
	th.setItem(c, func(it *Item) { it.Status, it.HoldReason = StHeld, "no report" })
	m6 := th.send("And now?")
	th.waitReply(m6)
	if turn := th.turnWith("resume", m6); !strings.Contains(turn, c+` "Add search": held: no report`) {
		t.Errorf("the new chat's second turn lacks the change:\n%s", turn)
	}
}

// An item's states before the hub began counting changes aren't listed as changes.
func TestItemStatesBaseline(t *testing.T) {
	h := &Hub{st: &State{Items: []*Item{{ID: "W-AAAA", Project: "p", Status: StDone, Commit: "abc"}}}}
	h.trackItemStates()
	if h.st.StateSeq != 0 || h.itemChanges("p", 0) != "" {
		t.Fatalf("the baseline counted as a change: %d %q", h.st.StateSeq, h.itemChanges("p", 0))
	}
	h.st.Items = append(h.st.Items, &Item{ID: "W-BBBB", Project: "p", Title: "New", Status: StProposed})
	h.trackItemStates()
	if got := h.itemChanges("p", 0); !strings.Contains(got, `W-BBBB "New": proposed`) || strings.Contains(got, "W-AAAA") {
		t.Errorf("after the baseline: %q", got)
	}
}

func TestItemChangesCapped(t *testing.T) {
	h := &Hub{st: &State{StatesTracked: true}}
	for i := 0; i < maxChangeLines+5; i++ {
		h.st.Items = append(h.st.Items, &Item{ID: "W-" + string(rune('A'+i%26)) + string(rune('A'+i/26)), Project: "p", Status: StReady})
	}
	h.trackItemStates()
	got := h.itemChanges("p", 0)
	if !strings.Contains(got, "5 earlier changes not shown") || strings.Count(got, "\n- ") != maxChangeLines+1 {
		t.Errorf("cap:\n%s", got)
	}
}
