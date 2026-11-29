package hub

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Whether any Claude run is going on, so the owner can tell whether the hub is safe to stop
// and restart (R-N8PX, I-HCAP). Every page's header shows it, and `imgr status` prints it.

// ActiveRun is one live claude process the hub started: a worker's run or a steward's turn.
type ActiveRun struct {
	Run       string `json:"run"`
	Kind      string `json:"kind"` // "worker", "steward" or "auditor"
	Name      string `json:"name"` // the worker's or steward's name
	Item      string `json:"item,omitempty"`
	Title     string `json:"title,omitempty"` // the work item's title
	Project   string `json:"project,omitempty"`
	StartedAt string `json:"started_at"`
	Seconds   int64  `json:"seconds"` // how long it has been going
	For       string `json:"for"`     // the same, readable: "3m 12s"
}

// Activity is what is running now and what is about to start.
type Activity struct {
	Running []ActiveRun `json:"running"`
	// Soon lists what the scheduler starts within seconds: ready items with a free worker
	// slot, and stewards with a turn queued and none running.
	Soon []string `json:"soon"`
	// Queued counts ready items with no free slot: they start when a running worker ends.
	Queued int `json:"queued"`
	// Throttled counts ready items held back because the usage dashboard doesn't allow slack release (quota.go).
	Throttled int `json:"throttled"`
	// Stopped counts ready items and queued audits held back by the stop toggle (stop.go).
	Stopped int    `json:"stopped"`
	Safe    bool   `json:"safe"`
	Line    string `json:"line"` // "Safe to restart: nothing is running" or "Not safe: N running"
	Stop    string `json:"stop"` // what stopping the hub does to live runs (checked for W-H3TW)
}

// stopNote says what happens to live runs when the hub stops. Ctrl+C and a closed window
// run Stop, which ends each run's process tree; a hub ended any other way (Task Manager,
// taskkill, a crash) takes its runs with it through its job object (job_windows.go, W-VGT9).
const stopNote = "Stopping the hub ends these runs; they show as interrupted next time."

// activity reads what is running; callers hold h.mu.
func (h *Hub) activity(at time.Time) Activity {
	a := Activity{Running: []ActiveRun{}, Soon: []string{}}
	for id, p := range h.procs {
		r := ActiveRun{Run: id, Kind: "steward"}
		if p.item != "" {
			r.Kind, r.Item = "worker", p.item
			if it := h.st.item(p.item); it != nil {
				r.Title = it.Title
			}
		}
		if run := h.st.run(id); run != nil {
			r.Name, r.StartedAt = run.Worker, run.StartedAt
			if run.Kind == "audit" { // an item's audit or a global one (audit.go)
				r.Kind = "auditor"
			}
			if r.Item == "" {
				r.Item = run.Item
			}
			if pr := h.st.project(run.Project); pr != nil {
				r.Project = pr.Name
			}
			if t, err := time.Parse(time.RFC3339, run.StartedAt); err == nil {
				r.Seconds = int64(at.Sub(t).Seconds())
				if r.Seconds < 0 {
					r.Seconds = 0
				}
			}
		}
		r.For = elapsed(r.Seconds)
		a.Running = append(a.Running, r)
	}
	sort.Slice(a.Running, func(i, j int) bool {
		if a.Running[i].StartedAt != a.Running[j].StartedAt {
			return a.Running[i].StartedAt < a.Running[j].StartedAt
		}
		return a.Running[i].Run < a.Running[j].Run
	})
	free := h.maxWorkers() - h.workerRuns()
	for _, it := range h.st.Items {
		if it.Status != StReady {
			continue
		}
		if h.stopWaits(it) {
			a.Stopped++
		} else if h.quotaWaits(it) {
			a.Throttled++
		} else if it.AuditDue && free > 0 {
			a.Soon = append(a.Soon, fmt.Sprintf("audit for %s: %s", it.ID, it.Title))
			free--
		} else if h.commitTurnReady(it) {
			// A commit turn needs no free slot (R-BBA1).
			a.Soon = append(a.Soon, fmt.Sprintf("commit turn for %s: %s", it.ID, it.Title))
		} else if free > 0 {
			a.Soon = append(a.Soon, fmt.Sprintf("worker for %s: %s", it.ID, it.Title))
			free--
		} else {
			a.Queued++
		}
	}
	if h.stopped() {
		for _, au := range h.st.Audits {
			if au.Item == "" && au.State == AuQueued {
				a.Stopped++
			}
		}
	}
	for _, s := range h.st.Stewards {
		if s.State != "running" && len(s.Inbox) > 0 {
			name := s.Project
			if pr := h.st.project(s.Project); pr != nil {
				name = pr.Name
			}
			a.Soon = append(a.Soon, "steward of "+name+": a turn is queued")
		}
	}
	n := len(a.Running)
	a.Safe = n == 0 && len(a.Soon) == 0
	switch {
	case n > 0:
		a.Line = fmt.Sprintf("Not safe: %d running", n)
	case len(a.Soon) > 0:
		a.Line = fmt.Sprintf("Not safe: nothing is running, but %d about to start", len(a.Soon))
	default:
		a.Line = "Safe to restart: nothing is running"
	}
	if n > 0 {
		a.Stop = stopNote
	}
	return a
}

// Activity is what is running now, for the UI and `imgr status`.
func (h *Hub) Activity() Activity {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.activity(time.Now())
}

// StatusText is `imgr status`: the same as the header's robot shows.
func (h *Hub) StatusText() string {
	a := h.Activity()
	var b strings.Builder
	b.WriteString(a.Line + "\n")
	if len(a.Running) > 0 {
		fmt.Fprintf(&b, "\n%d running:\n", len(a.Running))
		for _, r := range a.Running {
			b.WriteString("  " + runLine(r) + "\n")
		}
	}
	if len(a.Soon) > 0 {
		fmt.Fprintf(&b, "\n%d about to start:\n", len(a.Soon))
		for _, s := range a.Soon {
			b.WriteString("  " + s + "\n")
		}
	}
	if a.Queued > 0 {
		fmt.Fprintf(&b, "\n%d ready, waiting for a worker slot.\n", a.Queued)
	}
	if a.Throttled > 0 {
		fmt.Fprintf(&b, "\n%d ready, held back: the usage dashboard doesn't allow slack release.\n", a.Throttled)
	}
	if a.Stopped > 0 {
		fmt.Fprintf(&b, "\n%d waiting to start: the hub is stopped (imgr stop-runs off lets them start).\n", a.Stopped)
	}
	if a.Stop != "" {
		b.WriteString("\n" + a.Stop + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func runLine(r ActiveRun) string {
	s := r.Run + ": " + r.Kind + " " + r.Name
	switch {
	case r.Item != "" && r.Title != "":
		s += " on " + r.Item + " (" + r.Title + ")"
	case r.Item != "":
		s += " on " + r.Item
	case r.Project != "":
		s += " of " + r.Project
	}
	return s + ", for " + r.For
}

func elapsed(sec int64) string {
	d := time.Duration(sec) * time.Second
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", sec)
	case d < time.Hour:
		return fmt.Sprintf("%dm %02ds", sec/60, sec%60)
	default:
		return fmt.Sprintf("%dh %02dm", sec/3600, (sec%3600)/60)
	}
}
