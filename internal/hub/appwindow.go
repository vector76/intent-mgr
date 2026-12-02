package hub

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// The app window's platform-independent parts (R-C3ME): what a window needs from the hub that
// isn't about drawing it: the page it opens, the owner's cookie, where it remembers its size, and
// what is said when the system web view can't be started. webview2_windows.go is the window.

// appWindowTitle is the window's title, and the caption of the dialogs about it.
const appWindowTitle = "Intent Manager"

// noWebView2Env, when set to anything, makes the app window unavailable as if the system web
// view were missing, so the fallback to the owner's browser can be tried (a test switch).
const noWebView2Env = "IMGR_NO_WEBVIEW2"

func webView2Disabled() bool { return os.Getenv(noWebView2Env) != "" }

// appPageURL is the address of path (a page of the UI) on the hub; anything that isn't a path on
// the hub is "/", as signInURL does.
func appPageURL(base, path string) string {
	if path == "" || !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.Contains(path, `\`) {
		path = "/"
	}
	return strings.TrimRight(base, "/") + path
}

// ownerCookieParams is the DevTools protocol's Network.setCookie parameters for the owner's
// cookie on the hub at base: the cookie ownerLink (web.go) gives a browser, set in the window
// itself so no sign-in link or key is needed.
func ownerCookieParams(base, token string) string {
	b, _ := json.Marshal(map[string]any{
		"name": ownerCookie, "value": token, "url": strings.TrimRight(base, "/") + "/",
		"httpOnly": true, "sameSite": "Strict",
	})
	return string(b)
}

// appFallbackMessage tells the owner why the window didn't open and what happened instead.
func appFallbackMessage(why string) string {
	return "Intent Manager could not open its own window (" + why + "), so it opened the UI in your browser instead."
}

// windowPlacement is where the window was last: its normal (not maximized or minimized)
// rectangle in screen pixels, and whether it was maximized.
type windowPlacement struct {
	Left, Top, Width, Height int
	Maximized                bool
}

// placementFile is where the window's placement is kept, in the hub's data folder.
const placementFile = "window.json"

// usable says the placement is a plausible window (not a degenerate one from a bad file).
func (p windowPlacement) usable() bool {
	return p.Width >= 300 && p.Height >= 200 && p.Width <= 20000 && p.Height <= 20000
}

func loadPlacement(dir string) (windowPlacement, bool) {
	var p windowPlacement
	b, err := os.ReadFile(filepath.Join(dir, placementFile))
	if err != nil || json.Unmarshal(b, &p) != nil || !p.usable() {
		return windowPlacement{}, false
	}
	return p, true
}

func savePlacement(dir string, p windowPlacement) error {
	if !p.usable() {
		return nil
	}
	b, _ := json.Marshal(p)
	return os.WriteFile(filepath.Join(dir, placementFile), b, 0o600)
}

// What the window does with an address it is asked to go to, whether by a link, a script, a
// redirect or a file dropped on it (R-C3ME).
type navAction int

const (
	navAllow    navAction = iota // a page of the hub: the window goes there
	navExternal                  // a web address elsewhere: the owner's default browser opens it
	navBlock                     // anything else (a file, a script, another scheme): nothing happens
)

// hubOrigin is scheme://host:port of an address, lower-cased, "" if it has none.
func hubOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

// classifyNav decides what to do with uri when the hub is at base.
func classifyNav(base, uri string) navAction {
	o := hubOrigin(uri)
	switch {
	case o == "":
		return navBlock
	case o == hubOrigin(base):
		return navAllow
	case strings.HasPrefix(o, "http://") || strings.HasPrefix(o, "https://"):
		return navExternal
	}
	return navBlock
}

// hubPathOf is the path and query of an address on the hub ("/" if it has neither).
func hubPathOf(uri string) string {
	u, err := url.Parse(uri)
	if err != nil {
		return "/"
	}
	p := u.EscapedPath()
	if p == "" {
		p = "/"
	}
	if u.RawQuery != "" {
		p += "?" + u.RawQuery
	}
	return p
}
