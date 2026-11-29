package hub

import (
	"encoding/json"
	"html"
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
	d := &fakeDashboard{body: slackBody(0.1, 0.2, true)}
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

// slackBody is a /slack answer in the dashboard's shape, with the two windows' slack fractions
// and the dashboard's verdict, release_recommended.
func slackBody(session, weekly float64, release bool) string {
	win := func(f float64) map[string]any {
		return map[string]any{"window_start": "2026-11-28T10:00:00Z", "window_end": "2026-11-28T15:00:00Z",
			"percent_used": 40 - f*100, "percent_expected": 40.0, "slack_fraction": f}
	}
	data, _ := json.Marshal(map[string]any{"now": "2026-11-28T12:00:00Z", "session": win(session), "weekly": win(weekly),
		"fable_weekly": nil, "slack_combined_fraction": min(session, weekly), "paused": false, "release_recommended": release,
		"gates": map[string]bool{"session_headroom": false, "weekly_headroom": true, "fable_headroom": true, "baseline_freshness": true, "not_paused": true}})
	return string(data)
}

// noVerdict is an answer in the dashboard's shape without release_recommended (an older
// dashboard, say): no verdict to go on.
const noVerdict = `{"now":"2026-11-28T12:00:00Z","session":null,"weekly":{"window_start":"2026-11-23T00:00:00Z","window_end":"2026-11-30T00:00:00Z","percent_used":90,"percent_expected":71.4,"slack_fraction":-0.186},"fable_weekly":null,"slack_combined_fraction":null,"paused":false,"gates":{}}`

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

func (th *testHub) quotaHoldsNow() bool {
	th.mu.Lock()
	defer th.mu.Unlock()
	return th.quotaHolds()
}

// iconShown is the header's battery as the page renders it: "🪫", "🔋", or "" when it isn't shown.
func iconShown(page string) string {
	i := strings.Index(page, `id="quota-icon"`)
	if i < 0 {
		return ""
	}
	end := strings.Index(page[i:], "</a>")
	tag := page[i : i+end]
	if strings.Contains(tag[:strings.Index(tag, ">")], " hidden") {
		return ""
	}
	for _, g := range []string{"🪫", "🔋"} {
		if strings.Contains(tag, g) {
			return g
		}
	}
	return ""
}

// Check 1: off by default, the default address, and both kept across a restart.
func TestQuotaSettingsPersist(t *testing.T) {
	dir := t.TempDir()
	h, err := New(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if h.st.Settings.QuotaThrottle || h.quotaURL() != "http://127.0.0.1:27812" {
		t.Fatalf("defaults: %+v %s", h.st.Settings, h.quotaURL())
	}
	if out, _ := h.ChangeSettings("", "", "", "", ""); !strings.Contains(out, "quota-pace throttle: off (usage dashboard at http://127.0.0.1:27812)") {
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
	if !strings.Contains(page, `action="/ui/quota"`) || !strings.Contains(page, "now http://127.0.0.1:27812") ||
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
	d.set(slackBody(-0.3, -0.2, false))
	th := newQuotaHub(t, "noreport")
	if _, err := th.ChangeQuota("", d.URL); err != nil {
		t.Fatal(err)
	}
	id := th.addItem(makeProject(t, false))
	th.waitStatus(id, StHeld) // it ran: noreport holds it after its run
	if d.hitCount() != 0 {
		t.Errorf("the dashboard was asked %d times with the throttle off", d.hitCount())
	}
	for _, p := range []string{"/", "/projects", "/digest", "/chat", "/items/" + id} {
		if g := iconShown(th.quotaPage(p)); g != "" {
			t.Errorf("%s shows %s with the throttle off", p, g)
		}
	}
	if q := th.versionQuota(); q.On || q.Title != "" {
		t.Errorf("the icon's state with the throttle off: %+v", q)
	}
}

// W-VJ97 checks 2 and 4: while the dashboard doesn't allow slack release, a ready item waits
// and says why, with each window's used and expected percentages; the icon shows; the steward
// still answers; and once the dashboard allows slack release the item starts on its own.
func TestQuotaNoReleaseHoldsNewRuns(t *testing.T) {
	d := newFakeDashboard(t)
	d.set(slackBody(-0.125, 0.2, false))
	th := newQuotaHub(t, "noreport")
	if _, err := th.ChangeQuota("on", d.URL); err != nil {
		t.Fatal(err)
	}
	th.waitQuota(func(v QuotaView) bool { return v.Throttled })
	root := makeProject(t, true)
	id := th.addItem(root)
	time.Sleep(300 * time.Millisecond) // several scheduler passes (it is poked on every change)
	if it := th.item(id); it.Status != StReady || len(th.messages("start")) != 0 {
		t.Fatalf("it started while the dashboard doesn't allow slack release: %s", it.Status)
	}
	why := "the usage dashboard doesn't allow slack release: 5-hour session 52.5% used, 40.0% expected by now; weekly 20.0% used, 40.0% expected by now"
	// Held back only by the throttle: on the work list, not in the inbox (R-R7KW).
	if inbox := th.InboxText(); strings.Contains(inbox, id) {
		t.Errorf("inbox:\n%s", inbox)
	}
	if items := th.ItemsText(""); !strings.Contains(items, "waits to start: "+why) {
		t.Errorf("imgr items:\n%s", items)
	}
	if show, _ := th.ItemText(id); !strings.Contains(show, "Waiting to start: "+why) {
		t.Errorf("show:\n%s", show)
	}
	home := th.quotaPage("/")
	if !strings.Contains(home, "It waits because "+html.EscapeString(why)) || iconShown(home) != "🪫" {
		t.Errorf("the inbox page doesn't show the wait or the icon")
	}
	// W-NTSD check 1: the rendered tooltip keeps its line breaks, which the browser shows as lines
	if tip := `title="New worker runs wait (the usage dashboard doesn&#39;t allow slack release)` + "\n5-hour session: 52.5% used, 40.0% expected pace\nWeekly: 20.0% used, 40.0% expected pace\nPause: off\n"; !strings.Contains(home, tip) {
		i := strings.Index(home, `id="quota-icon"`)
		t.Errorf("the icon's tooltip isn't in lines:\n%s", home[i:i+400])
	}
	if item := th.quotaPage("/items/" + id); !strings.Contains(item, "It waits because "+html.EscapeString(why)) || iconShown(item) != "🪫" {
		t.Errorf("the item's page doesn't show the wait or the icon")
	}
	for _, p := range []string{"/projects", "/digest", "/chat"} {
		if g := iconShown(th.quotaPage(p)); g != "🪫" {
			t.Errorf("%s shows %q, not 🪫", p, g)
		}
	}
	q := th.versionQuota()
	tipHeld := "New worker runs wait (the usage dashboard doesn't allow slack release)\n5-hour session: 52.5% used, 40.0% expected pace\nWeekly: 20.0% used, 40.0% expected pace\nPause: off\nThey start"
	if !q.Throttled || !strings.HasPrefix(q.Title, tipHeld) || q.Reason != why {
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

	// the amounts moving alone don't make the pages refresh; the tooltip follows them
	th.mu.Lock()
	v0 := th.version
	th.mu.Unlock()
	d.set(slackBody(-0.1, -0.05, false))
	th.waitQuota(func(v QuotaView) bool { return strings.Contains(v.Title, "5-hour session: 50.0% used") })
	th.mu.Lock()
	v1 := th.version
	th.mu.Unlock()
	if v1 != v0 {
		t.Errorf("the page version moved from %d to %d on a new amount alone", v0, v1)
	}

	// W-VJ97 check 1: the dashboard allows slack release, though the weekly window is behind
	// its linear pace (the case that throttled before): not throttled, and it starts on its own
	d.set(slackBody(0.6, -0.006, true))
	th.waitStatus(id, StRunning, StHeld)
	// W-Q6TK checks 2, 4 and 6: the battery turns to 🔋, its tooltip still says how each window stands
	q = th.waitQuota(func(v QuotaView) bool { return !v.Throttled && v.Unavailable == "" })
	if !q.On || q.Title != "Nothing is held back (the usage dashboard allows slack release)\n5-hour session: -20.0% used, 40.0% expected pace\nWeekly: 40.6% used, 40.0% expected pace\nPause: off" {
		t.Errorf("after the dashboard allows slack release: %+v", q)
	}
	for _, p := range []string{"/", "/projects", "/digest", "/chat", "/items/" + id} {
		if g := iconShown(th.quotaPage(p)); g != "🔋" {
			t.Errorf("%s shows %q once nothing is held back, not 🔋", p, g)
		}
	}
	// turning the setting off hides the icon on the next poll
	if _, err := th.ChangeQuota("off", ""); err != nil {
		t.Fatal(err)
	}
	if q := th.versionQuota(); q.On || q.Throttled || q.Title != "" {
		t.Errorf("after the setting is turned off: %+v", q)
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
	d.set(slackBody(0.2, -0.4, false))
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

// W-VJ97 check 3: with the dashboard not running, or giving no verdict, items start as usual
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
	if !strings.Contains(v.Unavailable, "can't be reached") || v.Throttled || !v.On ||
		v.Title != "Nothing is held back: the usage dashboard at "+addr+" can't be reached, so new worker runs start as usual." {
		t.Errorf("unreachable: %+v", v)
	}
	id := th.addItem(makeProject(t, false))
	th.waitStatus(id, StHeld)
	for _, p := range []string{"/", "/projects", "/items/" + id} {
		page := th.quotaPage(p)
		if !strings.Contains(page, "the usage dashboard isn't available") || iconShown(page) != "🔋" {
			t.Errorf("%s doesn't say the dashboard isn't available, or doesn't show 🔋", p)
		}
	}
	if !strings.Contains(th.InboxText(), "the usage dashboard isn't available") {
		t.Errorf("inbox:\n%s", th.InboxText())
	}

	// a dashboard that gives no verdict holds nothing back either, a window behind pace or not
	d2 := newFakeDashboard(t)
	d2.set(noVerdict)
	if _, err := th.ChangeQuota("", d2.URL); err != nil {
		t.Fatal(err)
	}
	v = th.waitQuota(func(v QuotaView) bool {
		return strings.Contains(v.Unavailable, "doesn't say whether it allows slack release")
	})
	if v.Throttled || th.quotaHoldsNow() {
		t.Errorf("no verdict throttles: %+v", v)
	}
	if out, _ := th.ChangeSettings("", "", "", "", ""); !strings.Contains(out, "isn't available") {
		t.Errorf("settings text: %s", out)
	}
	// a dashboard that answers something else entirely
	d2.set("<html>not the dashboard</html>")
	th.waitQuota(func(v QuotaView) bool { return strings.Contains(v.Unavailable, "can't read") })
}

// W-VJ97 checks 1, 2, 3 and 5: the verdict is release_recommended, whatever the slack fractions.
func TestReadQuota(t *testing.T) {
	d := newFakeDashboard(t)
	c := &http.Client{Timeout: time.Second}
	// true with the weekly window behind its linear pace: not held
	d.set(`{"session":{"percent_used":10,"percent_expected":30,"slack_fraction":0.2},"weekly":{"percent_used":40.6,"percent_expected":40,"slack_fraction":-0.006},"release_recommended":true}`)
	if r := readQuota(c, d.URL+"/"); r.Unavailable != "" || r.Held {
		t.Errorf("true with a negative fraction: %+v", r)
	}
	// false with both windows ahead of their linear pace: held, and the windows explain it
	d.set(`{"session":null,"weekly":{"percent_used":null,"percent_expected":30,"slack_fraction":null},"paused":true,"release_recommended":false}`)
	r := readQuota(c, d.URL)
	if r.Unavailable != "" || !r.Held || !r.Paused || len(r.Windows) != 3 {
		t.Fatalf("false: %+v", r)
	}
	if got := r.Windows[0].String() + "; " + r.Windows[1].String(); got != "no 5-hour session window now; weekly not measured yet (30.0% expected by now)" {
		t.Errorf("the windows: %s", got)
	}
	// missing: no verdict, so nothing held
	d.set(`{"session":{"percent_used":60,"percent_expected":50,"slack_fraction":-0.1},"weekly":null}`)
	if r := readQuota(c, d.URL); r.Unavailable == "" || r.Held {
		t.Errorf("missing: %+v", r)
	}
	// null is missing too
	d.set(`{"session":null,"weekly":null,"release_recommended":null}`)
	if r := readQuota(c, d.URL); r.Unavailable == "" || r.Held {
		t.Errorf("null: %+v", r)
	}
	if _, err := normQuotaURL("ftp://x"); err == nil {
		t.Error("accepted ftp")
	}
}

// throttledHub is a limitHub (the scheduler called by hand, a run standing in for claude)
// whose quota throttle holds runs back: the dashboard doesn't allow slack release.
func throttledHub(t *testing.T) *Hub {
	h := limitHub(t, t.TempDir())
	h.mu.Lock()
	h.st.Settings.QuotaThrottle = true
	h.quota = quotaReading{At: time.Now(), Held: true}
	h.mu.Unlock()
	return h
}

// readyKinds puts one ready item of each kind in h: a fresh start, a code-review turn, a
// commit task, a commit turn and a resume with the owner's answer.
func readyKinds(h *Hub, root string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.st.Projects = append(h.st.Projects, &Project{ID: "P-1", Name: "notes", Path: root})
	add := func(it *Item) {
		it.Project, it.Title, it.Status = "P-1", "waiting", StReady
		h.st.Items = append(h.st.Items, it)
	}
	add(&Item{ID: "W-FRSH"})
	add(&Item{ID: "W-REVW", ReviewDue: true, Pending: ReviewTurn, Worker: "amber-heron"})
	add(&Item{ID: "W-CTSK", CommitTask: true})
	add(&Item{ID: "W-CDUE", CommitDue: true, Pending: "commit now", Worker: "amber-heron"})
	add(&Item{ID: "W-ANSW", AnswerDue: true, Pending: "The owner has answered.", Worker: "amber-heron"})
}

func itemStatus(h *Hub, id string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.st.item(id).Status
}

// W-NDNF checks 1 to 5: while the throttle holds, commit tasks, commit turns and resumes after
// the owner's answer start when a slot is free; fresh starts and code-review turns wait, say
// so, and are all the throttle's count holds.
func TestQuotaLetsCommitsAndAnswersThrough(t *testing.T) {
	h := throttledHub(t)
	h.cfg.MaxWorkers = 5
	readyKinds(h, t.TempDir())
	h.schedule()
	for id, want := range map[string]string{"W-FRSH": StReady, "W-REVW": StReady,
		"W-CTSK": StRunning, "W-CDUE": StRunning, "W-ANSW": StRunning} {
		if got := itemStatus(h, id); got != want {
			t.Errorf("%s is %s while throttled, want %s", id, got, want)
		}
	}
	for _, id := range []string{"W-FRSH", "W-REVW"} {
		show, err := h.ItemText(id)
		if err != nil || !strings.Contains(show, "Waiting to start: the usage dashboard doesn't allow slack release") {
			t.Errorf("%s doesn't say it waits for the quota pace:\n%s", id, show)
		}
	}
	if a := h.Activity(); a.Throttled != 2 || len(a.Soon) != 0 || a.Queued != 0 {
		t.Errorf("activity: throttled %d, soon %v, queued %d; want 2 throttled", a.Throttled, a.Soon, a.Queued)
	}
}

// What the throttle lets through still waits for a worker slot, and isn't counted as held back.
func TestQuotaPassingItemsWaitForASlot(t *testing.T) {
	h := throttledHub(t)
	h.cfg.MaxWorkers = 1
	root := t.TempDir()
	fill(h, root, 1, 0)
	h.mu.Lock()
	h.st.Items = append(h.st.Items,
		&Item{ID: "W-CTSK", Project: "P-1", Title: "commit", Status: StReady, CommitTask: true},
		&Item{ID: "W-FRSH", Project: "P-1", Title: "fresh", Status: StReady})
	h.mu.Unlock()
	h.schedule()
	if s := itemStatus(h, "W-CTSK"); s != StReady {
		t.Errorf("the commit task started with no slot free: %s", s)
	}
	if a := h.Activity(); a.Throttled != 1 || a.Queued != 1 {
		t.Errorf("activity: throttled %d, queued %d; want 1 and 1", a.Throttled, a.Queued)
	}
	if show, _ := h.ItemText("W-CTSK"); strings.Contains(show, "Waiting to start:") {
		t.Errorf("the commit task says it waits for the quota pace:\n%s", show)
	}
	// the slot frees: the commit task starts, the fresh start still waits
	h.mu.Lock()
	delete(h.procs, "run-0")
	h.mu.Unlock()
	h.schedule()
	if s, f := itemStatus(h, "W-CTSK"), itemStatus(h, "W-FRSH"); s != StRunning || f != StReady {
		t.Errorf("once a slot is free: commit task %s, fresh start %s", s, f)
	}
}

// Check 3: answering a parked worker's question marks its resume as one the throttle lets
// through.
func TestQuotaAnswerResumeMarked(t *testing.T) {
	h := throttledHub(t)
	h.mu.Lock()
	h.st.Projects = append(h.st.Projects, &Project{ID: "P-1", Name: "notes", Path: t.TempDir()})
	it := &Item{ID: "W-PARK", Project: "P-1", Title: "parked", Status: StParked, Worker: "amber-heron"}
	h.st.Items = append(h.st.Items, it)
	h.st.Questions = append(h.st.Questions, &Question{ID: "Q-1", Item: it.ID, Worker: "amber-heron",
		Text: "Which?", Answer: "This one.", IntentID: "I-TEST"})
	ok := h.queueResume(it)
	marked := it.AnswerDue
	h.mu.Unlock()
	if !ok || !marked {
		t.Fatalf("queueResume: %v, marked %v", ok, marked)
	}
	h.schedule()
	if s := itemStatus(h, "W-PARK"); s != StRunning {
		t.Errorf("the answered worker didn't resume while throttled: %s", s)
	}
}

// Check 6: with the throttle off, or the dashboard giving no verdict, every kind starts.
func TestQuotaOffOrUnavailableStartsAll(t *testing.T) {
	for name, set := range map[string]func(h *Hub){
		"off":         func(h *Hub) { h.st.Settings.QuotaThrottle = false },
		"unavailable": func(h *Hub) { h.quota.Unavailable = "no verdict" },
		"stale":       func(h *Hub) { h.quota.At = time.Now().Add(-time.Hour) },
		"release":     func(h *Hub) { h.quota.Held = false },
	} {
		t.Run(name, func(t *testing.T) {
			h := throttledHub(t)
			h.cfg.MaxWorkers = 5
			readyKinds(h, t.TempDir())
			h.mu.Lock()
			set(h)
			h.mu.Unlock()
			h.schedule()
			for _, id := range []string{"W-FRSH", "W-REVW", "W-CTSK", "W-CDUE", "W-ANSW"} {
				if s := itemStatus(h, id); s != StRunning {
					t.Errorf("%s is %s", id, s)
				}
			}
			if a := h.Activity(); a.Throttled != 0 {
				t.Errorf("throttled count %d", a.Throttled)
			}
		})
	}
}

// Q-3: the owner's reply to a held item gets through the throttle like an answer, for a worker
// that resumes and for one that starts afresh with the reply in its packet's history.
func TestQuotaReplyGoesThrough(t *testing.T) {
	h := throttledHub(t)
	h.mu.Lock()
	h.st.Projects = append(h.st.Projects, &Project{ID: "P-1", Name: "notes", Path: t.TempDir()}) // no intent-kit: kept in the hub
	h.st.Items = append(h.st.Items,
		&Item{ID: "W-HELD", Project: "P-1", Title: "held", Status: StHeld, HoldReason: "no report", Worker: "amber-heron"},
		&Item{ID: "W-NEW1", Project: "P-1", Title: "held before a run", Status: StHeld, HoldReason: "guard"})
	h.st.Workers = append(h.st.Workers, &Worker{Name: "amber-heron", Item: "W-HELD", SessionID: "s", State: WParked, Runs: 1})
	h.mu.Unlock()
	for _, id := range []string{"W-HELD", "W-NEW1"} {
		if _, err := h.Reply(id, "Go on."); err != nil {
			t.Fatal(err)
		}
	}
	if show, _ := h.ItemText("W-HELD"); strings.Contains(show, "Waiting to start:") {
		t.Errorf("the replied-to item says it waits for the quota pace:\n%s", show)
	}
	h.schedule()
	for _, id := range []string{"W-HELD", "W-NEW1"} {
		if s := itemStatus(h, id); s != StRunning {
			t.Errorf("%s didn't start after the owner's reply while throttled: %s", id, s)
		}
	}
}

// "Continue" with no new words from the owner waits for the throttle, even for an item whose
// answer was queued before it was held.
func TestQuotaContinueWaits(t *testing.T) {
	h := throttledHub(t)
	h.mu.Lock()
	h.st.Projects = append(h.st.Projects, &Project{ID: "P-1", Name: "notes", Path: t.TempDir()})
	h.st.Items = append(h.st.Items, &Item{ID: "W-HELD", Project: "P-1", Title: "held", Status: StHeld,
		HoldReason: "no report", Worker: "amber-heron", AnswerDue: true})
	h.st.Workers = append(h.st.Workers, &Worker{Name: "amber-heron", Item: "W-HELD", SessionID: "s", State: WParked, Runs: 1})
	h.mu.Unlock()
	if _, err := h.Continue("W-HELD"); err != nil {
		t.Fatal(err)
	}
	h.schedule()
	if s := itemStatus(h, "W-HELD"); s != StReady {
		t.Errorf("continue with no new words started while throttled: %s", s)
	}
	if a := h.Activity(); a.Throttled != 1 {
		t.Errorf("throttled count %d, want 1", a.Throttled)
	}
}

// W-Q6TK checks 2 to 5: the battery's tooltip gives the verdict, each window the dashboard
// reports (one it leaves out isn't listed) and its pause, and says so when it can't be reached.
func TestQuotaIconTitle(t *testing.T) {
	h := limitHub(t, t.TempDir())
	used := 12.5
	h.mu.Lock()
	defer h.mu.Unlock()
	if v := h.quotaView(); v.On || v.Title != "" {
		t.Errorf("off: %+v", v)
	}
	h.st.Settings.QuotaThrottle = true
	if v := h.quotaView(); !v.On || v.Throttled || !strings.Contains(v.Title, "asking the usage dashboard") {
		t.Errorf("not asked yet: %+v", v)
	}
	wins := []quotaWindow{{Window: "5-hour session", Absent: true}, {Window: "weekly", Used: &used, Expected: 30}}
	h.quota = quotaReading{At: time.Now(), Windows: wins}
	v := h.quotaView()
	if want := "Nothing is held back (the usage dashboard allows slack release)\nWeekly: 12.5% used, 30.0% expected pace\nPause: off"; v.Throttled || v.Title != want {
		t.Errorf("released:\n got %q\nwant %q", v.Title, want)
	}
	h.quota = quotaReading{At: time.Now(), Held: true, Paused: true, Windows: wins}
	v = h.quotaView()
	if !v.Throttled || strings.Contains(v.Title, "5-hour") || v.Reason != "the usage dashboard doesn't allow slack release (its pause is on): weekly 12.5% used, 30.0% expected by now" ||
		!strings.HasPrefix(v.Title, "New worker runs wait (the usage dashboard doesn't allow slack release)\nWeekly: 12.5% used, 30.0% expected pace\nPause: on\nThey start once") {
		t.Errorf("held: %+v", v)
	}
	if got := (quotaWindow{Window: "weekly", Expected: 30}).line(); got != "Weekly: not measured yet, 30.0% expected pace" {
		t.Errorf("not measured: %q", got)
	}
	h.quota = quotaReading{At: time.Now(), Unavailable: "the usage dashboard at http://x can't be reached"}
	if v := h.quotaView(); v.Throttled || !v.On || !strings.Contains(v.Title, "can't be reached") {
		t.Errorf("unreachable: %+v", v)
	}
}

// allowedBody is a /slack answer from a dashboard that gives the green zone's allowed pace and
// the time to slack release (the sample in W-XVV5).
const allowedBody = `{"now":"2026-11-28T12:00:00Z",` +
	`"session":{"percent_used":12,"percent_expected":46.2,"allowed_pace":60.04,"slack_fraction":0.4},` +
	`"weekly":{"percent_used":32,"percent_expected":28.01,"allowed_pace":41.01,"slack_fraction":-0.0399},` +
	`"fable_weekly":null,"paused":false,"release_recommended":false,` +
	`"time_to_slack_release":"01:04:30","time_to_slack_release_seconds":3870}`

// W-XVV5 checks 1, 2 and 4: from a dashboard that gives the allowed pace, each window's line shows
// its used share beside its allowed pace, labelled as allowed, with the linear pace after it; while
// throttled, the tooltip says how long until runs are released; the verdict is still
// release_recommended alone.
func TestQuotaAllowedPace(t *testing.T) {
	d := newFakeDashboard(t)
	d.set(allowedBody)
	th := newQuotaHub(t, "noreport")
	if _, err := th.ChangeQuota("on", d.URL); err != nil {
		t.Fatal(err)
	}
	v := th.waitQuota(func(v QuotaView) bool { return v.Throttled })
	want := "New worker runs wait (the usage dashboard doesn't allow slack release)\n" +
		"5-hour session: 12.0% used, 60.0% allowed (linear pace 46.2%)\n" +
		"Weekly: 32.0% used, 41.0% allowed (linear pace 28.0%)\n" +
		"Pause: off\n" +
		"Runs are released in about 1 h 5 min (the dashboard's time to slack release)\n" +
		"They start once"
	if !strings.HasPrefix(v.Title, want) {
		t.Errorf("tooltip:\n got %q\nwant prefix %q", v.Title, want)
	}
	if v.Reason != "the usage dashboard doesn't allow slack release: 5-hour session 12.0% used, 60.0% allowed by now; weekly 32.0% used, 41.0% allowed by now" {
		t.Errorf("reason: %q", v.Reason)
	}
	if g := iconShown(th.quotaPage("/")); g != "🪫" {
		t.Errorf("icon %q", g)
	}
	// both windows well inside their allowance, yet the dashboard says false: still held
	d.set(strings.Replace(allowedBody, `"percent_used":32`, `"percent_used":1`, 1))
	th.waitQuota(func(v QuotaView) bool { return strings.Contains(v.Title, "Weekly: 1.0% used") })
	if !th.quotaHoldsNow() {
		t.Error("not held though release_recommended is false")
	}
	// release_recommended true, a window over its allowance: not held, and no release time shown
	d.set(strings.Replace(strings.Replace(allowedBody, `"percent_used":32`, `"percent_used":90`, 1), `"release_recommended":false`, `"release_recommended":true`, 1))
	v = th.waitQuota(func(v QuotaView) bool { return !v.Throttled && v.Unavailable == "" })
	if want := "Nothing is held back (the usage dashboard allows slack release)\n5-hour session: 12.0% used, 60.0% allowed (linear pace 46.2%)\nWeekly: 90.0% used, 41.0% allowed (linear pace 28.0%)\nPause: off"; v.Title != want || th.quotaHoldsNow() {
		t.Errorf("released:\n got %q\nwant %q", v.Title, want)
	}
}

// W-XVV5 checks 2 and 3: reading both kinds of answer, and the time to slack release in either form.
func TestReadQuotaAllowedPace(t *testing.T) {
	d := newFakeDashboard(t)
	c := &http.Client{Timeout: time.Second}
	d.set(allowedBody)
	r := readQuota(c, d.URL)
	if r.Unavailable != "" || !r.Held || len(r.Windows) != 3 || r.ReleaseIn != 3870*time.Second {
		t.Fatalf("with allowed_pace: %+v", r)
	}
	if w := r.Windows[1]; w.Allowed == nil || *w.Allowed != 41.01 || w.Expected != 28.01 {
		t.Errorf("weekly: %+v", w)
	}
	// only the HH:MM:SS form
	d.set(strings.Replace(allowedBody, `,"time_to_slack_release_seconds":3870`, ``, 1))
	if r := readQuota(c, d.URL); r.ReleaseIn != time.Hour+4*time.Minute+30*time.Second {
		t.Errorf("HH:MM:SS only: %v", r.ReleaseIn)
	}
	// zero: nothing to say
	d.set(strings.Replace(allowedBody, `"time_to_slack_release_seconds":3870`, `"time_to_slack_release_seconds":0`, 1))
	if r := readQuota(c, d.URL); r.ReleaseIn != 0 {
		t.Errorf("zero: %v", r.ReleaseIn)
	}
	// an older dashboard: no allowed_pace, no release time; the expected pace stands in, labelled as expected
	d.set(slackBody(-0.125, 0.2, false))
	r = readQuota(c, d.URL)
	if r.Unavailable != "" || !r.Held || r.ReleaseIn != 0 || len(r.Windows) != 3 || r.Windows[0].Allowed != nil {
		t.Fatalf("older dashboard: %+v", r)
	}
	if got := r.Windows[1].line(); got != "Weekly: 20.0% used, 40.0% expected pace" {
		t.Errorf("older dashboard's line: %q", got)
	}
}

// W-XVV5 check 2: the release time counts down from the reading, is left out once passed or when
// not throttled, and reads in hours and minutes.
func TestQuotaReleaseLine(t *testing.T) {
	h := limitHub(t, t.TempDir())
	used, allowed := 50.0, 40.0
	wins := []quotaWindow{{Window: "weekly", Used: &used, Expected: 30, Allowed: &allowed}}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.st.Settings.QuotaThrottle = true
	h.quota = quotaReading{At: time.Now().Add(-10 * time.Second), Held: true, Windows: wins, ReleaseIn: 10*time.Minute + 10*time.Second}
	if v := h.quotaView(); !strings.Contains(v.Title, "\nRuns are released in about 10 min (the dashboard's time to slack release)\nThey start once") {
		t.Errorf("counting down: %q", v.Title)
	}
	h.quota.At = time.Now().Add(-20 * time.Minute)
	if v := h.quotaView(); strings.Contains(v.Title, "Runs are released") {
		t.Errorf("a time already passed is shown: %q", v.Title)
	}
	h.quota = quotaReading{At: time.Now(), Windows: wins, ReleaseIn: time.Hour}
	if v := h.quotaView(); strings.Contains(v.Title, "Runs are released") {
		t.Errorf("shown while not throttled: %q", v.Title)
	}
	for d, want := range map[time.Duration]string{30 * time.Second: "less than a minute", 61 * time.Second: "about 2 min",
		2 * time.Hour: "about 2 h", 2*time.Hour + 5*time.Minute: "about 2 h 5 min"} {
		if got := waitText(d); got != want {
			t.Errorf("waitText(%v) = %q, want %q", d, got, want)
		}
	}
}

// W-CTMX checks 1 to 4: the dashboard's fable_weekly window gets its own line in the tooltip,
// laid out like the other two: its used share beside its allowed pace, or the expected pace,
// labelled so, when the dashboard gives no allowed pace. A dashboard that doesn't report it at
// all (an older one) gets the other windows as before, with no error. The verdict is still
// release_recommended alone.
func TestQuotaFableWeekly(t *testing.T) {
	d := newFakeDashboard(t)
	fable := strings.Replace(allowedBody, `"fable_weekly":null`,
		`"fable_weekly":{"percent_used":70,"percent_expected":28.01,"allowed_pace":35.5,"slack_fraction":-0.42}`, 1)
	d.set(fable)
	th := newQuotaHub(t, "noreport")
	if _, err := th.ChangeQuota("on", d.URL); err != nil {
		t.Fatal(err)
	}
	v := th.waitQuota(func(v QuotaView) bool { return v.Throttled && strings.Contains(v.Title, "Fable weekly") })
	want := "New worker runs wait (the usage dashboard doesn't allow slack release)\n" +
		"5-hour session: 12.0% used, 60.0% allowed (linear pace 46.2%)\n" +
		"Weekly: 32.0% used, 41.0% allowed (linear pace 28.0%)\n" +
		"Fable weekly: 70.0% used, 35.5% allowed (linear pace 28.0%)\n" +
		"Pause: off\n"
	if !strings.HasPrefix(v.Title, want) {
		t.Errorf("tooltip:\n got %q\nwant prefix %q", v.Title, want)
	}
	if !strings.HasSuffix(v.Reason, "; Fable weekly 70.0% used, 35.5% allowed by now") {
		t.Errorf("reason: %q", v.Reason)
	}
	if g := iconShown(th.quotaPage("/")); g != "🪫" {
		t.Errorf("icon %q", g)
	}
	// over its allowance, yet the dashboard says true: not held (check 4)
	d.set(strings.Replace(fable, `"release_recommended":false`, `"release_recommended":true`, 1))
	v = th.waitQuota(func(v QuotaView) bool { return !v.Throttled && v.Unavailable == "" })
	if !strings.Contains(v.Title, "\nFable weekly: 70.0% used, 35.5% allowed (linear pace 28.0%)\nPause: off") || th.quotaHoldsNow() {
		t.Errorf("released: %q", v.Title)
	}

	c := &http.Client{Timeout: time.Second}
	// no allowed pace for fable_weekly: the expected pace, labelled as expected (check 2)
	d.set(strings.Replace(fable, `"allowed_pace":35.5,`, ``, 1))
	r := readQuota(c, d.URL)
	if r.Unavailable != "" || len(r.Windows) != 3 || r.Windows[2].Absent || r.Windows[2].Allowed != nil {
		t.Fatalf("no allowed pace: %+v", r)
	}
	if got := r.Windows[2].line(); got != "Fable weekly: 70.0% used, 28.0% expected pace" {
		t.Errorf("no allowed pace's line: %q", got)
	}
	// not reported at all, or null: the other windows as before, no error (check 3)
	for name, body := range map[string]string{
		"missing": strings.Replace(allowedBody, `"fable_weekly":null,`, ``, 1),
		"null":    allowedBody,
	} {
		d.set(body)
		r := readQuota(c, d.URL)
		if r.Unavailable != "" || !r.Held || len(r.Windows) != 3 || !r.Windows[2].Absent {
			t.Fatalf("%s: %+v", name, r)
		}
	}
	d.set(strings.Replace(allowedBody, `"fable_weekly":null,`, ``, 1))
	v = th.waitQuota(func(v QuotaView) bool { return v.Throttled && !strings.Contains(v.Title, "Fable") })
	if !strings.HasPrefix(v.Title, "New worker runs wait (the usage dashboard doesn't allow slack release)\n"+
		"5-hour session: 12.0% used, 60.0% allowed (linear pace 46.2%)\n"+
		"Weekly: 32.0% used, 41.0% allowed (linear pace 28.0%)\nPause: off\n") || strings.Contains(v.Reason, "Fable") {
		t.Errorf("without fable_weekly: %+v", v)
	}
}

// W-XFWE checks 1 to 4: the icon's background is green while every window is more than its margin
// below its pace, yellow (Low) when one is within it (2 points for weekly and Fable weekly, 8 for
// the session), and red while throttled; the icon and its tooltip don't change with it.
func TestQuotaNearlyDepleted(t *testing.T) {
	h := limitHub(t, t.TempDir())
	h.mu.Lock()
	defer h.mu.Unlock()
	h.st.Settings.QuotaThrottle = true
	f := func(x float64) *float64 { return &x }
	win := func(name string, used float64, allowed *float64) quotaWindow {
		return quotaWindow{Window: name, Used: f(used), Expected: 30, Allowed: allowed}
	}
	view := func(held bool, wins ...quotaWindow) QuotaView {
		h.quota = quotaReading{At: time.Now(), Held: held, Windows: wins}
		return h.quotaView()
	}
	green := []quotaWindow{win("5-hour session", 41, f(50)), win("weekly", 47, f(50)), win("Fable weekly", 47, f(50))}
	base := view(false, green...)
	if base.Low || base.Throttled {
		t.Errorf("green: %+v", base)
	}
	for _, c := range []struct {
		name string
		wins []quotaWindow
	}{
		{"weekly 48 of 50", []quotaWindow{green[0], win("weekly", 48, f(50)), green[2]}},
		{"fable 48 of 50", []quotaWindow{green[0], green[1], win("Fable weekly", 48, f(50))}},
		{"session 42 of 50", []quotaWindow{win("5-hour session", 42, f(50)), green[1], green[2]}},
		{"weekly over pace", []quotaWindow{green[0], win("weekly", 55, f(50)), green[2]}},
		{"expected pace without allowed", []quotaWindow{green[0], win("weekly", 28.5, nil), green[2]}},
		{"tenths", []quotaWindow{green[0], win("weekly", 48.1, f(50.1)), green[2]}},
	} {
		v := view(false, c.wins...)
		if !v.Low || v.Throttled {
			t.Errorf("%s: not yellow: %+v", c.name, v)
		}
		if held := view(true, c.wins...); held.Low || !held.Throttled {
			t.Errorf("%s, throttled: %+v", c.name, held)
		}
	}
	// Absent or unmeasured windows, and the dashboard unavailable, don't warn.
	if v := view(false, quotaWindow{Window: "weekly", Absent: true}, quotaWindow{Window: "5-hour session", Expected: 90}); v.Low {
		t.Errorf("absent/unmeasured: %+v", v)
	}
	h.quota = quotaReading{At: time.Now(), Unavailable: "x", Windows: []quotaWindow{win("weekly", 49, f(50))}}
	if v := h.quotaView(); v.Low {
		t.Errorf("unavailable: %+v", v)
	}
	// The tooltip is the same whether or not the warning shows.
	a := view(false, win("weekly", 47, f(50)))
	b := view(false, win("weekly", 48, f(50)))
	if a.Low || !b.Low || strings.Replace(a.Title, "47.0", "48.0", 1) != b.Title {
		t.Errorf("tooltips differ beyond the figure:\n%q\n%q", a.Title, b.Title)
	}
}

// W-XFWE check 5: the warning follows the dashboard's readings as they arrive, in the header state
// the event stream sends every page, and the page renders the matching background.
func TestQuotaNearlyDepletedLive(t *testing.T) {
	d := newFakeDashboard(t)
	release := strings.Replace(allowedBody, `"release_recommended":false`, `"release_recommended":true`, 1)
	d.set(strings.Replace(release, `"percent_used":32`, `"percent_used":20`, 1)) // weekly 20 of 41.01: green
	th := newQuotaHub(t, "noreport")
	if _, err := th.ChangeQuota("on", d.URL); err != nil {
		t.Fatal(err)
	}
	header := func() QuotaView {
		_, hdr := th.headerState()
		return hdr["quota"].(QuotaView)
	}
	iconTag := func() string {
		page := th.quotaPage("/")
		i := strings.Index(page, `<a class="quota`)
		if i < 0 {
			t.Fatal("no quota icon on the page")
		}
		return page[i : i+strings.Index(page[i:], ">")]
	}
	th.waitQuota(func(v QuotaView) bool { return v.On && v.Unavailable == "" && v.Title != "" && !v.Throttled })
	if v := header(); v.Low || !strings.HasPrefix(iconTag(), `<a class="quota"`) {
		t.Errorf("green: %+v %s", v, iconTag())
	}
	d.set(strings.Replace(release, `"percent_used":32`, `"percent_used":39.5`, 1)) // 1.51 below 41.01: yellow
	th.waitQuota(func(v QuotaView) bool { return v.Low })
	if v := header(); !v.Low || v.Throttled || !strings.HasPrefix(iconTag(), `<a class="quota low"`) || iconShown(th.quotaPage("/")) != "🔋" {
		t.Errorf("yellow: %+v %s", v, iconTag())
	}
	d.set(strings.Replace(allowedBody, `"percent_used":32`, `"percent_used":39.5`, 1)) // throttled: red
	th.waitQuota(func(v QuotaView) bool { return v.Throttled })
	if v := header(); v.Low || !strings.HasPrefix(iconTag(), `<a class="quota held"`) || iconShown(th.quotaPage("/")) != "🪫" {
		t.Errorf("red: %+v %s", v, iconTag())
	}
}
