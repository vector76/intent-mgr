package hub

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"intent-mgr/internal/cli"
	"intent-mgr/internal/guard"
)

// The command guard's switch (R-5YFH).

const resetHard = `{"tool_name":"Bash","tool_input":{"command":"git reset --hard"}}`

func hookDenies() (bool, string) {
	var out bytes.Buffer
	guard.HookMain(strings.NewReader(resetHard), &out)
	return strings.Contains(out.String(), `"permissionDecision":"deny"`), out.String()
}

// fakeGuardSwitch is the fake worker of mode guardswitch: it runs the real hook for a
// destructive command three times, each when the test says go, with the owner switching the
// guard in between.
func fakeGuardSwitch() int {
	dir := os.Getenv("FAKECLAUDE_OUT")
	for step := 1; step <= 3; step++ {
		deadline := time.Now().Add(20 * time.Second)
		for {
			if _, err := os.Stat(filepath.Join(dir, fmt.Sprintf("go-%d", step))); err == nil {
				break
			}
			if time.Now().After(deadline) {
				return 1
			}
			time.Sleep(20 * time.Millisecond)
		}
		_, out := hookDenies()
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("verdict-%d.tmp", step)), []byte(out), 0o600)
		os.Rename(filepath.Join(dir, fmt.Sprintf("verdict-%d.tmp", step)), filepath.Join(dir, fmt.Sprintf("verdict-%d", step)))
	}
	return 0
}

func (th *testHub) waitFile(name string) string {
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(filepath.Join(th.out, name)); err == nil {
			return string(data)
		}
		time.Sleep(20 * time.Millisecond)
	}
	th.t.Fatalf("no %s from the worker", name)
	return ""
}

var noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// uiForm posts one of the UI's forms from the owner's browser (with the owner's cookie) and
// returns where it redirects.
func (th *testHub) uiForm(path string, form url.Values) string {
	return th.uiFormAs(path, form, th.OwnerToken())
}

// uiFormAs posts a form with the given owner cookie, or with none if it is empty.
func (th *testHub) uiFormAs(path string, form url.Values, cookie string) string {
	req, _ := http.NewRequest("POST", th.URL()+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: ownerCookie, Value: cookie})
	}
	resp, err := noRedirect.Do(req)
	if err != nil {
		th.t.Fatal(err)
	}
	resp.Body.Close()
	return resp.Header.Get("Location")
}

