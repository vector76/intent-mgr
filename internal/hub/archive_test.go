package hub

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"intent-mgr/internal/cli"
)

// archiveHub has one item in each state that matters to archiving (R-QQZ1).
func archiveHub(t *testing.T) *Hub {
	t.Helper()
	dir := t.TempDir()
	h, err := New(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	ended := now()
	h.st.Projects = []*Project{{ID: "P-1", Name: "p", Path: dir}}
	h.st.Items = []*Item{
		{ID: "W-DONE", Project: "P-1", Title: "done one", Status: StDone, EndedAt: ended, Report: "All built.", ReportStatus: "done"},
		{ID: "W-STOP", Project: "P-1", Title: "stopped one", Status: StStopped, EndedAt: ended},
		{ID: "W-FAIL", Project: "P-1", Title: "failed one", Status: StFailed, EndedAt: ended},
		{ID: "W-RUNS", Project: "P-1", Title: "running one", Status: StRunning, Worker: "w-runs"},
		{ID: "W-HELD", Project: "P-1", Title: "held one", Status: StHeld, HoldReason: "a question"},
	}
	h.st.Runs = []*Run{{ID: "run-1", Item: "W-DONE", Worker: "w-done", Kind: "start", Outcome: "reported"}}
	h.st.Decisions = []*Decision{{ID: "PD-1", Item: "W-DONE", Worker: "w-done", Text: "Chose JSON.", Status: "unconfirmed"}}
	h.st.History = []*Event{{At: ended, Item: "W-DONE", Text: "reported done"}}
	return h
}

// apiCall calls the REST API as the owner, or with the given token.
func apiCall(t *testing.T, h *Hub, method, path string, body any, tok string) (int, string) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		rd = bytes.NewReader(data)
	}
	req := httptest.NewRequest(method, path, rd)
	req.Host, req.RemoteAddr = "127.0.0.1:7420", "127.0.0.1:5000"
	if tok == "" {
		tok = h.ownerToken
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	h.Handler().ServeHTTP(rec, req)
	var out map[string]string
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out["result"] + out["error"]
}

func archived(h *Hub, id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.st.item(id).ArchivedAt != ""
}

// Check 2: an item that hasn't ended can't be archived, from the hub, the REST API or the
// UI, and the refusal says why.
func TestArchiveRefusesItemsNotEnded(t *testing.T) {
	h := archiveHub(t)
	for _, id := range []string{"W-RUNS", "W-HELD"} {
		_, err := h.Archive([]string{id})
		if err == nil || !strings.Contains(err.Error(), "hasn't ended") {
			t.Errorf("hub: archiving %s: %v", id, err)
		}
		code, text := apiCall(t, h, "POST", "/v1/archive", map[string]any{"items": []string{id}}, "")
		if code != 409 || !strings.Contains(text, "hasn't ended") || !strings.Contains(text, "Only a done, stopped or failed item") {
			t.Errorf("REST: archiving %s: %d %s", id, code, text)
		}
		loc := uiPost(h, "/ui/items/"+id+"/archive", "application/x-www-form-urlencoded", strings.NewReader("back=/"))
		if !strings.Contains(loc, "err=") || !strings.Contains(loc, "hasn't ended") {
			t.Errorf("UI: archiving %s: redirected to %s", id, loc)
		}
		if archived(h, id) {
			t.Errorf("%s was archived though it hasn't ended", id)
		}
	}
	// One that hasn't ended among ended ones: nothing is archived.
	if _, err := h.Archive([]string{"W-DONE", "W-RUNS"}); err == nil || archived(h, "W-DONE") {
		t.Errorf("a mixed list was partly archived: %v", err)
	}
	// Only the owner.
	h.st.Workers = []*Worker{{Name: "w-runs", Item: "W-RUNS", Token: "worker-tok", State: WRunning}}
	if code, _ := apiCall(t, h, "POST", "/v1/archive", map[string]any{"items": []string{"W-DONE"}}, "worker-tok"); code != 403 {
		t.Errorf("a worker could archive: %d", code)
	}
	if code, _ := apiCall(t, h, "POST", "/v1/items/W-DONE/unarchive", nil, "worker-tok"); code != 403 {
		t.Errorf("a worker could unarchive: %d", code)
	}
}

