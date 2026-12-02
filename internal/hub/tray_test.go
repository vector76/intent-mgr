package hub

import (
	"strings"
	"testing"
	"time"
)

// What the tray shows, worked out from the hub's state (R-53W3): the hover text, the popups,
// the Status item and the warning before Quit.

func TestTrayViewAndTip(t *testing.T) {
	h := waitHub(t, "W-1", "W-2", "W-3", "W-4")
	h.procs["run-1"] = &proc{item: "W-1"}
	h.procs["run-2"] = &proc{} // a steward's turn
	h.st.Runs = append(h.st.Runs, &Run{ID: "run-1", Worker: "w-1", Item: "W-1", StartedAt: now()},
		&Run{ID: "run-2", Worker: "steward", Project: "P-1", StartedAt: now()})
	v := h.trayView()
	if len(v.Workers) != 1 || v.Others != 1 || len(v.Needs) != 0 {
		t.Fatalf("view: %+v", v)
	}
	tip := trayTip(v)
	if tip != "Intent Manager: 1 worker running (W-1), 1 other run(s). Nothing waits for you." {
		t.Errorf("tip: %q", tip)
	}

	h.st.Items[1].Status, h.st.Items[1].HoldReason = StHeld, "the guard blocked a command"
	h.st.Items[2].Status = StParked
	h.st.Questions = append(h.st.Questions, &Question{ID: "Q-1", Item: "W-3", Worker: "w-3", Text: "Which port?"})
	h.st.Items[3].Status = StProposed
	v = h.trayView()
	if len(v.Needs) != 3 {
		t.Fatalf("needs: %+v", v.Needs)
	}
	want := []struct{ item, what string }{{"W-2", "is held: the guard blocked a command"},
		{"W-3", "has a question (Q-1): Which port?"}, {"W-4", "waits for its acceptance checks to be approved"}}
	for i, w := range want {
		if v.Needs[i].Item != w.item || v.Needs[i].What != w.what {
			t.Errorf("need %d: %+v, want %+v", i, v.Needs[i], w)
		}
	}
	if v.Needs[2].Popup || !v.Needs[0].Popup || !v.Needs[1].Popup {
		t.Errorf("popups: %+v", v.Needs)
	}
	if tip := trayTip(v); !strings.HasSuffix(tip, "3 things wait for you.") || !strings.Contains(tip, "1 worker running (W-1)") {
		t.Errorf("tip: %q", tip)
	}
	// An answered question and an ended item wait for nothing.
	h.st.Questions[0].IntentID = "I-ABCD"
	h.st.Items[2].Status = StRunning
	h.st.Items[1].Status = StDone
	if v := h.trayView(); len(v.Needs) != 1 || v.Needs[0].Item != "W-4" {
		t.Errorf("needs after: %+v", v.Needs)
	}
}

func TestTrayTipFits(t *testing.T) {
	var v trayView
	for i := 0; i < 30; i++ {
		v.Workers = append(v.Workers, ActiveRun{Kind: "worker", Item: "W-ABCD"})
	}
	v.Needs = make([]trayNeed, 12)
	tip := trayTip(v)
	if len([]rune(tip)) > trayTipMax || !strings.Contains(tip, "30 workers running") || !strings.Contains(tip, "12 things wait for you.") {
		t.Errorf("tip (%d): %q", len([]rune(tip)), tip)
	}
	if tip := trayTip(trayView{}); tip != "Intent Manager: no workers running. Nothing waits for you." {
		t.Errorf("idle tip: %q", tip)
	}
}

