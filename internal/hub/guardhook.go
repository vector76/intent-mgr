package hub

import (
	"encoding/json"
	"fmt"
	"os"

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

// guardArgs are the claude arguments that install the guard. No run starts without the
// guard (R-ANHM): the error is the reason the run is refused. Callers hold h.mu.
func (h *Hub) guardArgs() ([]string, error) {
	if h.guardSettings == "" {
		why := h.guardMissing
		if why == "" {
			why = "the command guard isn't installed"
		}
		return nil, fmt.Errorf("%s; no agent runs without it", why)
	}
	return []string{"--settings", h.guardSettings}, nil
}
