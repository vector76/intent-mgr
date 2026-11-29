package hub

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// W-91NV: the permission mode is checked on every event that reports one, and a run that
// uses a tool before reporting its mode is stopped (R-PNKX, E-E79Q).

// Made-up stream-json events.
func evInit(mode string) map[string]any {
	ev := map[string]any{"type": "system", "subtype": "init", "session_id": "s", "model": "fake", "claude_code_version": "0.0.0"}
	if mode != "" {
		ev["permissionMode"] = mode
	}
	return ev
}

func evStatus(mode string) map[string]any {
	return map[string]any{"type": "system", "subtype": "status", "status": nil, "permissionMode": mode}
}

func evTool(id string) map[string]any {
	return map[string]any{"type": "assistant", "message": map[string]any{"content": []any{
		map[string]any{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": "ls"}}}}}
}

func evText(s string) map[string]any {
	return map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "text", "text": s}}}}
}

func evResult() map[string]any {
	return map[string]any{"type": "result", "subtype": "success", "result": "turn over", "session_id": "s"}
}

func TestModeCheckStreams(t *testing.T) {
	cases := []struct {
		name   string
		want   string
		stream []map[string]any
		wrong  string // the mode it should be stopped for, "" for none
		never  bool   // stopped for never reporting a mode
		at     int    // the event it should be stopped at, -1 if it runs to the end
	}{
		{"auto on every turn and resume", "auto", []map[string]any{
			evInit("auto"), evStatus("auto"), evTool("t1"), evText("hi"), evResult(),
			evInit("auto"), evTool("t2"), evStatus("auto"), evResult(), // resume
			evInit("auto"), evResult(), // another resume
		}, "", false, -1},
		{"init reports another mode mid-run", "auto", []map[string]any{
			evInit("auto"), evTool("t1"), evResult(), evInit("default"), evTool("t2"), evResult(),
		}, "default", false, 3},
		{"status reports another mode mid-run", "auto", []map[string]any{
			evInit("auto"), evTool("t1"), evStatus("acceptEdits"), evTool("t2"), evResult(),
		}, "acceptEdits", false, 2},
		{"status before init reports the fallback mode", "auto", []map[string]any{
			evStatus("default"), evInit("default"), evResult(),
		}, "default", false, 0},
		{"tool before any mode", "auto", []map[string]any{
			evText("starting"), evTool("t1"), evInit("auto"), evResult(),
		}, "", true, 1},
		{"start-up event without a mode", "auto", []map[string]any{
			evInit(""), evText("hi"), evResult(),
		}, "", true, 0},
		{"text before the mode is no tool use", "auto", []map[string]any{
			evText("thinking aloud"), evInit("auto"), evTool("t1"), evResult(),
		}, "", false, -1},
		{"audit in dontAsk", "dontAsk", []map[string]any{
			evInit("dontAsk"), evStatus("dontAsk"), evTool("t1"), evResult(), evInit("dontAsk"), evTool("t2"), evResult(),
		}, "", false, -1},
		{"audit reporting auto", "dontAsk", []map[string]any{
			evInit("dontAsk"), evTool("t1"), evStatus("auto"), evResult(),
		}, "auto", false, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := modeCheck{want: c.want}
			at := -1
			for i, ev := range c.stream {
				m.see(ev)
				if m.stop() && at < 0 {
					at = i
				}
			}
			if at != c.at || m.wrong != c.wrong || m.never != c.never {
				t.Fatalf("stopped at %d (want %d), wrong %q (want %q), never %v (want %v)", at, c.at, m.wrong, c.wrong, m.never, c.never)
			}
		})
	}
}

// The test binary as a claude that emits the streams above, through the real hub
// (selected by FAKECLAUDE_MODE perm-*; init runs before TestMain).
func init() {
	mode := os.Getenv("FAKECLAUDE_MODE")
	if !strings.HasPrefix(mode, "perm-") || os.Getenv("IMGR_ROLE") == "steward" || os.Getenv("IMGR_ROLE") == "auditor" {
		return
	}
	os.Exit(fakePermRun(mode))
}

