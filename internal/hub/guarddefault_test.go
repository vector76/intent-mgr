package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The command guard is off unless the owner has turned it on (R-5YFH, I-6PKP).

// A hub with no saved setting runs with the guard off: the padlock is unlocked and plain, the
// settings page says off is the default, and a worker's destructive command isn't checked.
func TestGuardOffByDefault(t *testing.T) {
	th := newTestHub(t, "noreport")
	if s := th.GuardState(); s != "off" {
		t.Fatalf("a fresh hub's guard is %s", s)
	}
	th.mu.Lock()
	th.st.Workers = append(th.st.Workers, &Worker{Name: "amber-heron", Token: "worker-token", State: WRunning})
	th.mu.Unlock()
	t.Setenv("IMGR_URL", th.URL())
	t.Setenv("IMGR_TOKEN", "worker-token")
	t.Setenv("IMGR_ROLE", "worker")
	if d, out := hookDenies(); d {
		t.Errorf("guard off by default: a worker's command was blocked: %s", out)
	}
	for _, p := range []string{"/", "/projects", "/chat"} {
		body := th.page(p)
		if !strings.Contains(body, `class="lock unlocked" id="guard-lock" data-guard="off"`) || !strings.Contains(body, "🔓") || strings.Contains(body, "🔒") {
			t.Errorf("%s doesn't show the unlocked padlock", p)
		}
	}
	p := th.page("/projects")
	if !strings.Contains(p, `<span class="st">off</span> The command guard is off, the default`) || !strings.Contains(p, "Turn the guard on") {
		t.Errorf("settings page doesn't present off as the normal state")
	}
	if strings.Contains(p, `<span class="st held">off</span>`) {
		t.Errorf("settings page still shows off as a warning")
	}
	if out := th.must("POST", "/v1/settings", map[string]any{}); !strings.Contains(out, "command guard: off (the default)") {
		t.Errorf("settings: %s", out)
	}
	// Turned on, it holds across a restart, and blocks again.
	th.must("POST", "/v1/settings", map[string]any{"guard": "on"})
	if d, out := hookDenies(); !d {
		t.Errorf("guard on: a worker's command wasn't blocked: %s", out)
	}
	h2, err := New(Config{Dir: th.cfg.Dir, Imgr: os.Args[0], ForceGuard: true})
	if err != nil {
		t.Fatal(err)
	}
	if s := h2.GuardState(); s != "on" {
		t.Errorf("after a restart the guard is %s", s)
	}
}

// The padlock's style: off is plain and muted, with no background of its own, in both themes;
// on is on green.
func TestGuardPadlockStyle(t *testing.T) {
	css := uiCSS(t)
	rule := func(sel string) string {
		i := strings.Index(css, sel+" {")
		if i < 0 {
			t.Fatalf("no rule for %s", sel)
		}
		return css[i : i+strings.Index(css[i:], "}")]
	}
	if r := rule(".lock.unlocked"); !strings.Contains(r, "background:transparent") || !strings.Contains(r, "grayscale") {
		t.Errorf("unlocked padlock isn't plain and muted: %s", r)
	}
	for _, sel := range []string{".lock.unlocked", ".lock.unlocked:hover"} {
		if r := rule(sel); strings.Contains(r, "#") || strings.Contains(r, "--err") || strings.Contains(r, "--warn") {
			t.Errorf("%s has a colour of alarm: %s", sel, r)
		}
	}
	if r := rule(".lock.locked"); !strings.Contains(r, "background:var(--ok)") {
		t.Errorf("locked padlock isn't on green: %s", r)
	}
	if strings.Contains(css, "[data-theme=dark] .lock") || strings.Contains(css, ".lock.unlocked { background:var(--err") {
		t.Errorf("the padlock has a theme-specific style")
	}
}

// A state file from before the guard was off by default stored only the exception "guard
// off". Carried over: off stays off; on because the owner turned it on stays on; on because
// nobody touched the switch becomes off. A file in the new form is taken as it is.
func TestGuardSettingCarriedOver(t *testing.T) {
	const turnedOff = `{"At":"2026-11-27T10:00:00Z","Text":"the owner turned the command guard off (for every project and running agent, from their next command)"}`
	const turnedOn = `{"At":"2026-11-27T11:00:00Z","Text":"the owner turned the command guard on (for every project and running agent, from their next command)"}`
	const other = `{"At":"2026-11-27T12:00:00Z","Text":"the owner set the limit on worker runs at once to 3"}`
	const itemEv = `{"At":"2026-11-27T13:00:00Z","Item":"W-AAAA","Text":"the command guard blocked 1 command(s)"}`
	cases := []struct {
		name, settings, history string
		want                    bool
	}{
		{"old file, guard off", `{"GuardOff":true}`, turnedOff, false},
		{"old file, guard off, never switched in the history", `{"GuardOff":true}`, ``, false},
		{"old file, owner turned it on", `{}`, turnedOff + "," + turnedOn + "," + other + "," + itemEv, true},
		{"old file, owner turned it off then on then off", `{"GuardOff":true}`, turnedOff + "," + turnedOn + "," + turnedOff, false},
		{"old file, switch never touched", `{"Model":"haiku"}`, other + "," + itemEv, false},
		{"old file, no settings at all", ``, ``, false},
		{"new file, on", `{"GuardOn":true}`, ``, true},
		{"new file, off after being on", `{"GuardOn":false}`, turnedOn, false},
	}
	for _, c := range cases {
		path := filepath.Join(t.TempDir(), "state.json")
		body := `{"Seq":{}`
		if c.settings != "" {
			body += `,"Settings":` + c.settings
		}
		body += `,"History":[` + c.history + `]}`
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		st, err := loadState(path)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if st.Settings.GuardOn != c.want || st.Settings.GuardOff {
			t.Errorf("%s: GuardOn %v, GuardOff %v; want on %v", c.name, st.Settings.GuardOn, st.Settings.GuardOff, c.want)
		}
		// Saved again, it is in the new form and reads back the same.
		if err := saveState(path, st); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(path)
		if !strings.Contains(string(data), `"GuardOn": `) || strings.Contains(string(data), `"GuardOff"`) {
			t.Errorf("%s: saved settings aren't in the new form", c.name)
		}
		if st2, _ := loadState(path); st2.Settings.GuardOn != c.want {
			t.Errorf("%s: after saving, GuardOn %v", c.name, st2.Settings.GuardOn)
		}
	}
}
