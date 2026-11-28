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

// The quota-pace throttle (R-S53C; I-FH1N, I-4NF9, I-BR2R): an optional setting that holds back
// new worker runs while the subscription's quota is being used ahead of a steady pace, so the
// owner using the same subscription isn't starved. The pace comes from the owner's usage
// dashboard (cc_usage_dashboard), whose GET /slack reports, for the 5-hour session window and
// the weekly window, a slack_fraction: negative means quota is being used ahead of pace (its
// docs/slack-indicator.md). Runs already going are never stopped, the steward's turns are never
// held back, and if the dashboard can't be reached, or reports no measurement, nothing is held.

// DefaultQuotaURL is the dashboard's address when the owner hasn't set one.
const DefaultQuotaURL = "http://127.0.0.1:27899"

// quotaPoll is how often the hub asks the dashboard, unless Config.QuotaPoll says otherwise.
const quotaPoll = 20 * time.Second

// slackResponse is the part of the dashboard's GET /slack answer the hub reads. A window is
// null when it doesn't exist (between sessions); its slack_fraction is null when no in-window
// measurement has arrived.
type slackResponse struct {
	Session *slackWindow `json:"session"`
	Weekly  *slackWindow `json:"weekly"`
}

type slackWindow struct {
	PercentUsed     *float64 `json:"percent_used"`
	PercentExpected float64  `json:"percent_expected"`
	SlackFraction   *float64 `json:"slack_fraction"`
}

// quotaAhead is one window whose quota is being used ahead of pace.
type quotaAhead struct {
	Window   string  // "5-hour session" or "weekly"
	Points   float64 // how far ahead, in percent of the window's quota
	Used     float64 // percent of the quota used
	Expected float64 // percent a steady pace would have used by now
}

// quotaReading is the dashboard's last answer, kept in memory only.
type quotaReading struct {
	At          time.Time    // when it was read; zero before the first reading
	Unavailable string       // why the dashboard gives nothing to go on; empty when it does
	Ahead       []quotaAhead // the windows ahead of pace
}

// QuotaView is the throttle's state for the UI: the header's icon and the notes on the pages.
type QuotaView struct {
	On          bool   `json:"on"`          // the setting is on
	Throttled   bool   `json:"throttled"`   // new worker runs are held back now
	Title       string `json:"title"`       // the icon's tooltip: which window is ahead, by how much
	Reason      string `json:"reason"`      // a short reason for an item that waits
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
	return h.st.Settings.QuotaThrottle && h.quotaFresh(time.Now()) && h.quota.Unavailable == "" && len(h.quota.Ahead) > 0
}

// quotaView is the throttle's state for the UI. Callers hold h.mu.
func (h *Hub) quotaView() QuotaView {
	v := QuotaView{On: h.st.Settings.QuotaThrottle}
	if !v.On {
		return v
	}
	switch {
	case h.quota.At.IsZero():
		// not asked yet: the first answer comes within seconds of the setting going on
	case !h.quotaFresh(time.Now()):
		v.Unavailable = "the hub hasn't had an answer from the usage dashboard lately"
	case h.quota.Unavailable != "":
		v.Unavailable = h.quota.Unavailable
	case len(h.quota.Ahead) > 0:
		v.Throttled = true
		var parts []string
		for _, a := range h.quota.Ahead {
			parts = append(parts, fmt.Sprintf("the %s window is %.1f%% of its quota ahead of pace (%.1f%% used, %.1f%% expected by now)",
				a.Window, a.Points, a.Used, a.Expected))
		}
		v.Title = "Quota use is ahead of pace: " + strings.Join(parts, "; ") +
			". New worker runs wait until neither window is ahead; runs already going carry on, and the steward isn't held back."
		// The reason names the windows only: the amounts move on every reading, and the pages
		// refresh when the reason changes, so they live in the header's tooltip, which the
		// pages' poll keeps current without a refresh.
		var names []string
		for _, a := range h.quota.Ahead {
			names = append(names, a.Window)
		}
		v.Reason = "quota use is ahead of pace in the " + strings.Join(names, " and the ") + " window"
	}
	return v
}

// quotaWaitText is what an item that would start now, but waits for the pace, shows; empty when
// it doesn't wait for it. Callers hold h.mu.
func (h *Hub) quotaWaitText(it *Item) string {
	if it.Status != StReady || !h.quotaHolds() {
		return ""
	}
	return h.quotaView().Reason
}

// quotaPoller asks the dashboard while the setting is on, and wakes the scheduler when the
// pace stops holding runs back.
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
		// header's icon follows the poll of /ui/version on its own.
		if before.Throttled != after.Throttled || before.Unavailable != after.Unavailable || before.Reason != after.Reason {
			h.version++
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

// readQuota asks the dashboard at addr for its pace.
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
	measured := false
	for _, w := range []struct {
		name string
		win  *slackWindow
	}{{"5-hour session", s.Session}, {"weekly", s.Weekly}} {
		if w.win == nil || w.win.SlackFraction == nil {
			continue
		}
		measured = true
		if f := *w.win.SlackFraction; f < 0 {
			a := quotaAhead{Window: w.name, Points: -f * 100, Expected: w.win.PercentExpected}
			if w.win.PercentUsed != nil {
				a.Used = *w.win.PercentUsed
			}
			r.Ahead = append(r.Ahead, a)
		}
	}
	if !measured {
		r.Unavailable = "the usage dashboard at " + addr + " reports no measurement of either window"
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
