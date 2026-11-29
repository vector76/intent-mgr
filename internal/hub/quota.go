package hub

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// The quota-pace throttle (R-S53C; I-FH1N, I-4NF9, I-BR2R, I-EHCG, I-QGG7): an optional
// setting that holds back new worker runs while the owner's usage dashboard (cc_usage_dashboard)
// doesn't allow slack release, so the owner using the same subscription isn't starved. The
// verdict is the dashboard's own: its GET /slack answers release_recommended, which applies its
// configured activation profiles for the 5-hour session and weekly windows and its
// deadlock-breakers when a window is absent (its docs/slack-indicator.md, "Server-side gates").
// True means nothing is held back, false means new runs wait. The windows' percent used and
// percent expected, the green zone's allowed pace and the time to slack release are read only
// to explain the verdict. Runs already going are never stopped, the steward's turns are never
// held back, and if the dashboard can't be reached, or gives no verdict, nothing is held.

// DefaultQuotaURL is the dashboard's address when the owner hasn't set one.
const DefaultQuotaURL = "http://127.0.0.1:27812"

// quotaPoll is how often the hub asks the dashboard, unless Config.QuotaPoll says otherwise.
const quotaPoll = 20 * time.Second

// slackResponse is the part of the dashboard's GET /slack answer the hub reads. A window is
// null when it doesn't exist (between sessions); its percent_used is null when no in-window
// measurement has arrived. release_recommended is the verdict. An older dashboard sends no
// allowed_pace and no time to slack release; the hub then shows the expected pace instead.
type slackResponse struct {
	Session            *slackWindow `json:"session"`
	Weekly             *slackWindow `json:"weekly"`
	FableWeekly        *slackWindow `json:"fable_weekly"` // absent from an older dashboard: then not listed
	Paused             bool         `json:"paused"`
	ReleaseRecommended *bool        `json:"release_recommended"`
	ReleaseIn          string       `json:"time_to_slack_release"`         // "HH:MM:SS"
	ReleaseInSeconds   *float64     `json:"time_to_slack_release_seconds"` // the same, in seconds
}

type slackWindow struct {
	PercentUsed     *float64 `json:"percent_used"`
	PercentExpected float64  `json:"percent_expected"`
	AllowedPace     *float64 `json:"allowed_pace"` // the green zone's allowance by now (R-S53C, I-3MAM)
}

// releaseIn is how long until the dashboard expects to allow slack release; zero when it
// doesn't say, or says zero.
func (s slackResponse) releaseIn() time.Duration {
	if s.ReleaseInSeconds != nil {
		if *s.ReleaseInSeconds > 0 {
			return time.Duration(*s.ReleaseInSeconds * float64(time.Second))
		}
		return 0
	}
	var h, m, sec int
	if n, _ := fmt.Sscanf(s.ReleaseIn, "%d:%d:%d", &h, &m, &sec); n == 3 && h >= 0 && m >= 0 && sec >= 0 {
		return time.Duration(h)*time.Hour + time.Duration(m)*time.Minute + time.Duration(sec)*time.Second
	}
	return 0
}

// quotaWindow is how one window stands, to explain the dashboard's verdict.
type quotaWindow struct {
	Window   string   // "5-hour session", "weekly" or "Fable weekly"
	Absent   bool     // the dashboard has no such window now (between sessions)
	Used     *float64 // percent of the quota used; nil before any in-window measurement
	Expected float64  // percent a steady pace would have used by now
	Allowed  *float64 // percent the dashboard's green zone allows by now; nil from an older dashboard
}

// pace is the pace shown beside the window's used share: the green zone's allowed pace, or,
// from a dashboard that doesn't give it, the expected pace, labelled as such (R-S53C, I-3MAM).
func (w quotaWindow) pace() string {
	if w.Allowed != nil {
		return fmt.Sprintf("%.1f%% allowed", *w.Allowed)
	}
	return fmt.Sprintf("%.1f%% expected", w.Expected)
}

// paceValue is the figure pace shows: the allowed pace, or the expected pace without one.
func (w quotaWindow) paceValue() float64 {
	if w.Allowed != nil {
		return *w.Allowed
	}
	return w.Expected
}

// lowMargin is how close, in percentage points, a window's used share may come to its pace
// before the icon warns that the quota is nearly depleted (R-S53C, I-MZGP): 8 for the 5-hour
// session, 2 for weekly and Fable weekly.
func (w quotaWindow) lowMargin() float64 {
	if strings.Contains(w.Window, "session") {
		return 8
	}
	return 2
}

