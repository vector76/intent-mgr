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
