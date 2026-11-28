package hub

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeDashboard stands in for the usage dashboard's GET /slack (cc_usage_dashboard,
// docs/slack-indicator.md), answering whatever the test last set.
type fakeDashboard struct {
	*httptest.Server
	mu   sync.Mutex
	body string
	hits int
}

func newFakeDashboard(t *testing.T) *fakeDashboard {
	d := &fakeDashboard{body: slackBody(0.1, 0.2)}
	d.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/slack" {
			http.NotFound(w, r)
			return
		}
		d.mu.Lock()
		body := d.body
		d.hits++
		d.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, body)
	}))
	t.Cleanup(d.Close)
	return d
}

func (d *fakeDashboard) set(body string) {
	d.mu.Lock()
	d.body = body
	d.mu.Unlock()
}

func (d *fakeDashboard) hitCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.hits
}

// slackBody is a /slack answer in the dashboard's shape, with the two windows' slack fractions.
func slackBody(session, weekly float64) string {
	win := func(f float64) map[string]any {
		return map[string]any{"window_start": "2026-11-28T10:00:00Z", "window_end": "2026-11-28T15:00:00Z",
			"percent_used": 40 - f*100, "percent_expected": 40.0, "slack_fraction": f}
	}
	data, _ := json.Marshal(map[string]any{"now": "2026-11-28T12:00:00Z", "session": win(session), "weekly": win(weekly),
		"fable_weekly": nil, "slack_combined_fraction": min(session, weekly), "paused": false, "release_recommended": false,
		"gates": map[string]bool{"session_headroom": false, "weekly_headroom": true, "fable_headroom": true, "baseline_freshness": true, "not_paused": true}})
	return string(data)
}

// noMeasurement is the dashboard's answer before any in-window snapshot has arrived.
const noMeasurement = `{"now":"2026-11-28T12:00:00Z","session":null,"weekly":{"window_start":"2026-11-23T00:00:00Z","window_end":"2026-11-30T00:00:00Z","percent_used":null,"percent_expected":71.4,"slack_fraction":null},"fable_weekly":null,"slack_combined_fraction":null,"paused":false,"release_recommended":false,"gates":{}}`

func newQuotaHub(t *testing.T, mode string) *testHub {
	if _, err := exec.LookPath(findPython()); err != nil {
		t.Skip("python is needed for the intent-kit stubs")
	}
	out := t.TempDir()
	t.Setenv("FAKECLAUDE_MODE", mode)
	t.Setenv("FAKECLAUDE_OUT", out)
	h, err := New(Config{Dir: t.TempDir(), Addr: "127.0.0.1:0", MaxWorkers: 2, Model: "fake",
		Claude: os.Args[0], Imgr: os.Args[0], RunTimeout: 30 * time.Second, ForceGuard: true, QuotaPoll: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := h.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close(); h.Stop() })
	return &testHub{h, t, out}
}

func (th *testHub) quotaNow() QuotaView {
	th.mu.Lock()
	defer th.mu.Unlock()
	return th.quotaView()
}

// waitQuota waits until the hub's reading of the dashboard satisfies ok.
func (th *testHub) waitQuota(ok func(QuotaView) bool) QuotaView {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if v := th.quotaNow(); ok(v) {
			return v
		}
		time.Sleep(20 * time.Millisecond)
	}
	th.t.Fatalf("the quota reading never got there: %+v", th.quotaNow())
	return QuotaView{}
}

// quotaPage is a page that must render.
func (th *testHub) quotaPage(path string) string {
	body := th.page(path)
	if strings.Contains(body, "template error") {
		th.t.Fatalf("%s failed to render: %s", path, body)
	}
	return body
}

func (th *testHub) versionQuota() QuotaView {
	resp, err := http.Get(th.URL() + "/ui/version")
	if err != nil {
		th.t.Fatal(err)
	}
	defer resp.Body.Close()
	var v struct{ Quota QuotaView }
	json.NewDecoder(resp.Body).Decode(&v)
	return v.Quota
}

func iconShown(page string) bool {
	i := strings.Index(page, `id="quota-icon"`)
	if i < 0 {
		return false
	}
	end := strings.Index(page[i:], ">")
	return !strings.Contains(page[i:i+end], " hidden")
}

