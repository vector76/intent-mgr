package hub

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAppPageURL(t *testing.T) {
	for in, want := range map[string]string{
		"":               "http://127.0.0.1:7420/",
		"/":              "http://127.0.0.1:7420/",
		"/items/W-ABCD":  "http://127.0.0.1:7420/items/W-ABCD",
		"//evil.example": "http://127.0.0.1:7420/",
		`/\evil`:         "http://127.0.0.1:7420/",
		"items":          "http://127.0.0.1:7420/",
	} {
		if got := appPageURL("http://127.0.0.1:7420/", in); got != want {
			t.Errorf("appPageURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOwnerCookieParams(t *testing.T) {
	var p map[string]any
	if err := json.Unmarshal([]byte(ownerCookieParams("http://127.0.0.1:7420", "tok")), &p); err != nil {
		t.Fatal(err)
	}
	if p["name"] != ownerCookie || p["value"] != "tok" || p["url"] != "http://127.0.0.1:7420/" ||
		p["httpOnly"] != true || p["sameSite"] != "Strict" {
		t.Errorf("cookie params = %v", p)
	}
}

func TestPlacementRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if _, ok := loadPlacement(dir); ok {
		t.Fatal("placement from an empty folder")
	}
	want := windowPlacement{Left: 40, Top: 30, Width: 900, Height: 700, Maximized: true}
	if err := savePlacement(dir, want); err != nil {
		t.Fatal(err)
	}
	if got, ok := loadPlacement(dir); !ok || got != want {
		t.Errorf("loaded %v %v, want %v", got, ok, want)
	}
	// A degenerate rectangle (a minimized window's) is neither saved over a good one nor loaded.
	if err := savePlacement(dir, windowPlacement{Width: 0, Height: 0}); err != nil {
		t.Fatal(err)
	}
	if got, ok := loadPlacement(dir); !ok || got != want {
		t.Errorf("a degenerate placement replaced the good one: %v %v", got, ok)
	}
}

func TestWebView2Switch(t *testing.T) {
	t.Setenv(noWebView2Env, "")
	if webView2Disabled() {
		t.Error("disabled with the switch empty")
	}
	t.Setenv(noWebView2Env, "1")
	if !webView2Disabled() {
		t.Error("not disabled with the switch set")
	}
	if m := appFallbackMessage("the runtime is missing"); !strings.Contains(m, "the runtime is missing") || !strings.Contains(m, "browser") {
		t.Errorf("fallback message = %q", m)
	}
}

func TestClassifyNav(t *testing.T) {
	base := "http://127.0.0.1:8123"
	for uri, want := range map[string]navAction{
		"http://127.0.0.1:8123/items/W-1": navAllow,
		"HTTP://127.0.0.1:8123/":          navAllow,
		"https://example.com/a?b=1":       navExternal,
		"http://127.0.0.1:9999/":          navExternal,
		"file:///C:/Users/x/pic.png":      navBlock,
		"javascript:alert(1)":             navBlock,
		"about:blank":                     navBlock,
		"":                                navBlock,
	} {
		if got := classifyNav(base, uri); got != want {
			t.Errorf("classifyNav(%q) = %d, want %d", uri, got, want)
		}
	}
	if p := hubPathOf("http://127.0.0.1:8123/chat-images/a/1.png?x=1"); p != "/chat-images/a/1.png?x=1" {
		t.Errorf("hubPathOf = %q", p)
	}
}