// Check 3: "Archive all ended" archives every ended item at once and leaves the others.
func TestArchiveAllEnded(t *testing.T) {
	h := archiveHub(t)
	code, text := apiCall(t, h, "POST", "/v1/archive", map[string]any{"all_ended": true}, "")
	if code != 200 || !strings.Contains(text, "Archived 3 ended work item(s)") {
		t.Fatalf("all ended: %d %s", code, text)
	}
	for id, want := range map[string]bool{"W-DONE": true, "W-STOP": true, "W-FAIL": true, "W-RUNS": false, "W-HELD": false} {
		if archived(h, id) != want {
			t.Errorf("%s archived: %v, want %v", id, !want, want)
		}
	}
	if out, _ := h.ArchiveAllEnded(); !strings.Contains(out, "No ended work items") {
		t.Errorf("again: %s", out)
	}
	if code, _ := apiCall(t, h, "POST", "/v1/archive", map[string]any{"all_ended": true, "items": []string{"W-DONE"}}, ""); code != 400 {
		t.Errorf("both items and all_ended accepted: %d", code)
	}
	// The UI's button does the same.
	h2 := archiveHub(t)
	loc := uiPost(h2, "/ui/archive-ended", "application/x-www-form-urlencoded", strings.NewReader("back=/"))
	if !strings.Contains(loc, "Archived 3") || !archived(h2, "W-FAIL") || archived(h2, "W-HELD") {
		t.Errorf("UI archive all ended: %s", loc)
	}
}

// Checks 1, 4 and 5: archived items are left out of the lists, listed and marked when asked
// for, and listed again once unarchived.
func TestArchiveHidesAndUnarchiveShows(t *testing.T) {
	h := archiveHub(t)
	list := func(q string) string {
		code, text := apiCall(t, h, "GET", "/v1/items"+q, nil, "")
		if code != 200 {
			t.Fatalf("items%s: %d %s", q, code, text)
		}
		return text
	}
	if !strings.Contains(list(""), "W-DONE") {
		t.Fatal("the done item isn't listed before archiving")
	}
	ok(t)(h.Archive([]string{"w-done"}))
	if s := list(""); strings.Contains(s, "W-DONE") || !strings.Contains(s, "W-STOP") || !strings.Contains(s, "1 archived item(s) not shown") {
		t.Errorf("after archiving:\n%s", s)
	}
	if s := list("?archived=true"); !strings.Contains(s, "W-DONE") || !strings.Contains(s, "(archived)") {
		t.Errorf("with archived:\n%s", s)
	}
	if code, _ := apiCall(t, h, "GET", "/v1/items?archived=maybe", nil, ""); code != 400 {
		t.Errorf("a bad archived value was accepted: %d", code)
	}
	if _, err := h.Archive([]string{"W-DONE"}); err == nil || !strings.Contains(err.Error(), "already archived") {
		t.Errorf("archiving twice: %v", err)
	}

	// The work page: the row is marked archived (hidden by the page's style unless
	// "Show archived" is ticked), the checkbox is there with the retention note, and ended
	// items have an Archive button.
	rec := httptest.NewRecorder()
	h.uiPage("home")(rec, httptest.NewRequest("GET", "/", nil))
	page := rec.Body.String()
	mustHave(t, "home page", page, `<tr class="archived" data-part="row-`, `id="show-archived"`, "Show archived (1)",
		`/ui/items/W-STOP/archive`, `/ui/items/W-DONE/unarchive`, "Archive all ended (2)", "deleted from the hub 90 days after it ends",
		`localStorage.getItem("imgr-show-archived")`, "tr.archived { display:none; }")
	if strings.Contains(page, "/ui/items/W-RUNS/archive") || strings.Contains(page, "/ui/items/W-HELD/archive") {
		t.Error("an item that hasn't ended has an Archive button")
	}

	// Unarchive: listed again.
	if code, text := apiCall(t, h, "POST", "/v1/items/W-DONE/unarchive", nil, ""); code != 200 || !strings.Contains(text, "listed again") {
		t.Fatalf("unarchive: %d %s", code, text)
	}
	if !strings.Contains(list(""), "W-DONE") {
		t.Error("the unarchived item isn't listed")
	}
	if code, text := apiCall(t, h, "POST", "/v1/items/W-DONE/unarchive", nil, ""); code != 409 || !strings.Contains(text, "isn't archived") {
		t.Errorf("unarchiving one not archived: %d %s", code, text)
	}
	// From the UI too.
	ok(t)(h.Archive([]string{"W-DONE"}))
	loc := uiPost(h, "/ui/items/W-DONE/unarchive", "application/x-www-form-urlencoded", strings.NewReader("back=/items/W-DONE"))
	if !strings.HasPrefix(loc, "/items/W-DONE?msg=") || archived(h, "W-DONE") {
		t.Errorf("UI unarchive: %s", loc)
	}
}

