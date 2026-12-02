package hub

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// defaultRetainDays is how long an ended work item stays in the hub's state unless the owner
// sets otherwise. The hub's state isn't the record (founding design 4.3), so deleting ended
// items keeps it from growing for good (I-HHXT).
const defaultRetainDays = 90

// model is the worker model for runs whose item names none. Callers hold h.mu.
func (h *Hub) model() string {
	if h.st.Settings.Model != "" {
		return h.st.Settings.Model
	}
	return h.cfg.Model
}

// maxWorkers is how many worker runs may go at once: the owner's setting, or the one imgr
// serve was given (R-Y3DA). It only gates runs starting. Callers hold h.mu.
func (h *Hub) maxWorkers() int {
	if h.st.Settings.MaxWorkers > 0 {
		return h.st.Settings.MaxWorkers
	}
	return h.cfg.MaxWorkers
}

// retainDays is how long ended items are kept. Callers hold h.mu.
func (h *Hub) retainDays() int {
	if h.st.Settings.RetainDays > 0 {
		return h.st.Settings.RetainDays
	}
	return defaultRetainDays
}

// ChangeSettings changes what is given and shows the settings. Empty means unchanged.
// Only the owner reaches it: the API route is owner-only and the UI's form checks the
// owner's token (R-T91M).
func (h *Hub) ChangeSettings(model, retain, stewardModel, steward, guardSw string) (string, error) {
	return h.changeSettings(model, retain, stewardModel, steward, guardSw, "")
}

// changeSettings is ChangeSettings with the limit on worker runs at once too: a whole number
// of 1 or more, or "default" for the one imgr serve was given (R-Y3DA).
func (h *Hub) changeSettings(model, retain, stewardModel, steward, guardSw, maxw string) (string, error) {
	return h.changeSettingsWith(settingsChange{model: model, retain: retain, stewardModel: stewardModel, steward: steward, guard: guardSw, maxWorkers: maxw})
}

// settingsChange is what one call to change the settings gives; empty means unchanged.
type settingsChange struct {
	model, retain, stewardModel, steward, guard, maxWorkers string
	storageWarn                                             string // MB of hub data past which the header warns (storage.go, R-M5ZB)
	chatEnter                                               string // what Enter does in the steward chat's box: send or newline (R-MV1P)
	closeWhenMinimized                                      string // on or off: a minimized app window leaves the task bar (R-TKJG)
}

