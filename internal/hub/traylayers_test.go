package hub

import (
	"image/color"
	"testing"
	"time"
)

// The tray icon's layers show status (R-53W3, I-SHR9, I-WGPA): the top layer the inbox, the
// middle one the steward, the bottom one the other runs, grey only there and only when the
// stop or the quota throttle holds work back with nothing running.

func TestTrayLayersFor(t *testing.T) {
	G, Y, R, X := trayGreen, trayYellow, trayRed, trayGrey
	cases := []struct {
		name string
		s    trayState
		want trayLayers
	}{
		{"idle", trayState{}, trayLayers{G, G, G}},
		{"decided only", trayState{InboxDecided: true}, trayLayers{Y, G, G}},
		{"owner needed", trayState{InboxOwner: true}, trayLayers{R, G, G}},
		{"owner needed and decided", trayState{InboxOwner: true, InboxDecided: true}, trayLayers{R, G, G}},
		{"steward", trayState{Steward: true}, trayLayers{G, Y, G}},
		{"agents", trayState{Agents: true}, trayLayers{G, G, Y}},
		{"held back", trayState{HeldBack: true}, trayLayers{G, G, X}},
		{"held back but running", trayState{HeldBack: true, Agents: true}, trayLayers{G, G, Y}},
		{"held back with a steward", trayState{HeldBack: true, Steward: true}, trayLayers{G, Y, X}},
		{"everything", trayState{InboxOwner: true, Steward: true, Agents: true, HeldBack: true}, trayLayers{R, Y, Y}},
	}
	for _, c := range cases {
		if got := trayLayersFor(c.s); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	// Only the bottom layer is ever grey, whatever the state.
	for bits := 0; bits < 32; bits++ {
		s := trayState{InboxOwner: bits&1 != 0, InboxDecided: bits&2 != 0, Steward: bits&4 != 0, Agents: bits&8 != 0, HeldBack: bits&16 != 0}
		l := trayLayersFor(s)
		if l[0] == X || l[1] == X {
			t.Errorf("%+v: top or middle layer grey: %v", s, l)
		}
	}
}

// The colours are distinct, opaque, and the green is the icon's green as before.
func TestTrayLayerColours(t *testing.T) {
	if trayGreen != (color.RGBA{R: 0x2e, G: 0x7d, B: 0x32, A: 0xff}) {
		t.Errorf("the green changed: %v", trayGreen)
	}
	cs := []color.RGBA{trayGreen, trayYellow, trayRed, trayGrey}
	for i, a := range cs {
		if a.A != 0xff {
			t.Errorf("colour %d isn't opaque", i)
		}
		for _, b := range cs[i+1:] {
			if a == b {
				t.Errorf("colour %v used twice", a)
			}
		}
	}
}

// layersHub is a hub with two done items and nothing in its inbox.
func layersHub(t *testing.T) *Hub {
	h := waitHub(t, "W-1", "W-2")
	for _, it := range h.st.Items {
		it.Status = StDone
	}
	for _, w := range h.st.Workers {
		w.State = WEnded
	}
	return h
}

func wantLayers(t *testing.T, h *Hub, what string, want trayLayers) {
	t.Helper()
	if got := h.trayView().Layers; got != want {
		t.Errorf("%s: layers %v, want %v", what, got, want)
	}
}

func TestTrayLayersInbox(t *testing.T) {
	G, Y, R := trayGreen, trayYellow, trayRed
	h := layersHub(t)
	wantLayers(t, h, "empty inbox", trayLayers{G, G, G})

	h.st.Decisions = append(h.st.Decisions, &Decision{ID: "PD-1", Item: "W-1", Status: "unconfirmed", Text: "Chose JSON."})
	wantLayers(t, h, "Decided for you only", trayLayers{Y, G, G})

	// Each of the other sections turns it red, on its own.
	sections := map[string]struct{ set, clear func() }{
		"a question": {func() {
			h.st.Items[1].Status = StParked
			h.st.Questions = append(h.st.Questions, &Question{ID: "Q-1", Item: "W-2", Worker: "w-2", Text: "Which port?"})
		}, func() { h.st.Questions = nil; h.st.Items[1].Status = StDone }},
		"a held item":             {func() { h.st.Items[1].Status = StHeld }, func() { h.st.Items[1].Status = StDone }},
		"a proposal":              {func() { h.st.Items[1].Status = StProposed }, func() { h.st.Items[1].Status = StDone }},
		"waiting to be committed": {func() { h.st.Items[1].Uncommitted = true }, func() { h.st.Items[1].Uncommitted = false }},
		"blocked or waiting": {func() {
			// A prerequisite no longer in the hub: it won't start without the owner (R-R7KW).
			h.st.Items[1].Status, h.st.Items[1].Prereqs = StWaiting, []string{"W-GONE"}
		}, func() { h.st.Items[1].Status, h.st.Items[1].Prereqs = StDone, nil }},
	}
	for name, s := range sections {
		s.set()
		wantLayers(t, h, name, trayLayers{R, G, G})
		s.clear()
		wantLayers(t, h, name+" cleared", trayLayers{Y, G, G})
	}
	h.st.Decisions[0].Status = "confirmed"
	wantLayers(t, h, "everything cleared", trayLayers{G, G, G})
}

func TestTrayLayersRuns(t *testing.T) {
	G, Y := trayGreen, trayYellow
	h := layersHub(t)
	// A steward's turn alone: the middle layer, not the bottom one.
	h.procs["run-1"] = &proc{}
	h.st.Runs = append(h.st.Runs, &Run{ID: "run-1", Worker: "steward", Project: "P-1", Kind: "steward", StartedAt: now()})
	wantLayers(t, h, "steward's turn", trayLayers{G, Y, G})
	delete(h.procs, "run-1")
	wantLayers(t, h, "steward's turn ended", trayLayers{G, G, G})

	runs := map[string]func(){
		"a worker's run": func() {
			h.procs["run-2"] = &proc{item: "W-1"}
			h.st.Runs = append(h.st.Runs, &Run{ID: "run-2", Worker: "w-1", Item: "W-1", Project: "P-1", Kind: "work", StartedAt: now()})
		},
		"a review": func() {
			h.procs["run-2"] = &proc{item: "W-1"}
			h.st.Runs = append(h.st.Runs, &Run{ID: "run-2", Worker: "w-1", Item: "W-1", Project: "P-1", Kind: "review", StartedAt: now()})
		},
		"an item's audit": func() {
			h.procs["run-2"] = &proc{item: "W-1"}
			h.st.Runs = append(h.st.Runs, &Run{ID: "run-2", Worker: "AU-1", Item: "W-1", Project: "P-1", Kind: "audit", StartedAt: now()})
		},
		"a global audit": func() {
			h.procs["run-2"] = &proc{}
			h.st.Runs = append(h.st.Runs, &Run{ID: "run-2", Worker: "AU-2", Project: "P-1", Kind: "audit", StartedAt: now()})
		},
	}
	for name, start := range runs {
		start()
		wantLayers(t, h, name, trayLayers{G, G, Y})
		delete(h.procs, "run-2")
		h.st.Runs = nil
		wantLayers(t, h, name+" ended", trayLayers{G, G, G})
	}
}

func TestTrayLayersHeldBack(t *testing.T) {
	G, Y, X := trayGreen, trayYellow, trayGrey
	h := layersHub(t)

	// The stop with no work waiting to start: green.
	h.st.Settings.Stopped = true
	wantLayers(t, h, "stop, nothing waiting", trayLayers{G, G, G})
	// An approved item ready to start, held back by the stop: grey.
	h.st.Items[0].Status = StReady
	wantLayers(t, h, "stop holds a ready item", trayLayers{G, G, X})
	// A steward's turn doesn't change it; the top and middle layers are never grey.
	h.procs["run-1"] = &proc{}
	h.st.Runs = append(h.st.Runs, &Run{ID: "run-1", Worker: "steward", Project: "P-1", Kind: "steward", StartedAt: now()})
	wantLayers(t, h, "stop and a steward's turn", trayLayers{G, Y, X})
	delete(h.procs, "run-1")
	// The stop lifted and the run started: yellow.
	h.st.Settings.Stopped = false
	h.st.Items[0].Status = StRunning
	h.procs["run-2"] = &proc{item: "W-1"}
	h.st.Runs = append(h.st.Runs, &Run{ID: "run-2", Worker: "w-1", Item: "W-1", Project: "P-1", Kind: "work", StartedAt: now()})
	wantLayers(t, h, "stop lifted, run started", trayLayers{G, G, Y})
	delete(h.procs, "run-2")
	h.st.Items[0].Status = StDone

	// The same with the quota throttle.
	h.st.Settings.QuotaThrottle = true
	h.quota.At, h.quota.Held = time.Now(), true
	wantLayers(t, h, "throttle, nothing waiting", trayLayers{G, G, G})
	h.st.Items[0].Status = StReady
	wantLayers(t, h, "throttle holds a ready item", trayLayers{G, G, X})
	h.quota.Held = false
	wantLayers(t, h, "throttle ended, not started yet", trayLayers{G, G, G})
	h.st.Items[0].Status = StRunning
	h.procs["run-3"] = &proc{item: "W-1"}
	wantLayers(t, h, "throttle ended, run started", trayLayers{G, G, Y})
}
