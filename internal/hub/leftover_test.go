package hub

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// startLeftover starts a program that runs for two minutes, as a worker's background server
// would; its process ID is written to name in the test's output folder.
func startLeftover(name string) (*exec.Cmd, error) {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "IMGR_LEFTOVER=1")
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	if dir := os.Getenv("FAKECLAUDE_OUT"); dir != "" && name != "" {
		os.WriteFile(filepath.Join(dir, name+".tmp"), []byte(strconv.Itoa(cmd.Process.Pid)), 0o600)
		os.Rename(filepath.Join(dir, name+".tmp"), filepath.Join(dir, name))
	}
	return cmd, nil
}

// fakeLeftover is a worker's turn that starts a program and leaves it running, then ends in
// the way its item's title says: [done], [ask], [refuse], [fail], [stop] (runs until the owner
// stops it) or [slow] (ends once the test says so).
func fakeLeftover(content string, resume bool, say func(string)) []any {
	tag := ""
	for _, t := range []string{"done", "ask", "refuse", "fail", "stop", "slow"} {
		if strings.Contains(content, "["+t+"]") {
			tag = t
		}
	}
	if resume || tag == "" {
		say(client("report", "--status", "done", "Carried on."))
		return nil
	}
	if _, err := startLeftover("leftover-" + tag); err != nil {
		say("couldn't start the program: " + err.Error())
	}
	switch tag {
	case "ask":
		say(client("ask", "Shall I go on?"))
	case "refuse":
		emit(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "id": "t1", "name": "Bash", "input": map[string]any{"command": "rm -rf data"}}}}})
		emit(map[string]any{"type": "system", "subtype": "permission_denied", "tool_use_id": "t1", "decision_reason_type": "classifier", "decision_reason": "deletes data"})
		return []any{map[string]any{"tool_use_id": "t1", "tool_name": "Bash", "tool_input": map[string]any{"command": "rm -rf data"}}}
	case "fail":
		say(client("report", "--status", "failed", "It can't be done as asked."))
	case "stop":
		time.Sleep(25 * time.Second) // the owner stops it before this ends
	case "slow":
		for i := 0; i < 500; i++ {
			if _, err := os.Stat(filepath.Join(os.Getenv("FAKECLAUDE_OUT"), "go-slow")); err == nil {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		say(client("report", "--status", "done", "Slow, but done."))
	default:
		say(client("report", "--status", "done", "Done; I left the server running."))
	}
	return nil
}

// whatRunsSaid is the item's history and its runs' logs, as the UI shows them.
func (th *testHub) whatRunsSaid(id string) string {
	var b strings.Builder
	b.WriteString(th.history(id))
	th.mu.Lock()
	var logs []string
	for _, r := range th.st.Runs {
		if r.Item == id && r.Log != "" {
			logs = append(logs, dataPath(th.cfg.Dir, "runs", r.Log))
		}
	}
	th.mu.Unlock()
	for _, l := range logs {
		for _, line := range readRunLog(l) {
			b.WriteString(fmt.Sprint(line) + "\n")
		}
	}
	return b.String()
}

// A worker's packet says the hub ends what it starts, to stop anything earlier only by its
// own process ID, and never to kill processes by name (R-8KPS).
func TestPacketLeavesCleanupToTheHub(t *testing.T) {
	p := &Project{ID: "notes", Path: t.TempDir()}
	packet := Packet(p, &Item{ID: "W-TEST", Title: "Serve it", Goal: "Start a server."}, "amber-heron")
	for _, want := range []string{"is ended by the hub when your run ends", "needn't clean up",
		"by the process ID of what you started", "Never kill processes by name"} {
		if !strings.Contains(packet, want) {
			t.Errorf("the packet lacks %q", want)
		}
	}
}
