package hub

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// The tray's open item signs the browser in with a fresh one-time key (D-T2VB, R-53W3): it
// works once, expires within seconds, isn't the owner's token, and works only on the hub
// that made it.

func cookieOf(resp *http.Response) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == ownerCookie {
			return c
		}
	}
	return nil
}

func TestSignInKeyWorksOnce(t *testing.T) {
	h := waitHub(t, "W-1")
	srv := ownerServer(t, h)
	h.url = srv.URL
	u := h.signInURL("/items/W-1")
	if strings.Contains(u, h.OwnerToken()) || strings.Contains(u, url.QueryEscape(h.OwnerToken())) {
		t.Fatalf("the owner's token is in the URL: %s", u)
	}
	if !strings.HasPrefix(u, srv.URL+"/items/W-1?key=s-") {
		t.Fatalf("URL: %s", u)
	}
	resp := getNoRedirect(t, u, "")
	c := cookieOf(resp)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/items/W-1" {
		t.Errorf("first use: %d to %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if c == nil || c.Value != h.OwnerToken() || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Fatalf("first use: cookie %+v", c)
	}
	// The cookie signs the browser in as the owner: a form is accepted.
	if err := h.uiOwner(&http.Request{Header: http.Header{"Cookie": {ownerCookie + "=" + c.Value}}}); err != nil {
		t.Errorf("the cookie isn't the owner's: %v", err)
	}
	// A second use of the same key gives nothing.
	resp = getNoRedirect(t, u, "")
	if cookieOf(resp) != nil || !strings.Contains(resp.Header.Get("Location"), "err=") {
		t.Errorf("second use: cookie %v, to %q", cookieOf(resp), resp.Header.Get("Location"))
	}
	// The key never works as a token for the API or as a cookie.
	k := h.newSignInKey()
	if h.isOwnerToken(k) {
		t.Error("a sign-in key passes as the owner's token")
	}
	if err := h.uiOwner(&http.Request{Header: http.Header{"Cookie": {ownerCookie + "=" + k}}}); err == nil {
		t.Error("a sign-in key works as the owner's cookie")
	}
}

func TestSignInKeyExpires(t *testing.T) {
	h := waitHub(t)
	at := time.Now()
	k := h.newSignInKeyAt(at)
	if !h.takeSignInKeyAt(h.newSignInKeyAt(at), at.Add(signInKeyLife-time.Second)) {
		t.Error("a key used within its life didn't work")
	}
	if h.takeSignInKeyAt(k, at.Add(signInKeyLife)) {
		t.Error("an expired key worked")
	}
	if h.takeSignInKeyAt(k, at) {
		t.Error("an expired key works after it was tried")
	}
	if signInKeyLife > 30*time.Second {
		t.Errorf("a key lives %v, not seconds", signInKeyLife)
	}
	// Only the hub that made a key takes it.
	other := waitHub(t)
	k = h.newSignInKey()
	if other.takeSignInKey(k) {
		t.Error("another hub took the key")
	}
	if h.takeSignInKey(k) {
		t.Error("a key tried on another hub still works afterwards (a key is used up by its first try)")
	}
	if h.takeSignInKey(h.OwnerToken()) || h.takeSignInKey("") {
		t.Error("the owner's token or nothing passes as a sign-in key")
	}
}

// A path that already has a query gets the key added with &, not a second ?.
func TestSignInURLWithQuery(t *testing.T) {
	h := waitHub(t, "W-1")
	u := h.signInURL("/runs/r1?tail=50")
	if !strings.HasPrefix(u, h.URL()+"/runs/r1?tail=50&key=s-") || strings.Count(u, "?") != 1 {
		t.Fatalf("URL: %s", u)
	}
}