// nearlyDepleted says whether the window's pace minus its used share is at most its margin. A
// window the dashboard doesn't report, or hasn't measured yet, isn't.
func (w quotaWindow) nearlyDepleted() bool {
	if w.Absent || w.Used == nil {
		return false
	}
	return w.paceValue()-*w.Used <= w.lowMargin()+1e-9 // the tolerance keeps 50.1 - 48.1 at 2
}

func (w quotaWindow) String() string {
	switch {
	case w.Absent:
		return "no " + w.Window + " window now"
	case w.Used == nil:
		return fmt.Sprintf("%s not measured yet (%s by now)", w.Window, w.pace())
	}
	return fmt.Sprintf("%s %.1f%% used, %s by now", w.Window, *w.Used, w.pace())
}

// line is the window's line in the icon's tooltip: its name, then its used share and its allowed
// pace side by side, the linear expected pace after it in brackets (R-S53C, I-G4X0, I-3MAM). From
// a dashboard that gives no allowed pace, the expected pace takes its place, labelled as expected.
func (w quotaWindow) line() string {
	name := strings.ToUpper(w.Window[:1]) + w.Window[1:]
	pace := w.pace() + " pace"
	if w.Allowed != nil {
		pace = fmt.Sprintf("%s (linear pace %.1f%%)", w.pace(), w.Expected)
	}
	if w.Used == nil {
		return fmt.Sprintf("%s: not measured yet, %s", name, pace)
	}
	return fmt.Sprintf("%s: %.1f%% used, %s", name, *w.Used, pace)
}

// waitText says how long a wait is, to the minute: "about 1 h 5 min", "about 12 min",
// "less than a minute".
func waitText(d time.Duration) string {
	m := int((d + time.Minute - 1) / time.Minute) // rounded up: a run isn't promised early
	switch {
	case d < time.Minute:
		return "less than a minute"
	case m < 60:
		return fmt.Sprintf("about %d min", m)
	case m%60 == 0:
		return fmt.Sprintf("about %d h", m/60)
	}
	return fmt.Sprintf("about %d h %d min", m/60, m%60)
}

// quotaReading is the dashboard's last answer, kept in memory only.
type quotaReading struct {
	At          time.Time     // when it was read; zero before the first reading
	Unavailable string        // why the dashboard gives no verdict to go on; empty when it does
	Held        bool          // the dashboard doesn't allow slack release: new runs wait
	Paused      bool          // the dashboard's own pause is on
	Windows     []quotaWindow // the session, weekly and Fable weekly windows, to explain the verdict
	ReleaseIn   time.Duration // how long, from At, until the dashboard expects slack release; zero when it doesn't say
}

// QuotaView is the throttle's state for the UI: the header's icon and the notes on the pages.
// While the setting is on, the header shows 🪫 while new runs are held back and 🔋 while they
// aren't, the dashboard unavailable included; with it off, no icon shows (R-S53C, I-8P4A). Its
// background is red while throttled, yellow while not throttled but some window is nearly
// depleted (Low), and green otherwise (I-MZGP); the icon and its tooltip don't change with it.
type QuotaView struct {
	On          bool   `json:"on"`          // the setting is on: the icon shows
	Throttled   bool   `json:"throttled"`   // new worker runs are held back now: 🪫, not 🔋
	Low         bool   `json:"low"`         // not throttled, but some window is nearly depleted: the icon's background is yellow
	Title       string `json:"title"`       // the icon's tooltip: the verdict, how each window stands, the dashboard's pause
	Reason      string `json:"reason"`      // the reason an item that waits gives
	Unavailable string `json:"unavailable"` // the dashboard isn't available: why (only while the setting is on)
}

// quotaURL is the dashboard's address in force. Callers hold h.mu.
func (h *Hub) quotaURL() string {
	if h.st.Settings.QuotaURL != "" {
		return h.st.Settings.QuotaURL
	}
	return DefaultQuotaURL
}

// quotaFresh says whether the last reading is recent enough to act on: a reading the poller
// hasn't renewed (it stopped, or the setting was just turned on) holds nothing back.
func (h *Hub) quotaFresh(at time.Time) bool {
	if h.quota.At.IsZero() {
		return false
	}
	return at.Sub(h.quota.At) < 3*h.quotaEvery()+10*time.Second
}

func (h *Hub) quotaEvery() time.Duration {
	if h.cfg.QuotaPoll > 0 {
		return h.cfg.QuotaPoll
	}
	return quotaPoll
}

// quotaHolds says whether new worker runs wait now. Callers hold h.mu.
func (h *Hub) quotaHolds() bool {
	return h.st.Settings.QuotaThrottle && h.quotaFresh(time.Now()) && h.quota.Unavailable == "" && h.quota.Held
}

