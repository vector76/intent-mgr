package hub

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"intent-mgr/internal/cli"
)

// archiveHiddenHub has shown project a (P-1) and hidden project b (P-2), each with ended,
// unarchived items, an archived item and a running one; b also has an ended global audit.
func archiveHiddenHub(t *testing.T) *Hub {
	t.Helper()
	h := hideHub(t)
	addItem(h, "W-ADON", "P-1", StDone)
	addItem(h, "W-ASTP", "P-1", StStopped)
	addItem(h, "W-AARC", "P-1", StDone).ArchivedAt = "2026-11-01T00:00:00Z"
	addItem(h, "W-BDON", "P-2", StDone)
	addItem(h, "W-BFAI", "P-2", StFailed)
	addItem(h, "W-BARC", "P-2", StDone).ArchivedAt = "2026-11-01T00:00:00Z"
	addItem(h, "W-BRUN", "P-2", StRunning)
	h.st.Audits = append(h.st.Audits, &Audit{ID: "AU-7", Project: "P-2", State: "done", CreatedAt: now()})
	ok(t)(h.SetProjectHidden("b", "hide"))
	return h
}

// bUnchanged checks b's items and audit are as archiveHiddenHub left them.
func bUnchanged(t *testing.T, h *Hub, how string) {
	t.Helper()
	for _, id := range []string{"W-BDON", "W-BFAI", "W-BRUN"} {
		if archived(h, id) {
			t.Errorf("%s: hidden b's %s was archived", how, id)
		}
	}
	if h.st.item("W-BARC").ArchivedAt != "2026-11-01T00:00:00Z" {
		t.Errorf("%s: hidden b's archived W-BARC changed: %q", how, h.st.item("W-BARC").ArchivedAt)
	}
	if a := h.st.audit("AU-7"); a.ArchivedAt != "" {
		t.Errorf("%s: hidden b's global audit was archived", how)
	}
}

// W-2CGP checks 1 and 2: the button's count and confirmation give only a's ended items;
// pressing it archives them and leaves b's as they were, so showing b shows them as before.
func TestArchiveAllEndedButtonLeavesHiddenProjects(t *testing.T) {
	h := archiveHiddenHub(t)
	home := homeOf(t, h)
	mustHave(t, "the button", home, "Archive all ended (2)", "Archive all 2 ended work item(s)")

	loc := uiPost(h, "/ui/archive-ended", "application/x-www-form-urlencoded", strings.NewReader("back=/"))
	mustHave(t, "the button's answer", loc, "Archived 2 ended work item(s)", "of hidden projects were left as they are")
	if !archived(h, "W-ADON") || !archived(h, "W-ASTP") {
		t.Error("a's ended items weren't archived")
	}
	bUnchanged(t, h, "the button")
	if strings.Contains(homeOf(t, h), "Archive all ended") {
		t.Error("the button is still offered with only hidden projects' ended items left")
	}

	ok(t)(h.SetProjectHidden("b", "show"))
	home = homeOf(t, h)
	mustHave(t, "b shown again", home, `data-part="row-W-BDON"`, `data-part="row-W-BFAI"`, "AU-7",
		"Archive all ended (3)") // W-BDON, W-BFAI and AU-7, still unarchived
}

// W-2CGP check 3: with only hidden projects holding ended, unarchived items, the button isn't
// offered and archiving all ended archives nothing.
func TestArchiveAllEndedOnlyHidden(t *testing.T) {
	h := archiveHiddenHub(t)
	ok(t)(h.Archive([]string{"W-ADON", "W-ASTP"}))
	if home := homeOf(t, h); strings.Contains(home, "Archive all ended") {
		t.Error("the button is offered with only hidden projects' ended items")
	}
	out := ok(t)(h.ArchiveAllEnded())
	mustHave(t, "nothing to archive", out, "No ended work items or global audits on the list wait to be archived", "3 ended work item(s) or global audit(s) of hidden projects")
	bUnchanged(t, h, "nothing to archive")

	// A hidden project's ended item still in the inbox (a decision to confirm) is shown, so it
	// is the list's and is taken, as it would be with b shown.
	h.st.Decisions = append(h.st.Decisions, &Decision{ID: "PD-1", Item: "W-BDON", Status: "unconfirmed", Text: "chose x"})
	mustHave(t, "an inbox item of b", homeOf(t, h), "Archive all ended (1)")
	mustHave(t, "an inbox item of b, archived", ok(t)(h.ArchiveAllEnded()), "Archived 1 ended work item(s): W-BDON")
}

// W-2CGP check 4: the API and the command line leave hidden projects' items as the button does.
func TestArchiveAllEndedAPIAndCommandLineLeaveHidden(t *testing.T) {
	h := archiveHiddenHub(t)
	code, text := apiCall(t, h, "POST", "/v1/archive", map[string]any{"all_ended": true}, "")
	if code != 200 || !strings.Contains(text, "Archived 2 ended work item(s)") {
		t.Fatalf("API: %d %s", code, text)
	}
	bUnchanged(t, h, "the API")

	h = archiveHiddenHub(t)
	srv := httptest.NewServer(h.Handler())
	defer srv.Close()
	home := t.TempDir()
	info, _ := json.Marshal(cli.HubInfo{URL: srv.URL})
	os.WriteFile(filepath.Join(home, "hub.json"), info, 0o600)
	t.Setenv("IMGR_HOME", home)
	t.Setenv("IMGR_OWNER_TOKEN", h.ownerToken)
	t.Setenv("IMGR_TOKEN", "")
	t.Setenv("IMGR_URL", "")
	t.Setenv("IMGR_ROLE", "")
	r, w, _ := os.Pipe()
	saved := os.Stdout
	os.Stdout = w
	exit := cli.Main([]string{"archive", "--all-ended"})
	os.Stdout = saved
	w.Close()
	out, _ := io.ReadAll(r)
	if exit != 0 || !strings.Contains(string(out), "Archived 2 ended work item(s): W-ADON, W-ASTP") {
		t.Fatalf("imgr archive --all-ended: %d %s", exit, out)
	}
	bUnchanged(t, h, "the command line")
}
