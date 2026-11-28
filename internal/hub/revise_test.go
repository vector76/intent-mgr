package hub

import (
	"net/url"
	"strings"
	"testing"
)

// Revising or dropping a proposed work item before its checks are approved (R-YHG0).

// reviseHub has a project "notes" with an approved item whose worker is held (for a worker's
// token), and the project's steward, kept from taking turns. It returns the approved item's ID
// and the steward's token.
func reviseHub(t *testing.T) (*testHub, string, string) {
	th := newTestHub(t, "noreport")
	approved := th.addItem(makeProject(t, false))
	th.waitStatus(approved, StHeld)
	th.mu.Lock()
	s := th.stewardFor(th.st.project(th.st.item(approved).Project))
	s.State = "running"
	tok := s.Token
	th.mu.Unlock()
	return th, approved, tok
}

// propose has the steward propose an item and returns its ID.
func (th *testHub) propose(stok string) string {
	code, out := th.call("POST", "/v1/items/propose", map[string]any{"title": "Import", "goal": "Add import.",
		"checks": "import reads a file"}, stok)
	if code != 200 {
		th.t.Fatalf("propose: %d %s", code, out)
	}
	return strings.Fields(out)[2]
}

// Check 1: the steward changes the title, goal and checks; the item shows the new text, and its
// history lists each revision and what changed.
func TestReviseProposedItem(t *testing.T) {
	th, _, stok := reviseHub(t)
	id := th.propose(stok)
	code, out := th.call("POST", "/v1/items/"+id+"/revise", map[string]any{"title": "Import notes", "checks": "import reads a CSV file"}, stok)
	if code != 200 || !strings.Contains(out, "changed the title (was \"Import\") and acceptance checks") {
		t.Fatalf("revise: %d %s", code, out)
	}
	code, out = th.call("POST", "/v1/items/"+id+"/revise", map[string]any{"goal": "Add `import PATH` for CSV files."}, stok)
	if code != 200 || !strings.Contains(out, "changed the goal") {
		t.Fatalf("revise goal: %d %s", code, out)
	}
	it := th.item(id)
	if it.Title != "Import notes" || it.Goal != "Add `import PATH` for CSV files." || it.Checks != "import reads a CSV file" || it.Status != StProposed {
		t.Errorf("item after revising: %+v", it)
	}
	h := th.history(id)
	if !strings.Contains(h, "revised by the steward: changed the title (was \"Import\") and acceptance checks\n") ||
		!strings.Contains(h, "revised by the steward: changed the goal\n") {
		t.Errorf("history:\n%s", h)
	}
	page := th.page("/items/" + id)
	for _, want := range []string{"Import notes", "for CSV files.", "import reads a CSV file", "changed the goal",
		"To change the goal or checks, ask the steward in the chat.", ">Drop</button>", ">Approve the checks</button>"} {
		if !strings.Contains(page, want) {
			t.Errorf("item page lacks %q", want)
		}
	}
	// Nothing to change, or an empty value, is refused.
	if code, _ := th.call("POST", "/v1/items/"+id+"/revise", map[string]any{}, stok); code != 400 {
		t.Errorf("an empty revision: %d", code)
	}
	if code, _ := th.call("POST", "/v1/items/"+id+"/revise", map[string]any{"checks": " "}, stok); code != 400 {
		t.Errorf("empty checks: %d", code)
	}
	if code, _ := th.call("POST", "/v1/items/"+id+"/revise", map[string]any{"title": "Import notes"}, stok); code != 409 {
		t.Errorf("the same title again: %d", code)
	}
}

// Check 2: once the checks are approved, or for an item that isn't proposed, revising is refused
// with a plain reason and nothing changes.
func TestReviseRefusedAfterApproval(t *testing.T) {
	th, approved, stok := reviseHub(t)
	id := th.propose(stok)
	th.must("POST", "/v1/items/"+id+"/approve", nil)
	for _, x := range []string{id, approved} {
		before, hist := th.item(x), th.history(x)
		code, out := th.call("POST", "/v1/items/"+x+"/revise", map[string]any{"title": "Other", "checks": "other"}, stok)
		if code != 409 || !strings.Contains(out, "approved its acceptance checks") {
			t.Errorf("revising %s: %d %s", x, code, out)
		}
		after := th.item(x)
		if after.Title != before.Title || after.Checks != before.Checks || th.history(x) != hist {
			t.Errorf("%s changed though refused: %+v", x, after)
		}
	}
	// Dropped, so no longer proposed: also refused.
	d := th.propose(stok)
	th.must("POST", "/v1/items/"+d+"/stop", nil)
	if code, out := th.call("POST", "/v1/items/"+d+"/revise", map[string]any{"title": "Other"}, stok); code != 409 || !strings.Contains(out, "it is dropped, not proposed") {
		t.Errorf("revising a dropped item: %d %s", code, out)
	}
}