// quotaWaitNote follows an item's wait reason: when it starts.
const quotaWaitNote = "It starts on its own once the usage dashboard allows slack release."

// quotaView is the throttle's state for the UI. Callers hold h.mu.
func (h *Hub) quotaView() QuotaView {
	v := QuotaView{On: h.st.Settings.QuotaThrottle}
	if !v.On {
		return v
	}
	const free = "Nothing is held back: "
	switch {
	case h.quota.At.IsZero():
		// not asked yet: the first answer comes within seconds of the setting going on
		v.Title = free + "the hub is asking the usage dashboard at " + h.quotaURL() + " whether it allows slack release."
		return v
	case !h.quotaFresh(time.Now()):
		v.Unavailable = "the hub hasn't had an answer from the usage dashboard lately"
	case h.quota.Unavailable != "":
		v.Unavailable = h.quota.Unavailable
	}
	if v.Unavailable != "" {
		v.Title = free + v.Unavailable + ", so new worker runs start as usual."
		return v
	}
	// The windows the dashboard reports, to explain the verdict; one it leaves out isn't listed.
	// The reason an item that waits gives is one sentence; the tooltip is in lines, the verdict
	// first, then one line per window with its used share and its allowed pace, then the pause (I-G4X0, I-3MAM).
	var parts, lines []string
	for _, w := range h.quota.Windows {
		if !w.Absent {
			parts = append(parts, w.String())
			lines = append(lines, w.line())
		}
	}
	pause := "Pause: off"
	if h.quota.Paused {
		pause = "Pause: on"
	}
	tip := func(verdict string, after ...string) string {
		all := append(append(append([]string{verdict}, lines...), pause), after...)
		return strings.Join(all, "\n")
	}
	if !h.quota.Held {
		v.Title = tip("Nothing is held back (the usage dashboard allows slack release)")
		for _, w := range h.quota.Windows {
			v.Low = v.Low || w.nearlyDepleted()
		}
		return v
	}
	v.Throttled = true
	v.Reason = "the usage dashboard doesn't allow slack release"
	if h.quota.Paused {
		v.Reason += " (its pause is on)"
	}
	if len(parts) > 0 {
		v.Reason += ": " + strings.Join(parts, "; ")
	}
	var release []string
	if h.quota.ReleaseIn > 0 {
		if left := h.quota.ReleaseIn - time.Since(h.quota.At); left > 0 {
			release = append(release, "Runs are released in "+waitText(left)+" (the dashboard's time to slack release)")
		}
	}
	v.Title = tip("New worker runs wait (the usage dashboard doesn't allow slack release)", append(release,
		"They start once the dashboard allows slack release; runs already going carry on, and commits, resumes after your answers or replies, and the steward aren't held back.")...)
	return v
}

// quotaPasses says whether an item's next run starts even while the throttle holds runs back
// (R-S53C, I-7EDS, I-YF83): a commit task, an item's commit turn, and a worker's resume with the
// owner's answer to its question or reply to its held item. A fresh start and a code-review turn wait.
func quotaPasses(it *Item) bool {
	return it.isCommitTask() || it.CommitDue || it.AnswerDue
}

// quotaWaits says whether a ready item waits for the dashboard now. Callers hold h.mu.
func (h *Hub) quotaWaits(it *Item) bool {
	// While the hub is stopped, that is the reason it waits (stop.go), not the dashboard.
	return it.Status == StReady && !quotaPasses(it) && !h.stopped() && h.quotaHolds()
}

// quotaWaitText is what an item that would start now, but waits for the dashboard, shows; empty
// when it doesn't wait for it. Callers hold h.mu.
func (h *Hub) quotaWaitText(it *Item) string {
	if !h.quotaWaits(it) {
		return ""
	}
	return h.quotaView().Reason
}

// quotaPoller asks the dashboard while the setting is on, and wakes the scheduler when the
// dashboard stops holding runs back.
func (h *Hub) quotaPoller() {
	defer h.wg.Done()
	client := &http.Client{Timeout: 5 * time.Second}
	for {
		h.mu.Lock()
		on, addr := h.st.Settings.QuotaThrottle, h.quotaURL()
		h.mu.Unlock()
		var r quotaReading
		if on {
			r = readQuota(client, addr)
		}
		h.mu.Lock()
		before, wasHeld := h.quotaView(), h.quotaHolds()
		if on && h.st.Settings.QuotaThrottle && h.quotaURL() == addr {
			h.quota = r
		} else if !h.st.Settings.QuotaThrottle {
			h.quota = quotaReading{}
		}
		after := h.quotaView()
		// The pages' main part shows which items wait and whether the dashboard is there; the
		// header's icon (🪫 or 🔋) follows the event stream on its own (events.go: each stream
		// checks the header's state every few seconds and sends an event when it differs). The
		// windows' amounts in the reason move on nearly every reading, so they alone don't
		// refresh the pages: the tooltip, which those events keep current, follows them, and a
		// page shows them as of its last refresh.
		if before.Throttled != after.Throttled || before.Unavailable != after.Unavailable {
			h.version++
			h.events.notify()
		}
		if wasHeld && !h.quotaHolds() {
			h.poke()
		}
		h.mu.Unlock()
		select {
		case <-h.quit:
			return
		case <-h.quotaWake:
		case <-time.After(h.quotaEvery()):
		}
	}
}

