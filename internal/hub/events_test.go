package hub

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// sseEvent is one event read off /v1/events.
type sseEvent struct {
	ID, Name string
	Data     map[string]any
}

// openEvents opens the event stream with no token, as a browser does, and returns its events
// as they come. The stream is closed when the test ends.
func openEvents(t *testing.T, base string) (<-chan sseEvent, *http.Response) {
	t.Helper()
	resp, err := http.Get(base + "/v1/events")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	ch := make(chan sseEvent, 64)
	go func() {
		defer close(ch)
		sc := bufio.NewScanner(resp.Body)
		var ev sseEvent
		for sc.Scan() {
			line := sc.Text()
			switch {
			case line == "":
				if ev.Name != "" {
					ch <- ev
				}
				ev = sseEvent{}
			case strings.HasPrefix(line, "id: "):
				ev.ID = strings.TrimPrefix(line, "id: ")
			case strings.HasPrefix(line, "event: "):
				ev.Name = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				_ = json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev.Data)
			}
		}
	}()
	return ch, resp
}

func nextEvent(t *testing.T, ch <-chan sseEvent, within time.Duration) sseEvent {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatal("the stream ended")
		}
		return ev
	case <-time.After(within):
		t.Fatalf("no event within %v", within)
	}
	return sseEvent{}
}

// The stream (R-SK68, D-GQQK): its first event is the hub's state then, a change shows within
// about a second, a run's log growing names the run, and it needs no token.
func TestEventStream(t *testing.T) {
	th := newTestHub(t, "noreport")
	ch, resp := openEvents(t, th.URL())
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("GET /v1/events: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	first := nextEvent(t, ch, 2*time.Second)
	if first.Name != "change" || first.Data["boot"] != th.boot || first.Data["header"] == nil {
		t.Fatalf("first event: %+v", first)
	}
	hdr, _ := first.Data["header"].(map[string]any)
	for _, k := range []string{"activity", "quota", "stop", "storage"} {
		if _, ok := hdr[k]; !ok {
			t.Errorf("the header has no %s: %v", k, hdr)
		}
	}
	v0 := first.Data["version"].(float64)
	if first.ID != fmt.Sprintf("%s:%d", th.boot, int64(v0)) {
		t.Errorf("event id %q", first.ID)
	}

	start := time.Now()
	th.mu.Lock()
	th.changed()
	th.mu.Unlock()
	ev := nextEvent(t, ch, 2*time.Second)
	if took := time.Since(start); took > time.Second {
		t.Errorf("the change took %v to arrive", took)
	}
	if v := ev.Data["version"].(float64); v <= v0 {
		t.Errorf("version didn't move: %v then %v", v0, v)
	}

	th.events.notifyRun("run-7")
	th.events.notifyRun("run-3")
	ev = nextEvent(t, ch, 2*time.Second)
	if runs := anyList(ev.Data["runs"]); len(runs) != 2 || runs[0] != "run-3" || runs[1] != "run-7" {
		t.Errorf("runs: %v", ev.Data["runs"])
	}

	// A burst of changes is one event, or a few, not one per change.
	th.mu.Lock()
	for i := 0; i < 50; i++ {
		th.changed()
	}
	th.mu.Unlock()
	n := 0
	deadline := time.After(500 * time.Millisecond)
loop:
	for {
		select {
		case <-ch:
			n++
		case <-deadline:
			break loop
		}
	}
	if n == 0 || n > 3 {
		t.Errorf("50 changes in a burst made %d events", n)
	}

	if th.events.count() != 1 {
		t.Errorf("%d streams open, want 1", th.events.count())
	}
	resp.Body.Close()
	for i := 0; i < 50 && th.events.count() != 0; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if th.events.count() != 0 {
		t.Errorf("a closed stream is still counted")
	}
}

// A work item's progress reaches an open stream on its own: the hub's own changes notify it.
func TestEventStreamFollowsWork(t *testing.T) {
	th := newTestHub(t, "noreport")
	ch, _ := openEvents(t, th.URL())
	first := nextEvent(t, ch, 2*time.Second)
	id := th.addItem(makeProject(t, false))
	th.waitStatus(id, StHeld)
	sawRun, last := false, first.Data["version"].(float64)
	for deadline := time.After(3 * time.Second); ; {
		select {
		case ev := <-ch:
			last = ev.Data["version"].(float64)
			if len(anyList(ev.Data["runs"])) > 0 {
				sawRun = true
			}
			continue
		case <-deadline:
		}
		break
	}
	if last <= first.Data["version"].(float64) {
		t.Errorf("no change reached the stream while %s ran", id)
	}
	if !sawRun {
		t.Errorf("no event named the run whose log grew")
	}
}

func TestEventStreamInOpenAPI(t *testing.T) {
	doc := OpenAPI("http://x")
	paths := doc["paths"].(map[string]any)
	op, _ := paths["/v1/events"].(map[string]any)["get"].(map[string]any)
	if op == nil || !strings.Contains(op["summary"].(string), "server-sent-event") {
		t.Errorf("OpenAPI /v1/events: %v", paths["/v1/events"])
	}
}
