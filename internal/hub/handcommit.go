package hub

import (
	"fmt"
	"strings"
)

// A hand-started commit task (CommitDone: the UI's commit buttons, `imgr commit-done`, the
// API) is allowed only while no runs are working in the hub: no worker run, no commit task
// and no steward turn (R-8HK1, I-Y0ZD). Per-item commit turns aren't hand commits and
// aren't affected.

// handCommitBlocked says why a hand commit can't start now, or "" when it can: the same
// words the UI shows beside the disabled button and the hub gives when it refuses.
// Callers hold h.mu.
func (h *Hub) handCommitBlocked() string {
	if len(h.procs) == 0 {
		return ""
	}
	var workers, commits, stewards int
	for _, p := range h.procs {
		switch it := h.st.item(p.item); {
		case p.item == "":
			stewards++
		case it != nil && it.isCommitTask():
			commits++
		default:
			workers++
		}
	}
	var parts []string
	add := func(n int, one, many string) {
		switch {
		case n == 1:
			parts = append(parts, "1 "+one)
		case n > 1:
			parts = append(parts, fmt.Sprintf("%d %s", n, many))
		}
	}
	add(workers, "worker run", "worker runs")
	add(commits, "commit task", "commit tasks")
	add(stewards, "steward turn", "steward turns")
	return fmt.Sprintf("Commit is available when no runs are working: %d running (%s)", len(h.procs), strings.Join(parts, ", "))
}
