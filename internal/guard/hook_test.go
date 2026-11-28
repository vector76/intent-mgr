package guard

import (
	"bytes"
	"strings"
	"testing"
)

func TestHookFailsClosed(t *testing.T) {
	t.Setenv("IMGR_URL", "")
	run := func(in string) string {
		var out bytes.Buffer
		if code := HookMain(strings.NewReader(in), &out); code != 0 {
			t.Fatalf("exit %d", code)
		}
		return out.String()
	}
	if out := run(`{"tool_name":"Read","tool_input":{"file_path":"x"}}`); out != "" {
		t.Errorf("a non-shell tool was judged: %s", out)
	}
	for _, in := range []string{"not json", `{"tool_name":"Bash","tool_input":{"command":"ls"}}`} {
		out := run(in)
		if !strings.Contains(out, `"permissionDecision":"deny"`) || !strings.Contains(out, "Blocked by the command guard") {
			t.Errorf("%q was not denied: %s", in, out)
		}
	}
}
