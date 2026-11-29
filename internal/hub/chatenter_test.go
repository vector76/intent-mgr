package hub

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// What Enter does in the steward chat's box (R-MV1P, W-WV6C): Enter sends by default; the
// setting on the settings page makes it add a line, for every project's chat, and the hub
// keeps it across a restart.

func ownerGet(t *testing.T, u, cookie string) string {
	t.Helper()
	req, _ := http.NewRequest("GET", u, nil)
	req.AddCookie(&http.Cookie{Name: ownerCookie, Value: cookie})
	resp, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return string(data)
}

const (
	enterSendBox    = `id="chattext" data-enter="send" placeholder="Message the steward (Enter to send, Shift+Enter for a new line;`
	enterNewlineBox = `id="chattext" data-enter="newline" placeholder="Message the steward (Ctrl+Enter to send;`
)

func TestChatEnterSetting(t *testing.T) {
	h := waitHub(t)
	h.st.Projects = append(h.st.Projects, &Project{ID: "P-2", Name: "q", Path: h.cfg.Dir})
	srv := ownerServer(t, h)
	tok := h.OwnerToken()
	for _, p := range []string{"p", "q"} {
		if page := ownerGet(t, srv.URL+"/chat/"+p, tok); !strings.Contains(page, enterSendBox) {
			t.Errorf("chat of %s by default: Enter doesn't send", p)
		}
	}
	if page := ownerGet(t, srv.URL+"/projects", tok); !strings.Contains(page, `<select name="chat_enter"><option value="">Enter sends (unchanged)</option>`) {
		t.Error("the settings page has no Enter setting, or doesn't show the default")
	}

	resp := postForm(t, srv.URL+"/ui/settings", url.Values{"back": {"/projects"}, "chat_enter": {"newline"}}, tok)
	if loc, _ := url.QueryUnescape(resp.Header.Get("Location")); strings.Contains(loc, "err=") {
		t.Fatalf("saving the setting: %s", loc)
	}
	for _, p := range []string{"p", "q"} {
		if page := ownerGet(t, srv.URL+"/chat/"+p, tok); !strings.Contains(page, enterNewlineBox) {
			t.Errorf("chat of %s after the change: Enter still sends", p)
		}
	}
	if page := ownerGet(t, srv.URL+"/projects", tok); !strings.Contains(page, `<option value="">Enter adds a new line (unchanged)</option>`) {
		t.Error("the settings page doesn't show the setting in force")
	}

	// A restart keeps it.
	h2, err := New(Config{Dir: h.cfg.Dir})
	if err != nil {
		t.Fatal(err)
	}
	if !h2.st.Settings.ChatEnterNewline {
		t.Fatal("the setting was lost in a restart")
	}
	srv2 := ownerServer(t, h2)
	if page := ownerGet(t, srv2.URL+"/chat/q", h2.OwnerToken()); !strings.Contains(page, enterNewlineBox) {
		t.Error("after a restart the chat's Enter sends")
	}

	// Back to the default, and a value that is neither is refused.
	out, err := h2.changeSettingsWith(settingsChange{chatEnter: "send"})
	if err != nil || !strings.Contains(out, "Enter sends and Shift+Enter adds a new line") {
		t.Errorf("back to send: %v\n%s", err, out)
	}
	if _, err := h2.changeSettingsWith(settingsChange{chatEnter: "maybe"}); err == nil || !strings.Contains(err.Error(), "send or newline") {
		t.Errorf("a bad value: %v", err)
	}
	if h2.st.Settings.ChatEnterNewline {
		t.Error("a refused value changed the setting")
	}
}

// The keys in the chat's script: Enter sends unless Shift is held or the setting says
// newline, Ctrl/Cmd+Enter always sends, and Enter while an input method composes never does.
// Other text boxes have no such handler.
func TestChatEnterScript(t *testing.T) {
	data, err := uiFiles.ReadFile("ui/chat.html")
	if err != nil {
		t.Fatal(err)
	}
	page := string(data)
	for _, want := range []string{`e.isComposing || e.keyCode === 229) return;`,
		`if (e.ctrlKey || e.metaKey) { e.preventDefault(); send(); return; }`,
		`if (t.getAttribute("data-enter") === "newline" || e.shiftKey || e.altKey) return;`,
		`t.id !== "chattext"`} {
		if !strings.Contains(page, want) {
			t.Errorf("chat.html lacks %s", want)
		}
	}
}
