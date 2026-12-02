package hub

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"sync"
	"time"
)

// One-time sign-in keys (D-T2VB, R-53W3, R-G1CD). The tray's open item, and a click on one of
// its popups, opens the browser on a URL whose ?key= is a fresh key of this kind, not the
// owner's token. The startup link's check (ownerLink, web.go) takes it once and sets the
// owner's cookie as the startup link does. The URL is on the browser's command line, which any
// program running as the owner can read; by the time one reads it the key has been used or
// has expired. The owner's token stays inside the hub process.

// signInKeyLife is how long a sign-in key works if it isn't used: long enough for a browser
// that wasn't running to start and open the URL, short enough that a key read from a
// command line has expired.
const signInKeyLife = 10 * time.Second

// signInKeys holds the keys not yet used. Each is tied to the start of the hub that made it
// (its boot), so a key works only on that hub. Its lock is its own, never the hub's.
var signInKeys = struct {
	mu   sync.Mutex
	keys map[string]signInKey
}{keys: map[string]signInKey{}}

type signInKey struct {
	boot    string
	expires time.Time
}

// newSignInKey makes a key that signs one browser in as the owner, once, within
// signInKeyLife. It starts with "s-" so it can never be mistaken for the owner's token.
func (h *Hub) newSignInKey() string { return h.newSignInKeyAt(time.Now()) }

func (h *Hub) newSignInKeyAt(at time.Time) string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	k := "s-" + hex.EncodeToString(b)
	signInKeys.mu.Lock()
	defer signInKeys.mu.Unlock()
	for key, v := range signInKeys.keys { // the expired ones go, so the map stays small
		if !at.Before(v.expires) {
			delete(signInKeys.keys, key)
		}
	}
	signInKeys.keys[k] = signInKey{boot: h.boot, expires: at.Add(signInKeyLife)}
	return k
}

// takeSignInKey says whether key is a sign-in key this hub made that hasn't been used and
// hasn't expired. Either way it is used up: a key works once.
func (h *Hub) takeSignInKey(key string) bool { return h.takeSignInKeyAt(key, time.Now()) }

func (h *Hub) takeSignInKeyAt(key string, at time.Time) bool {
	if !strings.HasPrefix(key, "s-") {
		return false
	}
	signInKeys.mu.Lock()
	defer signInKeys.mu.Unlock()
	v, ok := signInKeys.keys[key]
	if !ok {
		return false
	}
	delete(signInKeys.keys, key)
	return v.boot == h.boot && at.Before(v.expires)
}

// signInURL is the URL that opens path (a page of the UI, "/" for Inbox & work) signed in as
// the owner, with a fresh one-time key.
func (h *Hub) signInURL(path string) string {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		path = "/"
	}
	sep := "?"
	if strings.Contains(path, "?") { // a path with a query (a link the app window hands over)
		sep = "&"
	}
	return strings.TrimRight(h.URL(), "/") + path + sep + "key=" + h.newSignInKey()
}