func (th *testHub) page(path string) string {
	resp, err := http.Get(th.URL() + path)
	if err != nil {
		th.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return string(body)
}

// A running worker follows the switch from its next command, with no restart: blocked while
// on, let through while off, blocked again once back on.
func TestGuardSwitchReachesARunningWorker(t *testing.T) {
	th := newTestHub(t, "guardswitch")
	if s := th.GuardState(); s != "on" { // newTestHub turns it on for the guard's modes
		t.Fatalf("the guard is %s", s)
	}
	id := th.addItem(makeProject(t, false))
	th.waitStatus(id, StRunning)
	step := func(n int) string {
		os.WriteFile(filepath.Join(th.out, fmt.Sprintf("go-%d", n)), nil, 0o600)
		return th.waitFile(fmt.Sprintf("verdict-%d", n))
	}
	denied := func(v string) bool { return strings.Contains(v, `"permissionDecision":"deny"`) }
	if v := step(1); !denied(v) {
		t.Errorf("guard on: not blocked: %q", v)
	}
	th.must("POST", "/v1/settings", map[string]any{"guard": "off"})
	if v := step(2); denied(v) {
		t.Errorf("guard off: still blocked: %s", v)
	}
	th.must("POST", "/v1/settings", map[string]any{"guard": "on"})
	if v := step(3); !denied(v) {
		t.Errorf("guard back on: not blocked: %q", v)
	}
	it := th.waitStatus(id, StHeld, StDone)
	if it.Status != StHeld || !strings.Contains(it.HoldReason, "command guard blocked 2 command(s)") {
		t.Errorf("%s: %s", it.Status, it.HoldReason)
	}
	th.mu.Lock()
	runs := len(th.runsOf(id))
	th.mu.Unlock()
	if runs != 1 {
		t.Errorf("%d runs: the worker was restarted", runs)
	}
}

// The steward's hook follows the switch the same way.
func TestGuardSwitchReachesTheSteward(t *testing.T) {
	th := newTestHub(t, "noreport")
	th.mu.Lock()
	th.st.Stewards = append(th.st.Stewards, &Steward{Project: "P-1", Name: "steward-of-p", Token: "steward-token", State: "running"})
	th.mu.Unlock()
	t.Setenv("IMGR_URL", th.URL())
	t.Setenv("IMGR_TOKEN", "steward-token")
	t.Setenv("IMGR_ROLE", "steward")
	if d, out := hookDenies(); d {
		t.Errorf("guard off by default: the steward's command was blocked: %s", out)
	}
	th.must("POST", "/v1/settings", map[string]any{"guard": "on"})
	if d, out := hookDenies(); !d {
		t.Errorf("guard on: the steward's command wasn't blocked: %s", out)
	}
	th.must("POST", "/v1/settings", map[string]any{"guard": "off"})
	if d, out := hookDenies(); d {
		t.Errorf("guard off: the steward's command was blocked: %s", out)
	}
	th.must("POST", "/v1/settings", map[string]any{"guard": "on"})
	if d, out := hookDenies(); !d {
		t.Errorf("guard back on: the steward's command wasn't blocked: %s", out)
	}
}

// Only the owner switches it: a worker's or the steward's token is refused by the API and by
// the UI's form, and so is a form with no token (R-T91M). Each change is in the history with
// its time, the settings page and every other page show the state, and it survives a restart.
func TestGuardSwitchOwnerOnly(t *testing.T) {
	th := newTestHub(t, "noreport")
	th.mu.Lock()
	th.st.Workers = append(th.st.Workers, &Worker{Name: "amber-heron", Token: "worker-token", State: WRunning})
	th.st.Stewards = append(th.st.Stewards, &Steward{Project: "P-1", Name: "steward-of-p", Token: "steward-token"})
	th.st.Settings.GuardOn = true // as if the owner had turned it on before
	th.mu.Unlock()

	if p := th.page("/projects"); !strings.Contains(p, "The command guard is on") || !strings.Contains(p, "Turn the guard off") || !strings.Contains(p, `data-guard="on"`) {
		t.Errorf("settings page with the guard on:\n%s", p)
	}
	for _, p := range []string{"/", "/digest", "/projects", "/chat"} {
		body := th.page(p)
		if !strings.Contains(body, `class="lock locked" id="guard-lock" data-guard="on" href="/projects#guard"`) || !strings.Contains(body, "🔒") || strings.Contains(body, "🔓") || strings.Contains(body, `id="guard-off"`) {
			t.Errorf("%s doesn't show the locked padlock", p)
		}
	}
	for _, tok := range []string{"worker-token", "steward-token"} {
		if code, msg := th.call("POST", "/v1/settings", map[string]any{"guard": "off"}, tok); code != 403 {
			t.Errorf("API with %s: %d %s", tok, code, msg)
		}
	}
	for _, tok := range []string{"worker-token", "steward-token", "", "nonsense"} {
		loc := th.uiFormAs("/ui/guard", url.Values{"guard": {"off"}, "token": {th.OwnerToken()}, "back": {"/projects"}}, tok)
		if !strings.Contains(loc, "err=") {
			t.Errorf("UI form with %q: %s", tok, loc)
		}
	}
	if s := th.GuardState(); s != "on" {
		t.Fatalf("an agent switched the guard %s", s)
	}
	if code, out := th.call("GET", "/v1/guard", nil, "worker-token"); code != 200 || out != "on" {
		t.Errorf("worker reading the state: %d %s", code, out)
	}

	loc := th.uiForm("/ui/guard", url.Values{"guard": {"off"}, "back": {"/projects"}})
	if !strings.Contains(loc, "msg=") || th.GuardState() != "off" {
		t.Fatalf("owner's UI form: %s, guard %s", loc, th.GuardState())
	}
	if out := th.must("POST", "/v1/settings", map[string]any{}); !strings.Contains(out, "command guard: off since ") {
		t.Errorf("settings: %s", out)
	}
	th.mu.Lock()
	th.st.Items = append(th.st.Items, &Item{ID: "W-ZZZZ", Title: "t", Status: StHeld})
	th.st.Runs = append(th.st.Runs, &Run{ID: "run-9", Worker: "amber-heron", Item: "W-ZZZZ"})
	th.mu.Unlock()
	for _, p := range []string{"/", "/digest", "/projects", "/chat", "/items/W-ZZZZ", "/runs/run-9"} {
		body := th.page(p)
		if !strings.Contains(body, `class="lock unlocked" id="guard-lock" data-guard="off" href="/projects#guard" title="The command guard is off (since `) || !strings.Contains(body, "🔓") || strings.Contains(body, "🔒") {
			t.Errorf("%s doesn't show the unlocked padlock", p)
		}
		if strings.Contains(body, `id="guard-off"`) || strings.Contains(body, "Turn it back on</a>") {
			t.Errorf("%s still shows the guard-off banner", p)
		}
	}
	if p := th.page("/projects"); !strings.Contains(p, "Turn the guard on") {
		t.Errorf("settings page with the guard off has no switch back")
	}
	th.must("POST", "/v1/settings", map[string]any{"guard": "off"}) // unchanged: no new history
	th.must("POST", "/v1/settings", map[string]any{"guard": "on"})
	th.mu.Lock()
	hist := th.guardHistory()
	th.mu.Unlock()
	if len(hist) != 2 || !strings.Contains(hist[0].Text, "turned the command guard off") || !strings.Contains(hist[1].Text, "turned the command guard on") {
		t.Fatalf("history: %+v", hist)
	}
	for _, e := range hist {
		if _, err := time.Parse(time.RFC3339, e.At); err != nil {
			t.Errorf("history time %q: %v", e.At, err)
		}
	}
	if p := th.page("/projects"); !strings.Contains(p, "turned the command guard off") || !strings.Contains(p, `data-guard="on"`) {
		t.Errorf("settings page doesn't list the changes, or still says off")
	}
	if code, msg := th.call("POST", "/v1/settings", map[string]any{"guard": "maybe"}, ""); code != 400 {
		t.Errorf("bad value: %d %s", code, msg)
	}

	th.must("POST", "/v1/settings", map[string]any{"guard": "off"})
	h2, err := New(Config{Dir: th.cfg.Dir, Imgr: os.Args[0], ForceGuard: true})
	if err != nil {
		t.Fatal(err)
	}
	if s := h2.GuardState(); s != "off" {
		t.Errorf("after a restart the guard is %s", s)
	}
}

// The owner switches it from the command line, and imgr settings shows it.
func TestGuardSwitchFromTheCommandLine(t *testing.T) {
	th := newTestHub(t, "noreport")
	home := t.TempDir()
	data, _ := json.Marshal(cli.HubInfo{URL: th.URL()})
	os.WriteFile(filepath.Join(home, "hub.json"), data, 0o600)
	t.Setenv("IMGR_HOME", home)
	t.Setenv("IMGR_OWNER_TOKEN", th.OwnerToken())
	t.Setenv("IMGR_TOKEN", "")
	t.Setenv("IMGR_URL", "")
	if out := client("settings"); !strings.HasPrefix(out, "exit 0") || !strings.Contains(out, "command guard: off (the default)") {
		t.Errorf("show: %s", out)
	}
	if out := client("settings", "--guard", "on"); !strings.Contains(out, "command guard: on since") {
		t.Errorf("on: %s", out)
	}
	if out := client("settings", "--guard", "off"); !strings.HasPrefix(out, "exit 0") || !strings.Contains(out, "command guard: off since") {
		t.Errorf("off: %s", out)
	}
	if th.GuardState() != "off" {
		t.Errorf("not switched off")
	}
	if out := client("settings", "--guard", "on"); !strings.Contains(out, "command guard: on since") {
		t.Errorf("on: %s", out)
	}
}

// While the guard is off, the start-up check no longer refuses runs for a missing guard;
// turned back on, it refuses them again (R-ANHM applies while the guard is on).
func TestNoGuardRunsOnlyWhileOff(t *testing.T) {
	old := guardReady
	guardReady = func() bool { return false }
	defer func() { guardReady = old }()
	if _, err := exec.LookPath(findPython()); err != nil {
		t.Skip("python is needed for the intent-kit stubs")
	}
	t.Setenv("FAKECLAUDE_MODE", "noreport")
	h, err := New(Config{Dir: t.TempDir(), Addr: "127.0.0.1:0", MaxWorkers: 2, Model: "fake",
		Claude: os.Args[0], Imgr: os.Args[0], RunTimeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := h.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { srv.Close(); h.Stop() }()
	th := &testHub{h, t, t.TempDir()}
	th.must("POST", "/v1/settings", map[string]any{"guard": "off"})
	if out := th.must("POST", "/v1/settings", map[string]any{}); !strings.Contains(out, "can't be installed") {
		t.Errorf("settings don't warn that runs have no guard: %s", out)
	}
	if p := th.page("/projects"); !strings.Contains(p, "can't be installed") {
		t.Errorf("settings page doesn't warn that runs have no guard")
	}
	id := th.addItem(makeProject(t, false))
	it := th.waitStatus(id, StHeld)
	th.mu.Lock()
	n := len(th.runsOf(id))
	th.mu.Unlock()
	if n != 1 || strings.Contains(it.HoldReason, "no agent runs without it") {
		t.Fatalf("guard off: %d runs, hold: %s", n, it.HoldReason)
	}
	th.must("POST", "/v1/settings", map[string]any{"guard": "on"})
	th.must("POST", "/v1/items/"+id+"/reply", map[string]any{"text": "Carry on."})
	it = th.waitStatus(id, StHeld)
	if !strings.Contains(it.HoldReason, "no agent runs without it") {
		t.Errorf("guard back on: hold: %s", it.HoldReason)
	}
}
