package hub

import (
	"encoding/json"
	"os"

	"intent-mgr/internal/guard"
)

// guardReady is whether the guard has rules; a variable so tests can install it anyway.
var guardReady = guard.Ready

// Every run the hub starts gets the command guard as a PreToolUse hook on its shell tools,
// through a settings file the hub writes (R-9MZ5). The hook is in exec form, pointing at
// the hub's own binary, so it needs no shell and has no quoting rules (E-ZQD8).

func (h *Hub) writeGuardSettings() error {
	if h.cfg.Imgr == "" || !(guardReady() || h.cfg.ForceGuard) {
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

// guardArgs are the claude arguments that install the guard. Callers hold h.mu.
func (h *Hub) guardArgs() []string {
	if h.guardSettings == "" {
		return nil
	}
	return []string{"--settings", h.guardSettings}
}
