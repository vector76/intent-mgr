package hub

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"intent-mgr/internal/cli"
)

// The owner's authority reaches the browser through the startup link and a cookie, and the
// owner's token is written to no file (R-G1CD, W-AZFB).

func ownerServer(t *testing.T, h *Hub) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(h.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func getNoRedirect(t *testing.T, u string, cookie string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("GET", u, nil)
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: ownerCookie, Value: cookie})
	}
	resp, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func postForm(t *testing.T, u string, form url.Values, cookie string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("POST", u, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: ownerCookie, Value: cookie})
	}
	resp, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

// Checks 1 and 9: the link sets an HttpOnly, SameSite=Strict cookie and sends the browser to
// the same page without the key; a wrong key sets nothing.
func TestOwnerLinkSetsCookie(t *testing.T) {
	h := waitHub(t, "W-1")
	srv := ownerServer(t, h)
	link := OwnerLink(srv.URL, h.OwnerToken())
	if !strings.HasPrefix(link, srv.URL+"/?key=") {
		t.Fatalf("link: %s", link)
	}
	for _, c := range []struct{ path, want string }{{"/?key=", "/"}, {"/items/W-1?msg=hi&key=", "/items/W-1?msg=hi"}} {
		resp := getNoRedirect(t, srv.URL+c.path+url.QueryEscape(h.OwnerToken()), "")
		if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != c.want {
			t.Errorf("%s: %d to %q", c.path, resp.StatusCode, resp.Header.Get("Location"))
		}
		var got *http.Cookie
		for _, ck := range resp.Cookies() {
			if ck.Name == ownerCookie {
				got = ck
			}
		}
		if got == nil || got.Value != h.OwnerToken() || !got.HttpOnly || got.SameSite != http.SameSiteStrictMode || got.Path != "/" {
			t.Errorf("%s: cookie %+v (Set-Cookie %q)", c.path, got, resp.Header.Get("Set-Cookie"))
		}
		if resp.Header.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: the key could leak through the referrer", c.path)
		}
	}
	resp := getNoRedirect(t, srv.URL+"/?key=not-the-token", "")
	if len(resp.Cookies()) != 0 || !strings.Contains(resp.Header.Get("Location"), "err=") || strings.Contains(resp.Header.Get("Location"), "not-the-token") {
		t.Errorf("wrong key: cookies %v, to %q", resp.Cookies(), resp.Header.Get("Location"))
	}
	// The redirect never leaves the hub.
	if resp := getNoRedirect(t, srv.URL+"//evil.example/?key="+url.QueryEscape(h.OwnerToken()), ""); resp.Header.Get("Location") != "/" {
		t.Errorf("//evil.example: to %q", resp.Header.Get("Location"))
	}
	// Reading without the cookie works as before (check 3).
	if resp := getNoRedirect(t, srv.URL+"/", ""); resp.StatusCode != 200 {
		t.Errorf("reading without the cookie: %d", resp.StatusCode)
	}
}

