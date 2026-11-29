package hub

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"sync"
	"time"
)

// Live updates (R-SK68, D-GQQK): GET /v1/events is a server-sent-event stream that says when
// something changed, so open pages fetch what they show only then, instead of polling.
//
// Each event is named "change" and carries, as JSON:
//
//	boot     this start of the hub; a different one means the hub restarted
//	version  goes up on every change to the hub's state (Hub.changed)
//	header   what every page's header shows: the runs going (activity), the quota-pace
//	         battery, the stop toggle and the storage warning, as /ui/version gives them, and
//	         how many streams are open (a browser that can't share one between its tabs is
//	         warned past a few)
//	runs     the runs whose logs grew since the last event, by ID (a run's progress)
//
// The first event on every connection is the hub's state as it is then, so a client that
// reconnects (the browser does it on its own, after the hub restarts too) catches up by
// comparing boot and version with what it last saw. The event's id is "boot:version".
//
// The stream says only that something changed, never what was said or typed, the same as the
// pages anyone on this machine can open, so it needs no token: a browser keeps reconnecting to
// it across restarts of the hub, when its owner cookie is stale (provisional, W-WY2B). It sits
// beside the API's routes under /v1 and is listed in its OpenAPI description.
//
// In the browser, one tab holds the stream and passes each event to the hub's other tabs
// (layout.html), so a dozen open tabs are still one connection to the hub.

// eventHub fans "something changed" out to the open streams. Its lock is its own, never the
// hub's, so the hub can notify while holding h.mu.
type eventHub struct {
	mu   sync.Mutex
	subs map[*eventSub]struct{}
}

type eventSub struct {
	ch   chan struct{}   // one pending wake-up at most
	runs map[string]bool // runs whose logs grew since the last event sent; under eventHub.mu
}

func (e *eventHub) subscribe() *eventSub {
	s := &eventSub{ch: make(chan struct{}, 1), runs: map[string]bool{}}
	e.mu.Lock()
	if e.subs == nil {
		e.subs = map[*eventSub]struct{}{}
	}
	e.subs[s] = struct{}{}
	e.mu.Unlock()
	return s
}

func (e *eventHub) unsubscribe(s *eventSub) {
	e.mu.Lock()
	delete(e.subs, s)
	e.mu.Unlock()
}

// count is how many streams are open.
func (e *eventHub) count() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.subs)
}

func wake(s *eventSub) {
	select {
	case s.ch <- struct{}{}:
	default:
	}
}

// notify wakes every stream: the hub's state changed.
func (e *eventHub) notify() {
	e.mu.Lock()
	for s := range e.subs {
		wake(s)
	}
	e.mu.Unlock()
}

// notifyRun wakes every stream: a run's log grew.
func (e *eventHub) notifyRun(id string) {
	e.mu.Lock()
	for s := range e.subs {
		s.runs[id] = true
		wake(s)
	}
	e.mu.Unlock()
}

// takeRuns is the runs whose logs grew since the last call, sorted, and forgets them.
func (e *eventHub) takeRuns(s *eventSub) []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(s.runs) == 0 {
		return nil
	}
	out := make([]string, 0, len(s.runs))
	for id := range s.runs {
		out = append(out, id)
	}
	s.runs = map[string]bool{}
	sort.Strings(out)
	return out
}

func newBootID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// eventGather is how long a stream waits after a wake-up for more changes, so a burst of them
// (a run writing many lines, a scheduler pass changing several items) is one event.
const eventGather = 80 * time.Millisecond

// eventHeaderEvery is how often a stream checks the header's state on its own: what is running
// says for how long, and the usage dashboard's readings move the battery without a change to
// the hub's state. An event is sent only when something differs.
const eventHeaderEvery = 2 * time.Second

// eventKeepAlive is how often an idle stream sends a comment, so nothing between the hub and
// the browser takes it for dead.
const eventKeepAlive = 20 * time.Second

// headerState is what every page's header shows, and the version of the hub's state.
func (h *Hub) headerState() (int64, map[string]any) {
	h.mu.Lock()
	v := h.version
	a := h.activity(time.Now())
	q := h.quotaView()
	st := h.stopView()
	warnMB := h.storageWarnMB()
	h.mu.Unlock()
	sw := storageWarnFor(h.dataTotal(), warnMB) // walked without the hub's lock, at most every few seconds
	return v, map[string]any{"activity": a, "quota": q, "stop": st, "storage": sw, "streams": h.events.count()}
}

// serveEvents is GET /v1/events.
func (h *Hub) serveEvents(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming isn't supported here", http.StatusInternalServerError)
		return
	}
	sub := h.events.subscribe()
	defer h.events.unsubscribe(sub)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	// Reconnect a second after the connection is lost (the browser's default is a few).
	fmt.Fprint(w, "retry: 1000\n\n")

	var lastHeader []byte
	lastVersion := int64(-1)
	send := func(runs []string, always bool) error {
		v, hdr := h.headerState()
		hb, _ := json.Marshal(hdr)
		if !always && v == lastVersion && len(runs) == 0 && bytes.Equal(hb, lastHeader) {
			return nil
		}
		lastVersion, lastHeader = v, hb
		data, _ := json.Marshal(map[string]any{"boot": h.boot, "version": v, "header": json.RawMessage(hb), "runs": runs})
		if _, err := fmt.Fprintf(w, "id: %s:%d\nevent: change\ndata: %s\n\n", h.boot, v, data); err != nil {
			return err
		}
		fl.Flush()
		return nil
	}
	if send(nil, true) != nil {
		return
	}
	check := time.NewTicker(eventHeaderEvery)
	defer check.Stop()
	alive := time.NewTicker(eventKeepAlive)
	defer alive.Stop()
	for {
		var err error
		select {
		case <-r.Context().Done():
			return
		case <-h.quit:
			return
		case <-sub.ch:
			select {
			case <-time.After(eventGather):
			case <-r.Context().Done():
				return
			case <-h.quit:
				return
			}
			err = send(h.events.takeRuns(sub), false)
		case <-check.C:
			err = send(nil, false)
		case <-alive.C:
			if _, err = fmt.Fprint(w, ": still here\n\n"); err == nil {
				fl.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}