// Check 1: off by default, the default address, and both kept across a restart.
func TestQuotaSettingsPersist(t *testing.T) {
	dir := t.TempDir()
	h, err := New(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if h.st.Settings.QuotaThrottle || h.quotaURL() != "http://127.0.0.1:27899" {
		t.Fatalf("defaults: %+v %s", h.st.Settings, h.quotaURL())
	}
	if out, _ := h.ChangeSettings("", "", "", "", ""); !strings.Contains(out, "quota-pace throttle: off (usage dashboard at http://127.0.0.1:27899)") {
		t.Errorf("settings text: %s", out)
	}
	if _, err := h.ChangeQuota("sometimes", ""); err == nil {
		t.Error("accepted a switch that isn't on or off")
	}
	if _, err := h.ChangeQuota("", "not a url"); err == nil {
		t.Error("accepted an address that isn't one")
	}
	if _, err := h.ChangeQuota("on", "http://127.0.0.1:12345/slack/"); err != nil {
		t.Fatal(err)
	}
	h2, err := New(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if !h2.st.Settings.QuotaThrottle || h2.quotaURL() != "http://127.0.0.1:12345" {
		t.Errorf("after a restart: %+v", h2.st.Settings)
	}
	if _, err := h2.ChangeQuota("off", "default"); err != nil {
		t.Fatal(err)
	}
	if h2.st.Settings.QuotaThrottle || h2.st.Settings.QuotaURL != "" {
		t.Errorf("back to the defaults: %+v", h2.st.Settings)
	}
}

// Check 1 through the settings page: the form shows the defaults and changes both.
func TestQuotaSettingsPage(t *testing.T) {
	th := newQuotaHub(t, "noreport")
	page := th.quotaPage("/projects")
	if !strings.Contains(page, `action="/ui/quota"`) || !strings.Contains(page, "now http://127.0.0.1:27899") ||
		!strings.Contains(page, `<option value="">off (unchanged)</option>`) {
		t.Fatalf("the settings page lacks the throttle's form or its defaults")
	}
	loc := th.uiForm("/ui/quota", url.Values{"back": {"/projects"}, "quota_throttle": {"on"}, "quota_url": {"http://127.0.0.1:1/"}})
	if strings.Contains(loc, "err=") {
		t.Fatalf("refused: %s", loc)
	}
	th.mu.Lock()
	s := th.st.Settings
	th.mu.Unlock()
	if !s.QuotaThrottle || s.QuotaURL != "http://127.0.0.1:1" {
		t.Errorf("settings: %+v", s)
	}
	if loc := th.uiForm("/ui/quota", url.Values{"back": {"/projects"}, "quota_url": {"nonsense"}}); !strings.Contains(loc, "err=") {
		t.Errorf("a bad address was accepted: %s", loc)
	}
}

// Check 2: with the throttle off, items start whatever the dashboard reports.
func TestQuotaOffStartsAsBefore(t *testing.T) {
	d := newFakeDashboard(t)
	d.set(slackBody(-0.3, -0.2))
	th := newQuotaHub(t, "noreport")
	if _, err := th.ChangeQuota("", d.URL); err != nil {
		t.Fatal(err)
	}
	id := th.addItem(makeProject(t, false))
	th.waitStatus(id, StHeld) // it ran: noreport holds it after its run
	if d.hitCount() != 0 {
		t.Errorf("the dashboard was asked %d times with the throttle off", d.hitCount())
	}
	if iconShown(th.quotaPage("/")) {
		t.Error("the icon shows with the throttle off")
	}
}

// Checks 3, 4, 6 and 8: ahead of pace, a ready item waits and says why, the icon shows with
// which window and by how much, the steward still answers, and once the pace is back the
// item starts on its own.
func TestQuotaAheadOfPaceHoldsNewRuns(t *testing.T) {
	d := newFakeDashboard(t)
	d.set(slackBody(-0.125, 0.2))
	th := newQuotaHub(t, "noreport")
	if _, err := th.ChangeQuota("on", d.URL); err != nil {
		t.Fatal(err)
	}
	th.waitQuota(func(v QuotaView) bool { return v.Throttled })
	root := makeProject(t, true)
	id := th.addItem(root)
	time.Sleep(300 * time.Millisecond) // several scheduler passes (it is poked on every change)
	if it := th.item(id); it.Status != StReady || len(th.messages("start")) != 0 {
		t.Fatalf("it started while ahead of pace: %s", it.Status)
	}
	why := "quota use is ahead of pace in the 5-hour session window"
	if inbox := th.InboxText(); !strings.Contains(inbox, id+" (Add export) is waiting to start: "+why) {
		t.Errorf("inbox:\n%s", inbox)
	}
	if show, _ := th.ItemText(id); !strings.Contains(show, "Waiting to start: "+why) {
		t.Errorf("show:\n%s", show)
	}
	home := th.quotaPage("/")
	if !strings.Contains(home, "It waits because "+why) || !iconShown(home) {
		t.Errorf("the inbox page doesn't show the wait or the icon")
	}
	if item := th.quotaPage("/items/" + id); !strings.Contains(item, "It waits because "+why) || !iconShown(item) {
		t.Errorf("the item's page doesn't show the wait or the icon")
	}
	for _, p := range []string{"/projects", "/digest", "/chat"} {
		if !iconShown(th.quotaPage(p)) {
			t.Errorf("%s has no icon", p)
		}
	}
	q := th.versionQuota()
	if !q.Throttled || !strings.Contains(q.Title, "the 5-hour session window is 12.5% of its quota ahead of pace (52.5% used, 40.0% expected by now)") ||
		strings.Contains(q.Title, "weekly") {
		t.Errorf("the icon's tooltip: %+v", q)
	}
	if a := th.Activity(); a.Throttled != 1 || len(a.Soon) != 0 || !a.Safe {
		t.Errorf("activity: %+v", a)
	}

	// the steward's turn isn't held back
	m := strings.Fields(th.must("POST", "/v1/chat", map[string]any{"project": "notes", "text": "I want an export."}))[0]
	if r := th.waitReply(m); r == "" {
		t.Fatal("the steward didn't answer while throttled")
	}
	if it := th.item(id); it.Status != StReady {
		t.Fatalf("the item started with the steward's turn: %s", it.Status)
	}

	// both windows ahead: the tooltip names both
	d.set(slackBody(-0.125, -0.05))
	q = th.waitQuota(func(v QuotaView) bool { return strings.Contains(v.Title, "weekly window is 5.0%") })
	if !strings.Contains(q.Title, "5-hour session window is 12.5%") || q.Reason != "quota use is ahead of pace in the 5-hour session and the weekly window" {
		t.Errorf("tooltip with both: %s", q.Title)
	}

	// the amounts moving alone don't make the pages refresh; the tooltip follows them
	th.mu.Lock()
	v0 := th.version
	th.mu.Unlock()
	d.set(slackBody(-0.1, -0.05))
	th.waitQuota(func(v QuotaView) bool { return strings.Contains(v.Title, "window is 10.0%") })
	th.mu.Lock()
	v1 := th.version
	th.mu.Unlock()
	if v1 != v0 {
		t.Errorf("the page version moved from %d to %d on a new amount alone", v0, v1)
	}

	// back on pace: it starts on its own
	d.set(slackBody(0.01, 0.3))
	th.waitStatus(id, StRunning, StHeld)
	if q := th.versionQuota(); q.Throttled || q.Unavailable != "" {
		t.Errorf("after the pace is back: %+v", q)
	}
	if iconShown(th.quotaPage("/")) {
		t.Error("the icon still shows once nothing is held back")
	}
}

// Check 5: a run already going isn't stopped when the pace turns, and the hub's slot count
// still counts it.
func TestQuotaLeavesRunningRunsAlone(t *testing.T) {
	d := newFakeDashboard(t)
	th := newQuotaHub(t, "noreport")
	if _, err := th.ChangeQuota("on", d.URL); err != nil {
		t.Fatal(err)
	}
	th.waitQuota(func(v QuotaView) bool { return v.On && !v.Throttled && v.Unavailable == "" && d.hitCount() > 1 })
	// a run going: a live process the hub supervises, as launch leaves it
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	th.mu.Lock()
	th.st.Items = append(th.st.Items, &Item{ID: "W-RUN1", Status: StRunning, Worker: "amber-heron"})
	pr := &proc{cmd: cmd, item: "W-RUN1"}
	th.procs["run-x"] = pr
	th.mu.Unlock()
	d.set(slackBody(0.2, -0.4))
	th.waitQuota(func(v QuotaView) bool { return v.Throttled })
	time.Sleep(200 * time.Millisecond)
	th.mu.Lock()
	it, still := th.st.item("W-RUN1"), th.procs["run-x"] == pr
	runs := th.workerRuns()
	stopped := pr.stopped || pr.timeout.Load()
	delete(th.procs, "run-x")
	th.mu.Unlock()
	if it.Status != StRunning || !still || stopped || runs != 1 {
		t.Errorf("the running run was touched: status %s, still there %v, stopped %v, runs %d", it.Status, still, stopped, runs)
	}
	// kill runs its body once: if it had been called, this wouldn't run
	notKilled := false
	pr.once.Do(func() { notKilled = true })
	if !notKilled {
		t.Error("the running run was killed")
	}
}

// Check 7: with the dashboard not running, or reporting no measurement, items start as usual
// and the pages say the dashboard isn't available.
func TestQuotaDashboardUnavailable(t *testing.T) {
	d := newFakeDashboard(t)
	addr := d.URL
	d.Close() // nothing listens there now
	th := newQuotaHub(t, "noreport")
	if _, err := th.ChangeQuota("on", addr); err != nil {
		t.Fatal(err)
	}
	v := th.waitQuota(func(v QuotaView) bool { return v.Unavailable != "" })
	if !strings.Contains(v.Unavailable, "can't be reached") || v.Throttled {
		t.Errorf("unreachable: %+v", v)
	}
	id := th.addItem(makeProject(t, false))
	th.waitStatus(id, StHeld)
	for _, p := range []string{"/", "/projects", "/items/" + id} {
		page := th.quotaPage(p)
		if !strings.Contains(page, "the usage dashboard isn't available") || iconShown(page) {
			t.Errorf("%s doesn't say the dashboard isn't available, or shows the icon", p)
		}
	}
	if !strings.Contains(th.InboxText(), "the usage dashboard isn't available") {
		t.Errorf("inbox:\n%s", th.InboxText())
	}

	// a dashboard that reports no measurement holds nothing back either
	d2 := newFakeDashboard(t)
	d2.set(noMeasurement)
	if _, err := th.ChangeQuota("", d2.URL); err != nil {
		t.Fatal(err)
	}
	v = th.waitQuota(func(v QuotaView) bool { return strings.Contains(v.Unavailable, "no measurement") })
	if v.Throttled {
		t.Errorf("no measurement throttles: %+v", v)
	}
	if out, _ := th.ChangeSettings("", "", "", "", ""); !strings.Contains(out, "isn't available") {
		t.Errorf("settings text: %s", out)
	}
	// a dashboard that answers something else entirely
	d2.set("<html>not the dashboard</html>")
	th.waitQuota(func(v QuotaView) bool { return strings.Contains(v.Unavailable, "can't read") })
}

func TestReadQuota(t *testing.T) {
	d := newFakeDashboard(t)
	c := &http.Client{Timeout: time.Second}
	// one window between sessions (null), the other measured and on pace: nothing held, available
	d.set(`{"session":null,"weekly":{"percent_used":10,"percent_expected":30,"slack_fraction":0.2}}`)
	if r := readQuota(c, d.URL+"/"); r.Unavailable != "" || len(r.Ahead) != 0 {
		t.Errorf("on pace: %+v", r)
	}
	d.set(`{"session":{"percent_used":60,"percent_expected":50,"slack_fraction":-0.1},"weekly":{"percent_used":null,"percent_expected":30,"slack_fraction":null}}`)
	if r := readQuota(c, d.URL); r.Unavailable != "" || len(r.Ahead) != 1 || r.Ahead[0].Window != "5-hour session" || r.Ahead[0].Points < 9.99 || r.Ahead[0].Points > 10.01 {
		t.Errorf("session ahead: %+v", r)
	}
	if _, err := normQuotaURL("ftp://x"); err == nil {
		t.Error("accepted ftp")
	}
}