func (h *Hub) changeSettingsWith(c settingsChange) (string, error) {
	model, retain, stewardModel, steward, guardSw, maxw := c.model, c.retain, c.stewardModel, c.steward, c.guard, c.maxWorkers
	maxw = strings.ToLower(strings.TrimSpace(maxw))
	model, retain = strings.TrimSpace(model), strings.TrimSpace(retain)
	stewardModel, steward = strings.TrimSpace(stewardModel), strings.ToLower(strings.TrimSpace(steward))
	guardSw = strings.ToLower(strings.TrimSpace(guardSw))
	if steward != "" && steward != "on" && steward != "off" {
		return "", refuse(400, "--steward is on or off, not %q", steward)
	}
	if guardSw != "" && guardSw != "on" && guardSw != "off" {
		return "", refuse(400, "--guard is on or off, not %q", guardSw)
	}
	chatEnter := strings.ToLower(strings.TrimSpace(c.chatEnter))
	if chatEnter != "" && chatEnter != "send" && chatEnter != "newline" {
		return "", refuse(400, "--chat-enter is send or newline, not %q", chatEnter)
	}
	closeMin := strings.ToLower(strings.TrimSpace(c.closeWhenMinimized))
	if closeMin != "" && closeMin != "on" && closeMin != "off" {
		return "", refuse(400, "--close-when-minimized is on or off, not %q", closeMin)
	}
	var days int
	if retain != "" {
		n, err := strconv.Atoi(retain)
		if err != nil || n < 1 || n > 36500 {
			return "", refuse(400, "retain days must be a whole number of days from 1 to 36500, not %q", retain)
		}
		days = n
	}
	var limit int
	if maxw != "" && maxw != "default" {
		n, err := strconv.Atoi(maxw)
		if err != nil || n < 1 {
			return "", refuse(400, "the limit on runs at once must be a whole number of 1 or more, not %q", maxw)
		}
		limit = n
	}
	warnMB, err := parseStorageWarn(c.storageWarn)
	if err != nil {
		return "", err
	}
	for _, m := range []string{model, stewardModel} {
		if strings.ContainsAny(m, " \t\r\n\"'") {
			return "", refuse(400, "%q isn't a model name", m)
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	changed := false
	switch model {
	case "":
	case "default":
		h.st.Settings.Model, changed = "", true
	default:
		h.st.Settings.Model, changed = model, true
	}
	if days > 0 {
		h.st.Settings.RetainDays, changed = days, true
	}
	switch stewardModel {
	case "":
	case "default":
		h.st.Settings.StewardModel, changed = "", true
	default:
		h.st.Settings.StewardModel, changed = stewardModel, true
	}
	if maxw != "" && h.st.Settings.MaxWorkers != limit {
		// Raising it starts waiting items at once; lowering it stops nothing already going.
		h.st.Settings.MaxWorkers, changed = limit, true
		h.st.log("", fmt.Sprintf("the owner set the limit on worker runs at once to %d", h.maxWorkers()))
		defer h.poke()
	}
	if warnMB != 0 {
		if warnMB < 0 {
			warnMB = 0 // "default"
		}
		if h.st.Settings.StorageWarnMB != warnMB {
			h.st.Settings.StorageWarnMB, changed = warnMB, true
		}
	}
	if steward != "" {
		h.st.Settings.StewardOff, changed = steward == "off", true
	}
	if chatEnter != "" && h.st.Settings.ChatEnterNewline != (chatEnter == "newline") {
		h.st.Settings.ChatEnterNewline, changed = chatEnter == "newline", true
	}
	if closeMin != "" && h.st.Settings.CloseWhenMinimized != (closeMin == "on") {
		h.st.Settings.CloseWhenMinimized, changed = closeMin == "on", true
	}
	if guardSw != "" && h.st.Settings.GuardOn != (guardSw == "on") {
		h.st.Settings.GuardOn, changed = guardSw == "on", true
		h.st.log("", "the owner turned the command guard "+guardSw+" (for every project and running agent, from their next command)")
	}
	if changed {
		h.changed()
	}
	src := "the one imgr serve was given"
	if h.st.Settings.Model != "" {
		src = "set with imgr settings; 'default' goes back to " + h.cfg.Model
	}
	limitSrc := "the one imgr serve was given"
	if h.st.Settings.MaxWorkers > 0 {
		limitSrc = fmt.Sprintf("set with imgr settings; 'default' goes back to %d", h.cfg.MaxWorkers)
	}
	head := "Settings:"
	if changed {
		head = "Settings changed:"
	}
	return fmt.Sprintf("%s\n  worker model: %s (%s). It applies to runs that start from now on; it must support auto mode.\n"+
		"  worker runs at once: %d (%s). Lowering it stops no run already going.\n"+
		"  ended work items are deleted from the hub %d days after they end, unless decisions on them still wait to be confirmed.\n"+
		"  the header warns while the hub's data is over %d MB (imgr storage lists what it keeps).\n"+
		"  steward model: %s. Workers' questions and follow-ups go to the steward: %s.\n"+
		"  in the steward chat, %s.\n"+
		"  close when minimized: %s (a minimized app window leaves the task bar and shows only in the tray; off by default).\n"+
		"  %s\n  %s",
		head, h.model(), src, h.maxWorkers(), limitSrc, h.retainDays(), h.storageWarnMB(), h.stewardModel(), onOff(!h.st.Settings.StewardOff),
		chatEnterText(h.st.Settings.ChatEnterNewline), onOff(h.st.Settings.CloseWhenMinimized), h.guardStateText(), h.quotaStateText()), nil
}

// chatEnterText says what the keys do in the steward chat's box under the setting (R-MV1P).
func chatEnterText(newline bool) string {
	if newline {
		return "Enter adds a new line and Ctrl+Enter sends (chat-enter newline)"
	}
	return "Enter sends and Shift+Enter adds a new line (chat-enter send, the default)"
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// purgeEnded deletes work items that ended more than the retention period before now,
// with everything the hub kept about them: workers, runs and their logs, questions,
// decisions, notes, follow-ups and history. Items with unconfirmed decisions are kept, and
// so are done items still waiting to be committed (commit.go): the commit task needs them.
// It returns how many items and global audits it deleted.
func (h *Hub) purgeEnded(at time.Time) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	cutoff := at.Add(-time.Duration(h.retainDays()) * 24 * time.Hour)
	gone := map[string]bool{}
	var keep []*Item
	for _, it := range h.st.Items {
		ended, err := time.Parse(time.RFC3339, it.EndedAt)
		if it.Ended() && err == nil && ended.Before(cutoff) && h.unconfirmed(it.ID) == 0 && !it.Uncommitted {
			gone[it.ID] = true
			continue
		}
		keep = append(keep, it)
	}
	// Ended global audits go on the same schedule (R-HGS2), with their runs and logs. The
	// follow-ups their findings raised stay: they are the steward's now, not the audit's.
	n := len(gone)
	h.st.Audits = filter(h.st.Audits, func(a *Audit) bool {
		ended, err := time.Parse(time.RFC3339, a.EndedAt)
		if a.Item != "" || !a.ended() || err != nil || !ended.Before(cutoff) {
			return true
		}
		h.dropGlobalAuditRuns(a)
		n++
		return false
	})
	if n == 0 {
		return 0
	}
	if len(gone) > 0 {
		h.st.Items = keep
		h.dropItems(gone)
	}
	h.changed()
	return n
}

// dropGlobalAuditRuns deletes a global audit's runs and their logs. Callers hold h.mu.
func (h *Hub) dropGlobalAuditRuns(a *Audit) {
	h.st.Runs = filter(h.st.Runs, func(r *Run) bool {
		if r.Kind == "audit" && r.Item == "" && a.ownsRun(r.Worker) && h.procs[r.ID] == nil {
			if r.Log != "" {
				_ = os.Remove(dataPath(h.cfg.Dir, "runs", r.Log))
			}
			return false
		}
		return true
	})
}

// dropItems deletes everything the hub keeps about the items in gone, which are already out
// of h.st.Items: workers, runs and their logs, questions, decisions, notes, follow-ups,
// reservations, history and audits. The automatic expiry and a purge by hand (storage.go)
// both use it. Callers hold h.mu and call h.changed.
func (h *Hub) dropItems(gone map[string]bool) {
	h.st.Workers = filter(h.st.Workers, func(w *Worker) bool { return !gone[w.Item] })
	h.st.Runs = filter(h.st.Runs, func(r *Run) bool {
		if r.Item != "" && gone[r.Item] {
			if r.Log != "" {
				_ = os.Remove(dataPath(h.cfg.Dir, "runs", r.Log))
			}
			return false
		}
		return true
	})
	h.st.Questions = filter(h.st.Questions, func(q *Question) bool { return !gone[q.Item] })
	h.st.Decisions = filter(h.st.Decisions, func(d *Decision) bool { return !gone[d.Item] })
	h.st.Notes = filter(h.st.Notes, func(n *Note) bool { return !gone[n.Item] })
	h.st.Followups = filter(h.st.Followups, func(f *Followup) bool { return !gone[f.Item] })
	h.st.Reservations = filter(h.st.Reservations, func(r *Reservation) bool { return !gone[r.Item] })
	h.st.History = filter(h.st.History, func(e *Event) bool { return !gone[e.Item] })
	h.st.Audits = filter(h.st.Audits, func(a *Audit) bool { return a.Item == "" || !gone[a.Item] }) // global audits aren't an item's
}

func filter[T any](l []T, keep func(T) bool) []T {
	out := l[:0]
	for _, x := range l {
		if keep(x) {
			out = append(out, x)
		}
	}
	return out
}