// Check 6: archiving changes nothing else; the item page still shows everything, and its
// unconfirmed decision is still in the digest.
func TestArchiveChangesNothingElse(t *testing.T) {
	h := archiveHub(t)
	before, _ := h.ItemText("W-DONE")
	h.mu.Lock()
	snap := *h.st.item("W-DONE")
	hist := len(h.st.History)
	h.mu.Unlock()
	ok(t)(h.Archive([]string{"W-DONE"}))
	h.mu.Lock()
	after := *h.st.item("W-DONE")
	h.mu.Unlock()
	after.ArchivedAt = ""
	if a, b := mustJSON(t, after), mustJSON(t, snap); a != b {
		t.Errorf("archiving changed the item:\n%s\n%s", b, a)
	}
	if len(h.st.History) != hist {
		t.Error("archiving added to the history")
	}
	text, _ := h.ItemText("W-DONE")
	if !strings.HasPrefix(text, strings.SplitN(before, "\n", 4)[0]) || !strings.Contains(text, "Archived ") {
		t.Errorf("imgr show:\n%s", text)
	}
	mustHave(t, "imgr show", text, "All built.", "PD-1 (unconfirmed)", "run-1", "reported done")
	if !strings.Contains(h.DigestText(), "PD-1") {
		t.Error("the archived item's decision left the digest")
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/items/W-DONE", nil)
	req.SetPathValue("id", "W-DONE")
	h.uiPage("item")(rec, req)
	mustHave(t, "item page", rec.Body.String(), "All built.", "Chose JSON.", "run-1", "reported done",
		`<span class="st archived">archived</span>`, "/ui/items/W-DONE/unarchive")
	rec = httptest.NewRecorder()
	h.uiPage("home")(rec, httptest.NewRequest("GET", "/", nil))
	mustHave(t, "inbox's Decided for you", rec.Body.String(), `id="sec-decided"`, "Chose JSON.")
}

func mustJSON(t *testing.T, v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Check 8: archived items are still deleted after the retention time, like other ended
// items; one with an unconfirmed decision is kept, archived or not.
func TestArchivedItemsAreStillPurged(t *testing.T) {
	h := archiveHub(t)
	old := time.Now().Add(-100 * 24 * time.Hour).UTC().Format(time.RFC3339)
	for _, it := range h.st.Items {
		if it.Ended() {
			it.EndedAt = old
		}
	}
	ok(t)(h.ArchiveAllEnded())
	if n := h.purgeEnded(time.Now()); n != 2 {
		t.Errorf("purged %d, want 2 (W-STOP and W-FAIL)", n)
	}
	if h.st.item("W-STOP") != nil || h.st.item("W-FAIL") != nil {
		t.Error("an archived item past the retention time is still there")
	}
	if h.st.item("W-DONE") == nil {
		t.Error("the archived item whose decision waits was deleted")
	}
}

// Check 7: imgr archive ITEM, imgr archive --all-ended and imgr unarchive ITEM work, and
// imgr items hides archived items unless given --archived.
func TestArchiveCommandLine(t *testing.T) {
	h := archiveHub(t)
	srv := httptest.NewServer(h.Handler())
	defer srv.Close()
	home := t.TempDir()
	info, _ := json.Marshal(cli.HubInfo{URL: srv.URL})
	os.WriteFile(filepath.Join(home, "hub.json"), info, 0o600)
	t.Setenv("IMGR_HOME", home)
	t.Setenv("IMGR_OWNER_TOKEN", h.ownerToken)
	t.Setenv("IMGR_TOKEN", "") // the owner, at a terminal
	t.Setenv("IMGR_URL", "")
	t.Setenv("IMGR_ROLE", "")

	imgr := func(args ...string) (int, string) {
		// The client prints to standard output; catch it.
		r, w, _ := os.Pipe()
		saved := os.Stdout
		os.Stdout = w
		code := cli.Main(args)
		os.Stdout = saved
		w.Close()
		out, _ := io.ReadAll(r)
		return code, string(out)
	}
	if code, out := imgr("archive", "W-DONE", "W-STOP"); code != 0 || !strings.Contains(out, "Archived W-DONE, W-STOP") {
		t.Fatalf("imgr archive: %d %s", code, out)
	}
	if code, _ := imgr("archive", "W-RUNS"); code != 1 || archived(h, "W-RUNS") {
		t.Errorf("imgr archive of a running item: exit %d", code)
	}
	if code, out := imgr("items"); code != 0 || strings.Contains(out, "W-DONE") || !strings.Contains(out, "W-FAIL") || !strings.Contains(out, "2 archived item(s) not shown") {
		t.Errorf("imgr items: %d\n%s", code, out)
	}
	if code, out := imgr("items", "--archived"); code != 0 || !strings.Contains(out, "W-DONE") || !strings.Contains(out, "(archived)") {
		t.Errorf("imgr items --archived: %d\n%s", code, out)
	}
	if code, out := imgr("archive", "--all-ended"); code != 0 || !strings.Contains(out, "Archived 1 ended work item(s): W-FAIL") {
		t.Errorf("imgr archive --all-ended: %d %s", code, out)
	}
	if code, out := imgr("unarchive", "W-DONE"); code != 0 || !strings.Contains(out, "listed again") || archived(h, "W-DONE") {
		t.Errorf("imgr unarchive: %d %s", code, out)
	}
	if code, _ := imgr("archive"); code != 1 {
		t.Errorf("imgr archive with nothing named: exit %d", code)
	}
}