// readQuota asks the dashboard at addr for its slack-release verdict.
func readQuota(client *http.Client, addr string) quotaReading {
	r := quotaReading{At: time.Now()}
	resp, err := client.Get(strings.TrimRight(addr, "/") + "/slack")
	if err != nil {
		r.Unavailable = "the usage dashboard at " + addr + " can't be reached"
		return r
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || resp.StatusCode != http.StatusOK {
		r.Unavailable = fmt.Sprintf("the usage dashboard at %s answered %s", addr, resp.Status)
		return r
	}
	var s slackResponse
	if err := json.Unmarshal(body, &s); err != nil {
		r.Unavailable = "the usage dashboard at " + addr + " sent an answer the hub can't read"
		return r
	}
	if s.ReleaseRecommended == nil {
		r.Unavailable = "the usage dashboard at " + addr + " doesn't say whether it allows slack release"
		return r
	}
	r.Held, r.Paused, r.ReleaseIn = !*s.ReleaseRecommended, s.Paused, s.releaseIn()
	for _, w := range []struct {
		name string
		win  *slackWindow
	}{{"5-hour session", s.Session}, {"weekly", s.Weekly}, {"Fable weekly", s.FableWeekly}} {
		qw := quotaWindow{Window: w.name, Absent: w.win == nil}
		if w.win != nil {
			qw.Used, qw.Expected, qw.Allowed = w.win.PercentUsed, w.win.PercentExpected, w.win.AllowedPace
		}
		r.Windows = append(r.Windows, qw)
	}
	return r
}

// normQuotaURL checks a dashboard address the owner gave, and puts it in the form kept: no
// trailing slash, and no /slack, which the hub adds.
func normQuotaURL(s string) (string, error) {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	s = strings.TrimRight(strings.TrimSuffix(s, "/slack"), "/")
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return "", refuse(400, "the dashboard's address is a web address like %s, not %q", DefaultQuotaURL, s)
	}
	return s, nil
}

// ChangeQuota is the quota-pace throttle's part of the settings: sw is on, off or empty (left
// as it is), addr the dashboard's address (empty: left as it is; "default": back to the default).
func (h *Hub) ChangeQuota(sw, addr string) (string, error) {
	sw, addr = strings.ToLower(strings.TrimSpace(sw)), strings.TrimSpace(addr)
	if sw != "" && sw != "on" && sw != "off" {
		return "", refuse(400, "the quota-pace throttle is on or off, not %q", sw)
	}
	norm := ""
	if addr != "" && addr != "default" {
		var err error
		if norm, err = normQuotaURL(addr); err != nil {
			return "", err
		}
		if norm == DefaultQuotaURL {
			norm = ""
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	changed := false
	if sw != "" && h.st.Settings.QuotaThrottle != (sw == "on") {
		h.st.Settings.QuotaThrottle, changed = sw == "on", true
		h.st.log("", "the owner turned the quota-pace throttle "+sw)
	}
	if addr != "" && h.st.Settings.QuotaURL != norm {
		h.st.Settings.QuotaURL, changed = norm, true
	}
	if changed {
		h.quota = quotaReading{} // the old reading was of another setting
		h.changed()
		select {
		case h.quotaWake <- struct{}{}:
		default:
		}
		h.poke()
	}
	head := "Settings:"
	if changed {
		head = "Settings changed:"
	}
	return head + "\n  " + h.quotaStateText(), nil
}

// quotaStateText says how the throttle stands, for the settings text. Callers hold h.mu.
func (h *Hub) quotaStateText() string {
	if !h.st.Settings.QuotaThrottle {
		return "quota-pace throttle: off (usage dashboard at " + h.quotaURL() + ")."
	}
	s := "quota-pace throttle: on, from the usage dashboard at " + h.quotaURL() + "."
	switch v := h.quotaView(); {
	case v.Throttled:
		s += " New worker runs wait: " + v.Reason + "."
	case v.Unavailable != "":
		s += " The dashboard isn't available (" + v.Unavailable + "), so nothing is held back."
	}
	return s
}