// uiPostPaths are the paths of every form the UI posts, read from web.go so a new form is
// covered too.
func uiPostPaths(t *testing.T) []string {
	t.Helper()
	src, err := os.ReadFile("web.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range regexp.MustCompile(`\bpost\("(/ui/[^"]+)"`).FindAllStringSubmatch(string(src), -1) {
		out = append(out, strings.NewReplacer("{id}", "W-1").Replace(m[1]))
	}
	if len(out) < 20 {
		t.Fatalf("found only %d UI forms: %v", len(out), out)
	}
	return out
}

// Checks 3 and 1: every UI form is refused without the owner's cookie, or with an agent's
// token or an old one in it, with a message pointing to the startup link; with the cookie it
// is done.
func TestUIFormsNeedOwnerCookie(t *testing.T) {
	h := waitHub(t, "W-1")
	h.st.Stewards = append(h.st.Stewards, &Steward{Project: "P-1", Name: "steward-of-p", Token: "steward-token"})
	h.st.Workers[0].Token = "worker-token"
	h.st.Items[0].Status = StHeld
	if err := h.save(); err != nil {
		t.Fatal(err)
	}
	srv := ownerServer(t, h)
	before, _ := os.ReadFile(h.statePath)
	form := url.Values{"back": {"/"}, "path": {t.TempDir()}, "project": {"p"}, "title": {"t"}, "goal": {"g"}, "checks": {"c"},
		"text": {"words"}, "answer": {"words"}, "guard": {"off"}, "model": {"haiku"}, "retain_days": {"5"}}
	for _, p := range uiPostPaths(t) {
		for _, cookie := range []string{"", "worker-token", "steward-token", "made-up"} {
			resp := postForm(t, srv.URL+p, form, cookie)
			loc, _ := url.QueryUnescape(resp.Header.Get("Location"))
			if resp.StatusCode != http.StatusSeeOther || !strings.Contains(loc, "err=only the owner") || !strings.Contains(loc, "link 'imgr serve' printed") {
				t.Errorf("%s with cookie %q: %d %s", p, cookie, resp.StatusCode, loc)
			}
		}
	}
	if after, _ := os.ReadFile(h.statePath); string(after) != string(before) {
		t.Error("a refused form changed the hub's state")
	}
	if h.GuardState() != "on" || h.st.Items[0].Status != StHeld {
		t.Error("a refused form was carried out")
	}
	resp := postForm(t, srv.URL+"/ui/items/W-1/stop", url.Values{"back": {"/"}}, h.OwnerToken())
	if loc, _ := url.QueryUnescape(resp.Header.Get("Location")); strings.Contains(loc, "err=") || h.st.item("W-1").Status != StStopped {
		t.Errorf("owner's stop: %s, %s", loc, h.st.item("W-1").Status)
	}
}

// Check 4: after a restart, the old link and the old cookie give no owner authority; the new
// link does.
func TestOwnerAuthorityEndsWithRestart(t *testing.T) {
	dir := t.TempDir()
	h1, err := New(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	old := h1.OwnerToken()
	h2, err := New(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if h2.OwnerToken() == old || len(h2.OwnerToken()) < 32 {
		t.Fatalf("the token wasn't made fresh: %q", h2.OwnerToken())
	}
	srv := ownerServer(t, h2)
	if resp := getNoRedirect(t, OwnerLink(srv.URL, old), ""); len(resp.Cookies()) != 0 {
		t.Error("the old link set a cookie")
	}
	settings := url.Values{"back": {"/projects"}, "retain_days": {"7"}}
	resp := postForm(t, srv.URL+"/ui/settings", settings, old)
	if loc, _ := url.QueryUnescape(resp.Header.Get("Location")); !strings.Contains(loc, "err=only the owner") {
		t.Errorf("old cookie: %s", loc)
	}
	resp = getNoRedirect(t, OwnerLink(srv.URL, h2.OwnerToken()), "")
	if len(resp.Cookies()) != 1 {
		t.Fatal("the new link set no cookie")
	}
	resp = postForm(t, srv.URL+"/ui/settings", settings, resp.Cookies()[0].Value)
	if loc, _ := url.QueryUnescape(resp.Header.Get("Location")); strings.Contains(loc, "err=") {
		t.Errorf("new cookie: %s", loc)
	}
	if code, _ := apiCall(t, h2, "GET", "/v1/inbox", nil, old); code != 401 {
		t.Errorf("old token on the API: %d", code)
	}
}

// Checks 5 and 6: no file in the data folder holds the owner's token, hub.json has no token
// field, and the API refuses an owner's call without one.
func TestOwnerTokenInNoFile(t *testing.T) {
	h := waitHub(t, "W-1")
	srv := ownerServer(t, h)
	getNoRedirect(t, OwnerLink(srv.URL, h.OwnerToken()), "")
	postForm(t, srv.URL+"/ui/settings", url.Values{"back": {"/"}, "retain_days": {"9"}}, h.OwnerToken())
	h.mu.Lock()
	h.changed()
	h.mu.Unlock()
	n := 0
	filepath.Walk(h.cfg.Dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return err
		}
		n++
		if data, _ := os.ReadFile(p); strings.Contains(string(data), h.OwnerToken()) {
			t.Errorf("%s holds the owner's token", p)
		}
		return nil
	})
	if n == 0 {
		t.Error("the data folder is empty")
	}
	data, _ := json.Marshal(cli.HubInfo{URL: srv.URL, PID: 1})
	if strings.Contains(strings.ToLower(string(data)), "token") {
		t.Errorf("hub.json would carry a token: %s", data)
	}
	req, _ := http.NewRequest("POST", srv.URL+"/v1/items/W-1/approve", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Errorf("POST without a token: %d", resp.StatusCode)
	}
}
