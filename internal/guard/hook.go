package guard

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// HookMain is `imgr guard`: Claude Code's PreToolUse hook for the shell tools. It reads the
// hook's JSON on standard input and denies a destructive command with a JSON deny, which the
// agent sees as an instruction (E-2RZS). It fails closed: input it can't read, a command it
// can't analyze, or an error of its own denies the call (R-ANHM). When the hub started the
// run, it also tells the hub, so the item is held when the run ends (R-KVHS).
func HookMain(stdin io.Reader, stdout io.Writer) (code int) {
	defer func() {
		if r := recover(); r != nil {
			deny(stdout, Verdict{Rule: "guard.internal-error", Reason: fmt.Sprintf("the command guard failed (%v), so the command was not run", r)})
			code = 0
		}
	}()
	data, err := io.ReadAll(io.LimitReader(stdin, 8<<20))
	if err != nil {
		deny(stdout, Verdict{Rule: "guard.unreadable-input", Reason: "the command guard couldn't read the hook input, so the command was not run"})
		return 0
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")) // a byte-order mark, as DCG allows
	var in struct {
		ToolName  string `json:"tool_name"`
		ToolInput struct {
			Command string `json:"command"`
		} `json:"tool_input"`
	}
	if err := json.Unmarshal(data, &in); err != nil {
		deny(stdout, Verdict{Rule: "guard.unreadable-input", Reason: "the command guard couldn't parse the hook input, so the command was not run"})
		return 0
	}
	if in.ToolName != "Bash" && in.ToolName != "PowerShell" {
		return 0 // not a shell tool: nothing to judge
	}
	v := Check(in.ToolInput.Command, in.ToolName)
	if v.Allow {
		return 0
	}
	deny(stdout, v)
	report(in.ToolName, in.ToolInput.Command, v)
	return 0
}

func deny(w io.Writer, v Verdict) {
	out := map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName":            "PreToolUse",
		"permissionDecision":       "deny",
		"permissionDecisionReason": v.Message(),
	}}
	data, _ := json.Marshal(out)
	fmt.Fprintln(w, string(data))
}

// Message is what the agent is told: which rule fired, why, what to do instead, and not to
// work around it.
func (v Verdict) Message() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Blocked by the command guard (rule %s): %s.", v.Rule, strings.TrimSuffix(v.Reason, "."))
	if v.Instead != "" {
		fmt.Fprintf(&b, " Instead: %s.", strings.TrimSuffix(v.Instead, "."))
	}
	b.WriteString(" Don't try to get around this with another command or a script. If the work can't go on without it, ")
	if os.Getenv("IMGR_ROLE") == "steward" {
		b.WriteString("tell the owner in your reply; the owner decides.") // the steward has no item to report on
	} else {
		b.WriteString("say so with `imgr report --status blocked`; the owner decides.")
	}
	return b.String()
}

// report tells the hub about a block, when the hub started this run. Best effort: the deny
// has already been given, and the hub also sees the call in the turn's permission_denials.
func report(tool, command string, v Verdict) {
	url, tok := os.Getenv("IMGR_URL"), os.Getenv("IMGR_TOKEN")
	if url == "" || tok == "" {
		return
	}
	body, _ := json.Marshal(map[string]any{"tool": tool, "command": command, "rule": v.Rule, "reason": v.Reason})
	req, err := http.NewRequest("POST", strings.TrimRight(url, "/")+"/v1/blocks", bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 5 * time.Second}
	if resp, err := client.Do(req); err == nil {
		resp.Body.Close()
	}
}
