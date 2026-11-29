package hub

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// inboxPage renders Inbox & work (or the address given) in the hub's own process.
func inboxPage(t *testing.T, h *Hub, path string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	h.uiPage("home")(rec, httptest.NewRequest("GET", path, nil))
	if rec.Code != 200 {
		t.Fatalf("%s: HTTP %d", path, rec.Code)
	}
	return rec.Body.String()
}

// The section headers the inbox draws, in order.
var inboxSections = []string{"questions", "held", "proposed", "decided", "blocked", "commit"}

func sectionsOf(page string) []string {
	var got []string
	for _, k := range inboxSections {
		if strings.Contains(page, `<details class="sec" id="sec-`+k+`" data-sec="`+k+`" open>`) {
			got = append(got, k)
		}
	}
	return got
}

// W-MG0P (R-ZYGD): the inbox is split into sections by kind, each header with its count, an
// empty one not drawn; Decided for you is one of them, not a tab.
func TestInboxSections(t *testing.T) {
	h, err := New(Config{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	at := now()
	h.st.Projects = []*Project{{ID: "P-1", Name: "p", Path: t.TempDir()}}

	// Nothing waits: the line says so, and no section is drawn.
	page := inboxPage(t, h, "/")
	if !strings.Contains(page, "Nothing waits for you.") || strings.Contains(page, `<details class="sec"`) {
		t.Errorf("empty inbox:\n%s", page)
	}

	// One question, two proposals, one decision made on the owner's behalf.
	h.st.Items = []*Item{
		{ID: "W-ASKS", Project: "P-1", Title: "asks", Status: StParked, Worker: "amber-heron"},
		{ID: "W-PRO1", Project: "P-1", Title: "first proposal", Status: StProposed, Checks: "- one"},
		{ID: "W-PRO2", Project: "P-1", Title: "second proposal", Status: StProposed, Checks: "- two"},
		{ID: "W-DECI", Project: "P-1", Title: "decided", Status: StRunning, Worker: "brisk-owl"},
	}
	h.st.Questions = []*Question{{ID: "Q-1", Item: "W-ASKS", Worker: "amber-heron", Text: "Which way?", AskedAt: at}}
	h.st.Decisions = []*Decision{{ID: "PD-1", Item: "W-DECI", Worker: "brisk-owl", Text: "Chose JSON.", Status: "unconfirmed", At: at}}
	page = inboxPage(t, h, "/")
	if got := strings.Join(sectionsOf(page), " "); got != "questions proposed decided" {
		t.Errorf("sections drawn: %q", got)
	}
	mustHave(t, "inbox", page, "<h2>Questions (1)</h2>", "<h2>Proposals to approve (2)</h2>", "<h2>Decided for you (1)</h2>",
		"Chose JSON.", `action="/ui/decisions/PD-1/confirm"`, `action="/ui/decisions/PD-1/overturn"`,
		`action="/ui/questions/Q-1/answer"`, `action="/ui/items/W-PRO1/approve"`, "W-DECI</a> (decided)")
	for _, h2 := range []string{"Held items", "Blocked or waiting", "Waiting to be committed"} {
		if strings.Contains(page, "<h2>"+h2) {
			t.Errorf("an empty section is drawn: %s", h2)
		}
	}
	if strings.Contains(page, "Nothing waits for you.") {
		t.Error("the inbox says nothing waits while things do")
	}
	// The order of the sections on the page.
	if q, p, d := strings.Index(page, `id="sec-questions"`), strings.Index(page, `id="sec-proposed"`), strings.Index(page, `id="sec-decided"`); !(q < p && p < d) {
		t.Errorf("sections out of order: %d %d %d", q, p, d)
	}
	// The panel's two tabs; no Decided for you.
	tabs := page[strings.Index(page, `<nav class="tabs" id="tabs"`):]
	tabs = tabs[:strings.Index(tabs, "</nav>")]
	if !strings.Contains(tabs, "Inbox &amp; work") || !strings.Contains(tabs, "Projects &amp; settings") || strings.Contains(tabs, "Decided") || strings.Contains(tabs, "/digest") {
		t.Errorf("tabs:\n%s", tabs)
	}
	// The script that keeps collapsed sections collapsed is on the page.
	mustHave(t, "inbox", page, "window.imgrSyncSections = sync;", `"imgr-inbox-closed"`)

	// A third proposal: only the count changes.
	h.st.Items = append(h.st.Items, &Item{ID: "W-PRO3", Project: "P-1", Title: "third", Status: StProposed})
	mustHave(t, "inbox", inboxPage(t, h, "/"), "<h2>Proposals to approve (3)</h2>")

	// An old /digest link shows the inbox, with its decisions.
	mux := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/digest", nil)
	req.Host, req.RemoteAddr = "127.0.0.1:7420", "127.0.0.1:5000"
	h.Handler().ServeHTTP(mux, req)
	if mux.Code != 200 || !strings.Contains(mux.Body.String(), "<h1>Inbox</h1>") || !strings.Contains(mux.Body.String(), `id="sec-decided"`) {
		t.Errorf("/digest: HTTP %d\n%s", mux.Code, mux.Body.String())
	}

	// Confirming the only decision takes its section away.
	if _, err := h.Confirm("PD-1"); err != nil {
		t.Fatal(err)
	}
	if page := inboxPage(t, h, "/"); strings.Contains(page, `id="sec-decided"`) {
		t.Error("Decided for you is still drawn with no decision left")
	}

	// The other kinds: held, blocked or waiting (deadlock-free here), and waiting to be committed.
	h.st.Items = append(h.st.Items,
		&Item{ID: "W-HELD", Project: "P-1", Title: "held", Status: StHeld, HoldReason: "needs a word"},
		&Item{ID: "W-WAIT", Project: "P-1", Title: "waits", Status: StWaiting, Prereqs: []string{"W-GONE"}}) // a prerequisite no longer in the hub: stuck (R-R7KW)
	page = inboxPage(t, h, "/")
	if got := strings.Join(sectionsOf(page), " "); got != "questions held proposed blocked" {
		t.Errorf("sections drawn: %q", got)
	}
	mustHave(t, "inbox", page, "<h2>Held items (1)</h2>", "<h2>Blocked or waiting (1)</h2>", `action="/ui/items/W-HELD/reply"`)
}
