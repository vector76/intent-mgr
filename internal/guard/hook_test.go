package guard

import (
	"bytes"
	"strings"
	"testing"
)

func TestHook(t *testing.T) {
	t.Setenv("IMGR_URL", "")
	run := func(in string) string {
		var out bytes.Buffer
		if code := HookMain(strings.NewReader(in), &out); code != 0 {
			t.Fatalf("exit %d", code)
		}
		return out.String()
	}
	for _, in := range []string{
		`{"tool_name":"Read","tool_input":{"file_path":"x"}}`,
		`{"tool_name":"Bash","tool_input":{"command":"ls -la"}}`,
		`{"tool_name":"PowerShell","tool_input":{"command":"Get-ChildItem"}}`,
	} {
		if out := run(in); out != "" {
			t.Errorf("%s was denied: %s", in, out)
		}
	}
	for _, in := range []string{
		"not json",
		`{"tool_name":"Bash","tool_input":{"command":"git reset --hard"}}`,
		`{"tool_name":"PowerShell","tool_input":{"command":"Remove-Item -Recurse -Force C:\\Windows"}}`,
	} {
		out := run(in)
		if !strings.Contains(out, `"permissionDecision":"deny"`) || !strings.Contains(out, "Blocked by the command guard") {
			t.Errorf("%q was not denied: %s", in, out)
		}
	}
}

// The steward has no item to report on, so its block message says to tell the owner.
func TestMessageByRole(t *testing.T) {
	v := Verdict{Rule: "core.git:reset-hard", Reason: "discards changes"}
	t.Setenv("IMGR_ROLE", "worker")
	if m := v.Message(); !strings.Contains(m, "imgr report --status blocked") {
		t.Errorf("worker: %s", m)
	}
	t.Setenv("IMGR_ROLE", "steward")
	if m := v.Message(); strings.Contains(m, "imgr report") || !strings.Contains(m, "tell the owner in your reply") {
		t.Errorf("steward: %s", m)
	}
}