// Check 3: the owner's Drop button ends a proposed item; no worker starts, the list shows it as
// dropped, and it can be archived.
func TestOwnerDropsProposedItem(t *testing.T) {
	th, _, stok := reviseHub(t)
	id := th.propose(stok)
	loc := th.uiForm("/ui/items/"+id+"/stop", url.Values{"back": {"/items/" + id}})
	if !strings.Contains(loc, "msg=") || !strings.Contains(loc, "dropped") {
		t.Fatalf("drop redirect: %s", loc)
	}
	it := th.item(id)
	if it.Status != StDropped || it.Worker != "" || it.EndedAt == "" {
		t.Errorf("after the drop: %+v", it)
	}
	if !strings.Contains(th.history(id), "dropped by the owner") {
		t.Errorf("history:\n%s", th.history(id))
	}
	if list := th.must("GET", "/v1/items", nil); !strings.Contains(list, id) || !strings.Contains(list, "dropped") {
		t.Errorf("list:\n%s", list)
	}
	if page := th.page("/"); !strings.Contains(page, "dropped") {
		t.Error("the work list page doesn't show it as dropped")
	}
	if page := th.page("/items/" + id); strings.Contains(page, ">Drop</button>") || !strings.Contains(page, ">Archive</button>") {
		t.Error("a dropped item's page should offer Archive and no Drop")
	}
	// Approving it now is refused, and it never gets a worker.
	if code, _ := th.call("POST", "/v1/items/"+id+"/approve", nil, ""); code != 409 {
		t.Errorf("approving a dropped item: %d", code)
	}
	th.must("POST", "/v1/archive", map[string]any{"items": []string{id}})
	if th.item(id).ArchivedAt == "" {
		t.Error("not archived")
	}
	if th.item(id).Worker != "" {
		t.Error("a worker started for a dropped item")
	}
	th.mu.Lock()
	inbox := strings.Join(th.st.steward(it.Project).Inbox, "\n")
	th.mu.Unlock()
	if !strings.Contains(inbox, "The owner dropped work item "+id) {
		t.Errorf("the steward wasn't told: %q", inbox)
	}
}

// Check 4: the steward drops a proposed item with a reason, which the history shows; dropping
// one that isn't proposed is refused.
func TestStewardDropsProposedItem(t *testing.T) {
	th, approved, stok := reviseHub(t)
	id := th.propose(stok)
	if code, _ := th.call("POST", "/v1/items/"+id+"/drop", map[string]any{"reason": " "}, stok); code != 400 {
		t.Errorf("a drop with no reason: %d", code)
	}
	code, out := th.call("POST", "/v1/items/"+id+"/drop", map[string]any{"reason": "the owner no longer wants import"}, stok)
	if code != 200 {
		t.Fatalf("drop: %d %s", code, out)
	}
	if th.item(id).Status != StDropped || !strings.Contains(th.history(id), "dropped by the steward: the owner no longer wants import") {
		t.Errorf("after the drop: %s\n%s", th.item(id).Status, th.history(id))
	}
	if !strings.Contains(th.page("/items/"+id), "the owner no longer wants import") {
		t.Error("the item page doesn't show the reason")
	}
	for _, x := range []string{id, approved} {
		before := th.item(x).Status
		if code, out := th.call("POST", "/v1/items/"+x+"/drop", map[string]any{"reason": "again"}, stok); code != 409 {
			t.Errorf("dropping %s (%s): %d %s", x, before, code, out)
		}
		if th.item(x).Status != before {
			t.Errorf("%s changed though refused", x)
		}
	}
}

// Check 6: workers can neither revise nor drop items.
func TestWorkersCannotReviseOrDrop(t *testing.T) {
	th, _, stok := reviseHub(t)
	id := th.propose(stok)
	wtok := th.workerToken()
	if code, _ := th.call("POST", "/v1/items/"+id+"/revise", map[string]any{"title": "Mine"}, wtok); code != 403 {
		t.Errorf("a worker revised: %d", code)
	}
	if code, _ := th.call("POST", "/v1/items/"+id+"/drop", map[string]any{"reason": "mine"}, wtok); code != 403 {
		t.Errorf("a worker dropped: %d", code)
	}
	if code, _ := th.call("POST", "/v1/items/"+id+"/stop", nil, wtok); code != 403 {
		t.Errorf("a worker stopped: %d", code)
	}
	if it := th.item(id); it.Status != StProposed || it.Title != "Import" {
		t.Errorf("changed by a worker: %+v", it)
	}
}
