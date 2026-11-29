package hub

import (
	"strings"
	"testing"
)

// The inbox's Blocked or waiting holds only what the owner can act on (R-R7KW, W-7G49): a
// wait that ends on its own is on the work list alone.

// splitHome cuts the home page into its inbox and its work list (from "Work items" on).
func splitHome(page string) (inbox, list string) {
	i := strings.Index(page, "<h2>Work items</h2>")
	if i < 0 {
		return page, ""
	}
	return page[:i], page[i:]
}

// notInInbox checks that neither imgr inbox nor the inbox page lists the item, and that the
// page draws no Blocked or waiting section.
func notInInbox(t *testing.T, h *Hub, id, what string) {
	t.Helper()
	if s := h.InboxText(); strings.Contains(s, id) {
		t.Errorf("imgr inbox lists %s (%s):\n%s", id, what, s)
	}
	inbox, _ := splitHome(prInbox(h))
	if strings.Contains(inbox, id) || strings.Contains(inbox, "Blocked or waiting") {
		t.Errorf("the inbox page lists %s (%s):\n%s", id, what, inbox)
	}
}

// inInbox checks that both list the item under Blocked or waiting, with the words given.
func inInbox(t *testing.T, h *Hub, id string, wants ...string) {
	t.Helper()
	mustHave(t, "imgr inbox", h.InboxText(), append([]string{id + " (item " + id + ") is blocked waiting to start"}, wants...)...)
	inbox, _ := splitHome(prInbox(h))
	mustHave(t, "the inbox page", inbox, append([]string{"<h2>Blocked or waiting (1)</h2>", `data-part="waiting-` + id + `"`}, wants...)...)
}

// An item waiting on files a live item holds isn't in the inbox; once that item waits for the
// owner (held after a failed run), it is, naming the item, without a reload (the page's
// version moves on); when the holder is stopped, the files are released and it starts.
func TestInboxStartWaitOnHeldHolder(t *testing.T) {
	h := expectHub(t, "W-AAAA", "W-BBBB")
	ok(t)(h.expectReserve("w-aaaa", []string{"x.go"}, ""))
	ok(t)(h.Expect("w-bbbb", []string{"x.go", "y.go"}))
	h.runEnds(t, "W-BBBB")
	if s := h.status("W-BBBB"); s != StWaiting {
		t.Fatalf("W-BBBB is %s", s)
	}
	notInInbox(t, h, "W-BBBB", "files held by a running item")
	if s := h.InboxText(); s != "Nothing waits for you." {
		t.Errorf("an otherwise empty inbox says:\n%s", s)
	}
	if inbox, _ := splitHome(prInbox(h)); !strings.Contains(inbox, "Nothing waits for you.") {
		t.Errorf("an otherwise empty inbox page doesn't say nothing waits:\n%s", inbox)
	}

	h.mu.Lock()
	v0 := h.version
	h.st.item("W-AAAA").Status, h.st.item("W-AAAA").HoldReason = StHeld, "the run failed"
	h.changed()
	moved := h.version > v0
	h.mu.Unlock()
	if !moved {
		t.Error("the page's version didn't move on")
	}
	inInbox(t, h, "W-BBBB", "W-AAAA (item W-AAAA, held) to end (x.go), which is held for you")

	ok(t)(h.StopItem("W-AAAA"))
	if s := h.status("W-BBBB"); s == StWaiting {
		t.Fatalf("W-BBBB still waits after W-AAAA was stopped")
	}
	notInInbox(t, h, "W-BBBB", "after its holder was stopped")
}

// Files still reserved for an item that has ended (its worker had ended already, so nothing
// released them) won't be released without the owner: the waiting item is in the inbox,
// naming that item; releasing the worker lets it start.
func TestInboxStartWaitOnEndedHolder(t *testing.T) {
	h := expectHub(t, "W-AAAA", "W-BBBB")
	ok(t)(h.expectReserve("w-aaaa", []string{"x.go"}, ""))
	ok(t)(h.Expect("w-bbbb", []string{"x.go"}))
	h.runEnds(t, "W-BBBB")
	h.mu.Lock()
	h.st.worker("w-aaaa").State = WEnded
	h.endItem(h.st.item("W-AAAA"), StFailed)
	h.changed()
	h.mu.Unlock()
	if s := h.status("W-BBBB"); s != StWaiting {
		t.Fatalf("W-BBBB is %s", s)
	}
	inInbox(t, h, "W-BBBB", "w-aaaa to release x.go, kept for W-AAAA (item W-AAAA, failed), which has ended without releasing them",
		"imgr release w-aaaa")
	ok(t)(h.ReleaseWorker("w-aaaa"))
	if s := h.status("W-BBBB"); s == StWaiting {
		t.Fatalf("W-BBBB still waits after the files were released")
	}
	notInInbox(t, h, "W-BBBB", "after the release")
}

// A blocked item waiting on a file still reserved for an ended item is in the inbox as blocked.
func TestInboxBlockedOnEndedHolder(t *testing.T) {
	h := expectHub(t, "W-AAAA", "W-CCCC")
	ok(t)(h.expectReserve("w-aaaa", []string{"x.go"}, ""))
	ok(t)(h.Expect("w-cccc", []string{"z.go"}))
	ok(t)(h.Wait("w-cccc", []string{"x.go"}, ""))
	h.runEnds(t, "W-CCCC")
	if s := h.status("W-CCCC"); s != StBlocked {
		t.Fatalf("W-CCCC is %s", s)
	}
	if s := h.InboxText(); strings.Contains(s, "W-CCCC") {
		t.Errorf("imgr inbox lists an item blocked on a running one:\n%s", s)
	}
	h.mu.Lock()
	h.st.worker("w-aaaa").State = WEnded
	h.endItem(h.st.item("W-AAAA"), StStopped)
	h.changed()
	h.mu.Unlock()
	want := "x.go, held by w-aaaa, kept for W-AAAA (item W-AAAA, stopped), which has ended without releasing it; release it with imgr release w-aaaa"
	mustHave(t, "imgr inbox", h.InboxText(), "W-CCCC (item W-CCCC) is blocked: "+want)
	inbox, _ := splitHome(prInbox(h))
	mustHave(t, "the inbox page", inbox, "<h2>Blocked or waiting (1)</h2>", `data-part="blocked-W-CCCC"`, want)
}

// When a prerequisite fails while the page is open, the item waiting on it moves into the
// section at once: the page's version moves on, and the page then lists it.
func TestInboxPrereqFailsLive(t *testing.T) {
	h := prereqHub(t, "W-ITEM", "W-AAAA")
	h.setStatus("W-AAAA", StRunning, false)
	ok(t)(h.ChangePrereqs("W-ITEM", []string{"W-AAAA"}, nil))
	ok(t)(h.Approve("W-ITEM"))
	notInInbox(t, h, "W-ITEM", "a running prerequisite")
	h.mu.Lock()
	v0 := h.version
	h.endItem(h.st.item("W-AAAA"), StFailed)
	h.changed()
	moved := h.version > v0
	h.mu.Unlock()
	if !moved {
		t.Error("the page's version didn't move on")
	}
	inInbox(t, h, "W-ITEM", "W-AAAA (item W-AAAA, failed)", "never be committed")
}