func fakePermRun(mode string) int {
	resume := false
	for _, a := range os.Args {
		if a == "--resume" {
			resume = true
		}
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 1<<20)
	if !in.Scan() {
		return 3
	}
	kind := "start"
	if resume {
		kind = "resume"
	}
	os.WriteFile(filepath.Join(os.Getenv("FAKECLAUDE_OUT"), fmt.Sprintf("%s-%d.txt", kind, time.Now().UnixNano())), in.Bytes(), 0o600)
	say := func(s string) { emit(evText(s)) }
	switch mode {
	case "perm-midrun": // auto at start, then a status event in another mode
		emit(evInit("auto"))
		emit(evTool("t1"))
		emit(evStatus("default"))
		emit(evTool("t2"))
		time.Sleep(5 * time.Second) // the hub should stop it before this ends
		say(client("report", "--status", "done", "Done in default mode."))
	case "perm-midinit": // a resume whose start-up event reports another mode
		if !resume {
			emit(evInit("auto"))
			say(client("report", "--status", "done", "First pass."))
		} else {
			emit(evInit("bypassPermissions"))
			emit(evTool("t1"))
			time.Sleep(5 * time.Second)
			say(client("report", "--status", "done", "Reviewed."))
		}
	case "perm-never": // a tool used before any event reports the mode
		emit(evTool("t1"))
		time.Sleep(5 * time.Second)
		emit(evInit("auto"))
		say(client("report", "--status", "done", "Done."))
	case "perm-ok": // auto on every turn and the review resume, with status events
		emit(evStatus("auto"))
		emit(evInit("auto"))
		emit(evTool("t1"))
		emit(evStatus("auto"))
		if !resume {
			say(client("report", "--status", "done", "First pass."))
		} else {
			say(client("report", "--status", "done", "Reviewed: nothing to fix."))
		}
	}
	emit(evResult())
	for in.Scan() { // wait for the hub to close the input
	}
	return 0
}

func TestModeMidRunStatusIsHeld(t *testing.T) {
	th := newTestHub(t, "perm-midrun")
	id := th.addItem(makeProject(t, true))
	it := th.waitStatus(id, StHeld)
	if !strings.Contains(it.HoldReason, `permission mode "default", not auto`) {
		t.Fatalf("hold: %s", it.HoldReason)
	}
	if it.Report != "" {
		t.Fatalf("the run went on to report: %q", it.Report)
	}
}

func TestModeMidRunInitIsHeld(t *testing.T) {
	th := newTestHub(t, "perm-midinit")
	id := th.addItem(makeProject(t, true))
	it := th.waitStatus(id, StHeld)
	if !strings.Contains(it.HoldReason, `permission mode "bypassPermissions", not auto`) {
		t.Fatalf("hold: %s", it.HoldReason)
	}
	if n := len(th.messages("resume")); n != 1 {
		t.Fatalf("%d resumes", n)
	}
}

func TestModeNeverReportedIsHeld(t *testing.T) {
	th := newTestHub(t, "perm-never")
	id := th.addItem(makeProject(t, true))
	it := th.waitStatus(id, StHeld)
	if !strings.Contains(it.HoldReason, "never reported which permission mode it was in") {
		t.Fatalf("hold: %s", it.HoldReason)
	}
}

func TestModeAutoEveryTurnRunsToTheEnd(t *testing.T) {
	th := newTestHub(t, "perm-ok")
	id := th.addItem(makeProject(t, true))
	it := th.waitStatus(id, StDone)
	if it.HoldReason != "" {
		t.Fatalf("hold: %s", it.HoldReason)
	}
	if n := len(th.messages("resume")); n != 1 {
		t.Fatalf("%d resumes", n)
	}
	th.mu.Lock()
	defer th.mu.Unlock()
	audits := 0
	for _, r := range th.runsOf(id) {
		want := "auto"
		if r.Kind == "audit" { // the item's audit runs in its own mode and isn't stopped
			want = "dontAsk"
			audits++
		}
		if r.PermissionMode != want || r.Outcome == "not auto mode" {
			b, _ := json.Marshal(r)
			t.Fatalf("run: %s", b)
		}
	}
	if audits != 1 {
		t.Fatalf("%d audit runs", audits)
	}
}
