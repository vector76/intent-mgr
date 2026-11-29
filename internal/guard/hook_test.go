package guard

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHook(t *testing.T) {
	t.Setenv("IMGR_URL", "")
	run := func(in string) string {
		var out bytes.Buffer
		if code := HookMain(strings.NewReader(in), &out); code != 0 {
			t.Fatalf("exit %d", code)
		}
		return out.String()
	}
	for _, in := range []string{
		`{"tool_name":"Read","tool_input":{"file_path":"x"}}`,
		`{"tool_name":"Bash","tool_input":{"command":"ls -la"}}`,
		`{"tool_name":"PowerShell","tool_input":{"command":"Get-ChildItem"}}`,
		// a delete inside the session's folder, which the hook takes from its cwd (W-N438)
		`{"tool_name":"Bash","cwd":"C:\\Users\\u\\src\\proj","tool_input":{"command":"rm -rf build"}}`,
	} {
		if out := run(in); out != "" {
			t.Errorf("%s was denied: %s", in, out)
		}
	}
	for _, in := range []string{
		"not json",
		`{"tool_name":"Bash","tool_input":{"command":"rm -rf build"}}`,
		`{"tool_name":"Bash","cwd":"C:\\Users\\u","tool_input":{"command":"rm -rf build"}}`,
		`{"tool_name":"Bash","cwd":"C:\\Users\\u\\src\\proj","tool_input":{"command":"rm -rf ../other"}}`,
		`{"tool_name":"Bash","tool_input":{"command":"git reset --hard"}}`,
		`{"tool_name":"PowerShell","tool_input":{"command":"Remove-Item -Recurse -Force C:\\Windows"}}`,
	} {
		out := run(in)
		if !strings.Contains(out, `"permissionDecision":"deny"`) || !strings.Contains(out, "Blocked by the command guard") {
			t.Errorf("%q was not denied: %s", in, out)
		}
	}
}

// The steward has no item to report on, so its block message says to tell the owner.
func TestMessageByRole(t *testing.T) {
	v := Verdict{Rule: "core.git:reset-hard", Reason: "discards changes"}
	t.Setenv("IMGR_ROLE", "worker")
	if m := v.Message(); !strings.Contains(m, "imgr report --status blocked") {
		t.Errorf("worker: %s", m)
	}
	t.Setenv("IMGR_ROLE", "steward")
	if m := v.Message(); strings.Contains(m, "imgr report") || !strings.Contains(m, "tell the owner in your reply") {
		t.Errorf("steward: %s", m)
	}
}

// The hook lets a command through unchecked only when the hub clearly says the owner turned
// the guard off; any other answer, or no hub, leaves it on (R-5YFH, R-ANHM).
func TestHookFollowsTheSwitch(t *testing.T) {
	const reset = `{"tool_name":"Bash","tool_input":{"command":"git reset --hard"}}`
	hub := func(code int, body string) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/guard" {
				return // the block report
			}
			if r.Header.Get("Authorization") != "Bearer tok" {
				w.WriteHeader(401)
				return
			}
			w.WriteHeader(code)
			w.Write([]byte(body))
		}))
		t.Cleanup(srv.Close)
		return srv.URL
	}
	t.Setenv("IMGR_TOKEN", "tok")
	for _, c := range []struct {
		name, url string
		denied    bool
	}{
		{"off", hub(200, `{"result":"off"}`), false},
		{"on", hub(200, `{"result":"on"}`), true},
		{"refused", hub(403, `{"error":"no","result":"off"}`), true},
		{"garbled", hub(200, `off`), true},
		{"unreachable", "http://127.0.0.1:1", true},
		{"no hub", "", true},
	} {
		t.Setenv("IMGR_URL", c.url)
		var out bytes.Buffer
		HookMain(strings.NewReader(reset), &out)
		if denied := strings.Contains(out.String(), `"permissionDecision":"deny"`); denied != c.denied {
			t.Errorf("%s: denied %v, want %v: %s", c.name, denied, c.denied, out.String())
		}
	}
}

// An allowed command is let through without asking the hub: only a command the guard would
// deny costs a round trip.
func TestHookAsksHubOnlyOnDeny(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/guard" {
			asked++
			w.Write([]byte(`{"result":"on"}`))
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("IMGR_URL", srv.URL)
	t.Setenv("IMGR_TOKEN", "tok")
	var out bytes.Buffer
	HookMain(strings.NewReader(`{"tool_name":"Bash","tool_input":{"command":"git status"}}`), &out)
	if asked != 0 || strings.Contains(out.String(), "deny") {
		t.Errorf("allowed command: asked the hub %d time(s): %s", asked, out.String())
	}
	HookMain(strings.NewReader(`{"tool_name":"Bash","tool_input":{"command":"git reset --hard"}}`), &out)
	if asked != 1 || !strings.Contains(out.String(), "deny") {
		t.Errorf("denied command: asked the hub %d time(s): %s", asked, out.String())
	}
}
