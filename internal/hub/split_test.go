package hub

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// The steward chat beside a switchable right panel (R-3B5K, W-9P9V): every page carries the
// chat on the left and the page its address names on the right, under tabs; the chat shown is
// the address's on /chat/..., else the tab's (X-Imgr-Chat), else the browser's (cookie), else
// the first project's current chat.

func (th *testHub) pageWith(path string, hdr map[string]string) (int, string) {
	req, _ := http.NewRequest("GET", th.URL()+path, nil)
	for k, v := range hdr {
		if k == "Cookie" {
			req.Header.Add(k, v)
		} else {
			req.Header.Set(k, v)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		th.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// leftOf is the page's left half: from its section to the right half's.
func leftOf(t *testing.T, page string) string {
	t.Helper()
	i, j := strings.Index(page, `<section id="left"`), strings.Index(page, `<section id="right">`)
	if i < 0 || j < i {
		t.Fatalf("no left and right halves on the page:\n%s", page)
	}
	return page[i:j]
}

func rightOf(t *testing.T, page string) string {
	t.Helper()
	j := strings.Index(page, `<section id="right">`)
	if j < 0 {
		t.Fatalf("no right half on the page:\n%s", page)
	}
	return page[j:]
}

func TestSplitLayout(t *testing.T) {
	th := newTestHub(t, "noreport")
	th.must("POST", "/v1/projects", map[string]any{"path": makeProject(t, true), "name": "notes"})
	th.must("POST", "/v1/projects", map[string]any{"path": makeProject(t, true), "name": "other"})
	id := th.newItem(NewItem{Project: "notes", Title: "Split", Goal: "g", Checks: "c"})

	// Every right-panel page has the chat on the left, the tabs over the right, and the right
	// page's own content there.
	for path, want := range map[string]string{
		"/":            "<h1>Inbox</h1>",
		"/digest":      "<h1>Inbox</h1>", // Decided for you is a section of the inbox now (R-ZYGD)
		"/projects":    "Add a project",
		"/items/" + id: id + ":",
		"/chat/notes":  "<h1>Inbox</h1>",
		"/chat/other":  "<h1>Inbox</h1>",
		"/chat":        "<h1>Inbox</h1>",
	} {
		code, page := th.pageWith(path, nil)
		if code != 200 {
			t.Fatalf("%s: HTTP %d", path, code)
		}
		left, right := leftOf(t, page), rightOf(t, page)
		if !strings.Contains(left, `id="chatform"`) || !strings.Contains(left, `id="chatview"`) || !strings.Contains(left, `id="stewardbar"`) {
			t.Errorf("%s: no steward chat on the left:\n%s", path, left)
		}
		if !strings.Contains(right, `<nav class="tabs" id="tabs"`) || !strings.Contains(right, `href="/"`) || !strings.Contains(right, `href="/projects"`) {
			t.Errorf("%s: no tabs over the right half", path)
		}
		if strings.Contains(right, "Decided for you</a>") || strings.Contains(right, `href="/digest"`) {
			t.Errorf("%s: Decided for you is still a tab", path)
		}
		if !strings.Contains(right, want) {
			t.Errorf("%s: the right half lacks %q", path, want)
		}
		if strings.Contains(page[:strings.Index(page, `<div class="split">`)], `<a href="/chat"`) {
			t.Errorf("%s: the header still has a Steward tab", path)
		}
		// The divider between the halves (W-8EW3), and the Steward tab a narrow window shows.
		if !strings.Contains(left, `<div id="divider" role="separator"`) {
			t.Errorf("%s: no divider between the halves", path)
		}
		if !strings.Contains(right, `<a href="/chat" class="tab-steward" data-pane="left">Steward</a>`) {
			t.Errorf("%s: no Steward tab for a narrow window", path)
		}
		if !strings.Contains(page, `id="guard-lock"`) || !strings.Contains(page, `id="bot"`) || !strings.Contains(page, `data-theme-choice="dark"`) {
			t.Errorf("%s: a header icon is missing", path)
		}
	}
	// The tab of the page shown is marked; on /chat/... it is Inbox & work.
	for path, on := range map[string]string{"/": `href="/" class="on"`, "/digest": `href="/" class="on"`, "/projects": `href="/projects" class="on"`, "/chat/notes": `href="/" class="on"`} {
		if _, page := th.pageWith(path, nil); !strings.Contains(rightOf(t, page), on) {
			t.Errorf("%s: the tab isn't marked (%s)", path, on)
		}
	}

	// Which chat the left half shows.
	cases := []struct {
		path string
		hdr  map[string]string
		want string
	}{
		{"/", nil, `data-chat="notes"`},
		{"/chat/other", nil, `data-chat="other"`},
		{"/digest", map[string]string{"X-Imgr-Chat": "other"}, `data-chat="other"`},
		{"/digest", map[string]string{"Cookie": chatCookie + "=other"}, `data-chat="other"`},
		{"/digest", map[string]string{"Cookie": chatCookie + "=other", "X-Imgr-Chat": "notes"}, `data-chat="notes"`},
		{"/digest", map[string]string{"Cookie": chatCookie + "=gone"}, `data-chat="notes"`},
		{"/digest", map[string]string{"X-Imgr-Chat": "notes%2FC-999"}, `data-chat="notes"`},
		{"/digest", map[string]string{"X-Imgr-Chat": "other%2FC-999"}, `data-chat="other"`},
	}
	for _, c := range cases {
		if _, page := th.pageWith(c.path, c.hdr); !strings.Contains(leftOf(t, page), c.want) {
			t.Errorf("%s %v: want %s on the left:\n%s", c.path, c.hdr, c.want, leftOf(t, page))
		}
	}
	// A chat address that names nothing is not found, as before.
	for _, p := range []string{"/chat/gone", "/chat/notes/C-999"} {
		if code, _ := th.pageWith(p, nil); code != 404 {
			t.Errorf("%s: HTTP %d, want 404", p, code)
		}
	}
}

// A past chat opened on the left is read-only there, and the right half is unaffected.
func TestSplitPastChat(t *testing.T) {
	th := newTestHub(t, "noreport")
	th.must("POST", "/v1/projects", map[string]any{"path": makeProject(t, true), "name": "notes"})
	m1 := th.send("The secret word is plum.")
	th.waitReply(m1)
	past := th.chatOf(m1)
	th.must("POST", "/v1/chat", map[string]any{"project": "notes", "new": true})

	_, page := th.pageWith("/projects", map[string]string{"X-Imgr-Chat": "notes%2F" + past})
	left := leftOf(t, page)
	if !strings.Contains(left, `data-chat="notes/`+past+`"`) || !strings.Contains(left, "Resume this chat") || strings.Contains(left, `id="chatform"`) || !strings.Contains(left, "plum") {
		t.Errorf("the past chat isn't on the left, read-only:\n%s", left)
	}
	if right := rightOf(t, page); !strings.Contains(right, `href="/projects" class="on"`) || !strings.Contains(right, "Add a project") {
		t.Errorf("the right half isn't Projects & settings")
	}
}

// The split's limits (W-8EW3): without a remembered split the halves are even, the divider can't
// make either half narrower than --splitmin, and a narrow window hides one half, not stacks them.
func TestSplitDividerAndNarrowTabs(t *testing.T) {
	th := newTestHub(t, "noreport")
	th.must("POST", "/v1/projects", map[string]any{"path": makeProject(t, true), "name": "notes"})
	_, page := th.pageWith("/", nil)
	for _, want := range []string{
		`--splitmin:320px`,
		`clamp(var(--splitmin), var(--split, 50%), calc(100% - var(--splitmin) - 1px))`,
		`localStorage.getItem("imgr-split")`,
		`:root[data-pane=left] #rightscroll, :root[data-pane=right] #left { display:none; }`,
		`sessionStorage.setItem("imgr-pane", document.documentElement.getAttribute("data-pane") + " " + location.pathname + location.search)`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if strings.Contains(page, `style="--split`) {
		t.Errorf("the server sets a split; a fresh browser should start even")
	}
}