func TestTrayPopups(t *testing.T) {
	held := trayNeed{Key: "held:W-2", Item: "W-2", Title: "Add export", What: "is held: no report", Popup: true}
	q := trayNeed{Key: "question:Q-1", Item: "W-3", Title: "Fix port", What: "has a question (Q-1): Which port?", Popup: true}
	q2 := trayNeed{Key: "question:Q-2", Item: "W-3", Title: "Fix port", What: "has a question (Q-2): And the host?", Popup: true}
	proposed := trayNeed{Key: "proposed:W-5", Item: "W-5", What: "waits for its acceptance checks to be approved"}
	at := time.Now()
	var n trayNotifier
	// What waits when the hub starts isn't announced.
	if _, ok := n.observe([]trayNeed{held}, at); ok {
		t.Error("a popup for what already waited")
	}
	// A new question: shown once nothing more arrives for a poll.
	if _, ok := n.observe([]trayNeed{held, q}, at.Add(2*time.Second)); ok {
		t.Error("a popup before the next poll")
	}
	p, ok := n.observe([]trayNeed{held, q}, at.Add(4*time.Second))
	if !ok || p.Path != "/items/W-3" || !strings.Contains(p.Title, "W-3") || !strings.Contains(p.Body, "Which port?") {
		t.Errorf("one item: %+v %v", p, ok)
	}
	if _, ok := n.observe([]trayNeed{held, q}, at.Add(6*time.Second)); ok {
		t.Error("the same popup twice")
	}
	// Several at once become one popup, opening Inbox & work.
	n.observe([]trayNeed{q}, at.Add(8*time.Second)) // the hold ended
	n.observe([]trayNeed{q, held}, at.Add(10*time.Second))
	n.observe([]trayNeed{q, held, q2, proposed}, at.Add(12*time.Second))
	p, ok = n.observe([]trayNeed{q, held, q2, proposed}, at.Add(14*time.Second))
	if !ok || p.Path != "/" || p.Title != "2 work items need you" || !strings.Contains(p.Body, "W-2") || !strings.Contains(p.Body, "Q-2") ||
		strings.Contains(p.Body, "W-5") {
		t.Errorf("several: %+v %v", p, ok)
	}
	// Arrivals that keep coming are shown after trayPopupWait at most.
	var m trayNotifier
	m.observe(nil, at)
	var shown bool
	needs := []trayNeed{}
	for i := 0; i < 10; i++ {
		needs = append(needs, trayNeed{Key: "held:W-" + string(rune('A'+i)), Item: "W-" + string(rune('A'+i)), What: "is held", Popup: true})
		if _, ok := m.observe(needs, at.Add(time.Duration(2*(i+1))*time.Second)); ok {
			shown = true
			if d := time.Duration(2*(i+1)) * time.Second; d > trayPopupWait+4*time.Second {
				t.Errorf("shown only after %v", d)
			}
			break
		}
	}
	if !shown {
		t.Error("a stream of arrivals never shown")
	}
	// One answered before its popup isn't shown.
	var k trayNotifier
	k.observe(nil, at)
	k.observe([]trayNeed{q}, at.Add(2*time.Second))
	if _, ok := k.observe(nil, at.Add(4*time.Second)); ok {
		t.Error("a popup for a question already answered")
	}
	// A popup fits Windows' limits.
	long := trayNeed{Key: "held:W-9", Item: "W-9", Title: strings.Repeat("t", 200), What: "is held: " + strings.Repeat("r", 400), Popup: true}
	p, _ = trayPopupFor([]trayNeed{long})
	if len([]rune(p.Title)) > 63 || len([]rune(p.Body)) > 255 {
		t.Errorf("popup too long: %d, %d", len([]rune(p.Title)), len([]rune(p.Body)))
	}
}

func TestTrayStatusAndQuit(t *testing.T) {
	h := waitHub(t, "W-1", "W-2")
	if w := trayQuitWarning(h.trayView()); w != "" {
		t.Errorf("a warning with nothing running: %q", w)
	}
	h.procs["run-1"] = &proc{item: "W-1"}
	h.st.Runs = append(h.st.Runs, &Run{ID: "run-1", Worker: "w-1", Item: "W-1", StartedAt: now()})
	h.st.Items[1].Status, h.st.Items[1].HoldReason = StHeld, "no report"
	v := h.trayView()
	w := trayQuitWarning(v)
	if !strings.Contains(w, "1 run(s) are going") || !strings.Contains(w, "run-1: worker w-1 on W-1") || !strings.Contains(w, stopNote) {
		t.Errorf("warning: %q", w)
	}
	s := trayStatusText(h.StatusText(), v)
	if !strings.HasPrefix(s, "Not safe: 1 running") || !strings.Contains(s, "Waiting for you (1):\n  W-2 (item W-2) is held: no report") {
		t.Errorf("status: %q", s)
	}
}

func TestConfirmQuit(t *testing.T) {
	h := waitHub(t, "W-1")
	asked := false
	if !h.confirmQuit(func(string) bool { asked = true; return false }) || asked {
		t.Error("quit with nothing running must not ask")
	}
	h.procs["run-1"] = &proc{item: "W-1"}
	h.st.Runs = append(h.st.Runs, &Run{ID: "run-1", Worker: "w-1", Item: "W-1", StartedAt: now()})
	if h.confirmQuit(func(w string) bool { asked = strings.Contains(w, "run-1"); return false }) || !asked {
		t.Error("keep running must not quit, and the warning names the run")
	}
	if !h.confirmQuit(func(string) bool { return true }) {
		t.Error("quit anyway must quit")
	}
}

func TestCloseWhenMinimizedSetting(t *testing.T) {
	h := waitHub(t, "W-1")
	if h.st.Settings.CloseWhenMinimized {
		t.Fatal("must be off by default")
	}
	if _, err := h.changeSettingsWith(settingsChange{closeWhenMinimized: "maybe"}); err == nil {
		t.Error("a bad value was accepted")
	}
	out, err := h.changeSettingsWith(settingsChange{closeWhenMinimized: "on"})
	if err != nil || !h.st.Settings.CloseWhenMinimized || !strings.Contains(out, "close when minimized: on") {
		t.Errorf("on: %v %q", err, out)
	}
	if _, err := h.changeSettingsWith(settingsChange{closeWhenMinimized: "off"}); err != nil || h.st.Settings.CloseWhenMinimized {
		t.Error("off")
	}
}
