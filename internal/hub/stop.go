package hub

import (
	"fmt"
	"strings"
)

// The stop toggle (R-99RZ, I-07X2, I-GS0B): the owner winds the hub down without aborting any
// run, for instance to restart it. While it is on, no new Claude run starts for any project
// except the stewards' turns: no worker run, review turn, audit, commit turn, commit task, or
// resume after the owner's answer or reply. Runs already going are left to finish; nothing is
// killed. Ready items wait, saying the hub is stopped, and start as usual once it is turned off.
// The setting is kept with the hub's settings, so a hub stopped when it ended comes back stopped.

// stopWaitReason is why a ready item waits while the hub is stopped.
const stopWaitReason = "the hub is stopped"

// stopWaitNote follows it: when the item starts.
const stopWaitNote = "It starts on its own once you turn the stop off (🛑 at the top right of the page, or imgr stop-runs off)."

// stopped says whether the stop toggle is on. Callers hold h.mu.
func (h *Hub) stopped() bool { return h.st.Settings.Stopped }

// stopWaits says whether a ready item waits because the hub is stopped. Callers hold h.mu.
func (h *Hub) stopWaits(it *Item) bool { return it.Status == StReady && h.stopped() }

// stopWaitText is what an item that would start now, but waits for the stop to be turned off,
// shows; empty when it doesn't wait for it. Callers hold h.mu.
func (h *Hub) stopWaitText(it *Item) string {
	if !h.stopWaits(it) {
		return ""
	}
	return stopWaitReason
}

// StopView is the toggle's state for the header.
type StopView struct {
	On      bool   `json:"on"`
	Running int    `json:"running"` // runs still going (workers', audits' and stewards')
	Waiting int    `json:"waiting"` // ready items and queued audits held back by the stop
	Title   string `json:"title"`   // the tooltip: what clicking does, and while on, what is still going
	Next    string `json:"next"`    // what clicking sends: "on" or "off"
}

// stopView is the toggle's state. Callers hold h.mu.
func (h *Hub) stopView() StopView {
	v := StopView{On: h.stopped(), Running: len(h.procs)}
	if !v.On {
		v.Next = "on"
		v.Title = "Stop starting new runs; runs going now finish."
		return v
	}
	v.Next = "off"
	v.Waiting = h.stopWaitingCount()
	v.Title = "Stop holding runs back; waiting runs start again. The hub is stopped: " + h.stopStateLine(v) + " The steward's turns still start."
	return v
}

// stopWaitingCount counts what the stop holds back: ready items and queued global audits.
// Callers hold h.mu.
func (h *Hub) stopWaitingCount() int {
	n := 0
	for _, it := range h.st.Items {
		if h.stopWaits(it) {
			n++
		}
	}
	for _, a := range h.st.Audits {
		if a.Item == "" && a.State == AuQueued {
			n++
		}
	}
	return n
}

// stopStateLine says, while the hub is stopped, what is still going and what waits.
func (h *Hub) stopStateLine(v StopView) string {
	var s string
	switch v.Running {
	case 0:
		s = "No run is going, so the hub is safe to restart."
	case 1:
		s = "1 run is still going and is left to finish."
	default:
		s = fmt.Sprintf("%d runs are still going and are left to finish.", v.Running)
	}
	switch v.Waiting {
	case 0:
	case 1:
		s += " 1 waits to start."
	default:
		s += fmt.Sprintf(" %d wait to start.", v.Waiting)
	}
	return s
}

// SetStopped is the stop toggle, from the header or `imgr stop-runs`: sw is on, off, or empty
// to only show how it stands.
func (h *Hub) SetStopped(sw string) (string, error) {
	sw = strings.ToLower(strings.TrimSpace(sw))
	if sw != "" && sw != "on" && sw != "off" {
		return "", refuse(400, "the stop is on or off, not %q", sw)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	head := "The stop is "
	if sw != "" && h.stopped() != (sw == "on") {
		h.st.Settings.Stopped = sw == "on"
		h.st.log("", "the owner turned the stop "+sw)
		h.changed() // saved with the settings, so it survives a restart
		h.poke()    // turning it off starts what waits, without waiting for the next tick
		head = "The stop is now "
	}
	return head + h.stopStateText(), nil
}

// stopStateText says how the stop stands, for `imgr stop-runs` and the settings. Callers hold h.mu.
func (h *Hub) stopStateText() string {
	v := h.stopView()
	if !v.On {
		return "off: new runs start as usual."
	}
	return "on: no new run starts but the steward's turns; runs already going are left to finish. " +
		h.stopStateLine(v) + " Turn it off with: imgr stop-runs off"
}
