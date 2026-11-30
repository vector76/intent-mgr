package hub

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// hideHub is a hub with two projects, A (P-1) and B (P-2), and no items.
func hideHub(t *testing.T) *Hub {
	t.Helper()
	h := waitHub(t)
	h.st.Projects = append(h.st.Projects, &Project{ID: "P-2", Name: "b", Path: t.TempDir()})
	h.st.Projects[0].Name = "a"
	return h
}

func homeOf(t *testing.T, h *Hub) string {
	t.Helper()
	rec := httptest.NewRecorder()
	h.uiPage("home")(rec, httptest.NewRequest("GET", "/", nil))
	return rec.Body.String()
}

func chatOf(t *testing.T, h *Hub, project string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/chat/"+project, nil)
	r.SetPathValue("id", project)
	h.uiPage("chat")(rec, r)
	return rec.Body.String()
}

func addItem(h *Hub, id, project, status string) *Item {
	it := &Item{ID: id, Project: project, Title: "item " + id, Status: status}
	h.st.Items = append(h.st.Items, it)
	return it
}

// R-70NW check 1: the setting is the hub's, saved in its state, so it survives a restart and
// is the same in every browser; the Projects page has a show/hide selection on each row, and
// its form changes the setting at once.
func TestHideProjectPersists(t *testing.T) {
	h := hideHub(t)
	page := func() string {
		rec := httptest.NewRecorder()
		h.uiPage("projects")(rec, httptest.NewRequest("GET", "/projects", nil))
		return rec.Body.String()
	}
	p := page()
	mustHave(t, "projects page", p, `action="/ui/projects/a/visibility"`, `action="/ui/projects/b/visibility"`,
		`<option value="show" selected>show</option><option value="hide">hide</option>`,
		`onchange="this.form.requestSubmit()"`) // sent by the page's own submit handler, so only the right half changes

	// The row's form, as the browser sends it.
	form := url.Values{"visibility": {"hide"}, "back": {"/projects"}}
	loc := uiPost(h, "/ui/projects/b/visibility", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	mustHave(t, "the form's answer", loc, "/projects?msg=Project b is hidden")
	if !h.st.project("b").Hidden {
		t.Fatal("b isn't hidden after the form")
	}
	mustHave(t, "projects page, b hidden", page(), `<option value="show">show</option><option value="hide" selected>hide</option>`)

	// A restart: a new hub on the same data folder.
	h2, err := New(Config{Dir: h.cfg.Dir})
	if err != nil {
		t.Fatal(err)
	}
	if p := h2.st.project("b"); p == nil || !p.Hidden {
		t.Fatalf("after a restart b isn't hidden: %+v", p)
	}
	if h2.st.project("a").Hidden {
		t.Fatal("after a restart a is hidden")
	}

	out := ok(t)(h2.SetProjectHidden("b", "show"))
	mustHave(t, "show", out, "Project b is shown.")
	if _, err := h2.SetProjectHidden("b", "sideways"); err == nil {
		t.Error("a bad value was accepted")
	}
	h3, err := New(Config{Dir: h.cfg.Dir})
	if err != nil {
		t.Fatal(err)
	}
	if h3.st.project("b").Hidden {
		t.Fatal("shown again, but hidden after a restart")
	}
	// The API's project settings carry it too.
	mustHave(t, "project settings", ok(t)(h3.ProjectSettings("b", "", "hide")), "commit per item is on", "Project b is hidden")
}

// R-70NW checks 2, 3 and 5: the steward's list of projects leaves out a hidden project with
// nothing active, offers it while it has an active item or an inbox item, and a chat open on a
// hidden project stays open.
func TestHiddenProjectInStewardList(t *testing.T) {
	h := hideHub(t)
	link := `<option value="/chat/b">b</option>`
	mustHave(t, "both shown", chatOf(t, h, "a"), "Steward of", link)

	ok(t)(h.SetProjectHidden("b", "hide"))
	addItem(h, "W-DONE", "P-2", StDone)
	if c := chatOf(t, h, "a"); strings.Contains(c, link) {
		t.Errorf("b is hidden with nothing active, but offered:\n%s", c)
	}
	ok(t)(h.SetProjectHidden("b", "show"))
	mustHave(t, "shown again", chatOf(t, h, "a"), link)
	ok(t)(h.SetProjectHidden("b", "hide"))

	// Each kind of active item keeps b offered.
	for _, st := range []string{StProposed, StWaiting, StRunning, StHeld} {
		addItem(h, "W-ACTV", "P-2", st)
		mustHave(t, "b hidden, an item "+st, chatOf(t, h, "a"), link)
		mustHave(t, "b hidden, an item "+st+", on the work list", homeOf(t, h), `data-part="row-W-ACTV"`)
		h.st.Items = h.st.Items[:len(h.st.Items)-1]
	}
	// Done and waiting to be committed by hand.
	h.st.item("W-DONE").Uncommitted = true
	mustHave(t, "b hidden, an item waiting to be committed", chatOf(t, h, "a"), link)
	mustHave(t, "b hidden, an item waiting to be committed, on the work list", homeOf(t, h), `data-part="row-W-DONE"`)
	h.st.item("W-DONE").Uncommitted = false
	// An inbox item: a decision to confirm on an ended item.
	h.st.Decisions = append(h.st.Decisions, &Decision{ID: "PD-1", Item: "W-DONE", Status: "unconfirmed", Text: "chose x"})
	home := homeOf(t, h)
	mustHave(t, "b hidden, a decision to confirm", chatOf(t, h, "a"), link)
	mustHave(t, "b hidden, a decision to confirm, inbox and work list", home, `data-part="d-PD-1"`, `data-part="row-W-DONE"`)
	h.st.Decisions = nil
	if c := chatOf(t, h, "a"); strings.Contains(c, link) {
		t.Error("b offered with nothing active left")
	}

	// Check 5: the chat open on b stays open when b is hidden.
	c := chatOf(t, h, "b")
	mustHave(t, "b's chat, b hidden", c, "Steward of", `name="project" value="b"`, `<option value="/chat/b" selected>b</option>`, `<option value="/chat/a">a</option>`)
}

// R-70NW check 4: a hidden project's ended items are left out of the work item list, with
// "show archived" ticked or not; a shown project's are listed as before.
func TestHiddenProjectEndedItemsLeftOut(t *testing.T) {
	h := hideHub(t)
	for _, st := range []string{StDone, StStopped, StFailed, StDropped} {
		addItem(h, "W-B"+strings.ToUpper(st[:3]), "P-2", st)
		addItem(h, "W-A"+strings.ToUpper(st[:3]), "P-1", st)
	}
	addItem(h, "W-BARC", "P-2", StDone).ArchivedAt = now()
	addItem(h, "W-AARC", "P-1", StDone).ArchivedAt = now()
	h.st.Audits = append(h.st.Audits, &Audit{ID: "AU-7", Project: "P-2", State: "done", CreatedAt: now()})

	before := homeOf(t, h)
	mustHave(t, "both shown", before, "W-BDON", "W-BARC", "AU-7")
	ok(t)(h.SetProjectHidden("b", "hide"))
	home := homeOf(t, h)
	for _, it := range h.st.Items {
		in := strings.Contains(home, `data-part="row-`+it.ID+`"`)
		if it.Project == "P-2" && in {
			t.Errorf("hidden b's ended item %s is listed", it.ID)
		}
		if it.Project == "P-1" && !in {
			t.Errorf("shown a's ended item %s isn't listed", it.ID)
		}
	}
	if strings.Contains(home, "AU-7") {
		t.Error("hidden b's ended global audit is listed")
	}
	// The archived count, what "Show archived" would list, has only a's archived item.
	mustHave(t, "archived count", home, "Show archived (1)")

	// The command line's list too.
	list := h.ItemsListText("", true)
	mustHave(t, "imgr items --archived", list, "W-ADON", "W-AARC", "5 ended item(s) of hidden projects not shown")
	if strings.Contains(list, "W-BDON") || strings.Contains(list, "W-BARC") {
		t.Errorf("imgr items lists hidden b's ended items:\n%s", list)
	}
	if l := h.ItemsListText("P-2", true); !strings.Contains(l, "W-BDON") {
		t.Errorf("the steward of b doesn't see its own ended items:\n%s", l)
	}
}

// R-70NW check 6 with R-X38C: the Project column counts only projects shown, a hidden one
// with an active item counting as shown.
func TestProjectColumnCountsShownProjects(t *testing.T) {
	h := hideHub(t)
	addItem(h, "W-AONE", "P-1", StRunning)
	const header = "<th>Project</th>"
	mustHave(t, "both shown", homeOf(t, h), header)
	ok(t)(h.SetProjectHidden("b", "hide"))
	addItem(h, "W-BOLD", "P-2", StDone)
	if strings.Contains(homeOf(t, h), header) {
		t.Error("b hidden with nothing active, but the table has a Project column")
	}
	addItem(h, "W-BNEW", "P-2", StRunning)
	mustHave(t, "b hidden with an active item", homeOf(t, h), header, "W-BNEW")
}
