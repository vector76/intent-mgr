package hub

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"intent-mgr/internal/guard"
)

// guardReady is whether the guard has rules; a variable so tests can install it anyway.
var guardReady = guard.Ready

// guardCheck is the guard's verdict on a command, as the hook gives it.
var guardCheck = guard.Check

// Every run the hub starts gets the command guard as a PreToolUse hook on its shell tools,
// through a settings file the hub writes (R-9MZ5). The hook is in exec form, pointing at
// the hub's own binary, so it needs no shell and has no quoting rules (E-ZQD8).

func (h *Hub) writeGuardSettings() error {
	switch {
	case h.cfg.Imgr == "":
		h.guardMissing = "the hub doesn't know where its own binary is, so it can't install the command guard"
		return nil
	case !(guardReady() || h.cfg.ForceGuard):
		h.guardMissing = "the command guard's rules failed to load (a broken build)"
		return nil
	}
	settings := map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{map[string]any{
				"matcher": "Bash|PowerShell",
				"hooks": []any{map[string]any{
					"type": "command", "command": h.cfg.Imgr, "args": []string{"guard"}, "timeout": 30,
				}},
			}},
		},
	}
	data, _ := json.MarshalIndent(settings, "", " ")
	path := dataPath(h.cfg.Dir, "guard-settings.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}
	h.guardSettings = path
	return nil
}

// guardArgs are the claude arguments that install the guard. While the owner has the guard on
// (R-5YFH), no run starts without it (R-ANHM): the error is the reason the run is refused.
// While it is off, the default (I-6PKP), a run starts even when the guard can't be installed;
// when it can, it is installed anyway, so turning the guard on reaches the run at its next
// command. Callers hold h.mu.
func (h *Hub) guardArgs() ([]string, error) {
	if h.guardSettings == "" {
		if !h.st.Settings.GuardOn {
			return nil, nil
		}
		why := h.guardMissing
		if why == "" {
			why = "the command guard isn't installed"
		}
		return nil, fmt.Errorf("%s; no agent runs without it", why)
	}
	return []string{"--settings", h.guardSettings}, nil
}

// GuardState is what `imgr guard` asks the hub before each command: "on" or "off". The hook
// checks the command unless the answer is exactly "off", so a hub it can't reach, or any
// other answer, leaves the guard on (R-ANHM). It is "off" unless the owner turned it on.
func (h *Hub) GuardState() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return onOff(h.st.Settings.GuardOn)
}

// guardChanged is when the command guard was last turned on or off, or "" if never.
// Callers hold h.mu.
func (h *Hub) guardChanged() string {
	for i := len(h.st.History) - 1; i >= 0; i-- {
		if e := h.st.History[i]; e.Item == "" && strings.Contains(e.Text, "command guard") {
			return e.At
		}
	}
	return ""
}

// guardHistory is every change of the command guard's switch, oldest first. Callers hold h.mu.
func (h *Hub) guardHistory() []Event {
	var out []Event
	for _, e := range h.st.History {
		if e.Item == "" && strings.Contains(e.Text, "command guard") {
			out = append(out, *e)
		}
	}
	return out
}

// guardStateText is the guard's line in the settings. Callers hold h.mu.
func (h *Hub) guardStateText() string {
	since := ""
	if at := h.guardChanged(); at != "" {
		since = " since " + at
	}
	if h.st.Settings.GuardOn {
		return "command guard: on" + since + ". Destructive shell commands of every agent are blocked."
	}
	s := "command guard: off" + since + " (the default). Agents' shell commands are left to auto mode; turn the guard on as a backstop for harnesses or models without it."
	if h.guardMissing != "" {
		s += " The guard can't be installed (" + h.guardMissing + "), so runs started while it is off have no guard, " +
			"and turning it on reaches them only when they next start."
	}
	return s
}
