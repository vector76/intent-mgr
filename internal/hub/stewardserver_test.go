//go:build windows

package hub

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The test binary as a steward that starts a server in the background and ends its turn,
// and as that server (selected by FAKECLAUDE_MODE stewardserver and IMGR_SERVE; init runs
// before TestMain).
func init() {
	if os.Getenv("IMGR_SERVE") != "" {
		os.Exit(fakeServer())
	}
	if os.Getenv("FAKECLAUDE_MODE") == "stewardserver" && os.Getenv("IMGR_ROLE") == "steward" {
		os.Exit(fakeServingSteward())
	}
}

// fakeServer answers "ok" on a port of its own, which it writes to a file, for two minutes.
func fakeServer() int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 3
	}
	dir := os.Getenv("FAKECLAUDE_OUT")
	os.WriteFile(filepath.Join(dir, "server-port.tmp"), []byte(strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)), 0o600)
	os.Rename(filepath.Join(dir, "server-port.tmp"), filepath.Join(dir, "server-port"))
	go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	time.Sleep(2 * time.Minute)
	return 0
}

// fakeServingSteward starts the server and leaves it running. The server inherits the turn's
// own output, as a background process can, so it holds that open after the turn has ended.
func fakeServingSteward() int {
	session := ""
	for i, a := range os.Args {
		if (a == "--session-id" || a == "--resume") && i+1 < len(os.Args) {
			session = os.Args[i+1]
		}
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 1<<20)
	if !in.Scan() {
		return 3
	}
	emit(map[string]any{"type": "system", "subtype": "init", "permissionMode": "auto", "session_id": session, "model": "fake", "claude_code_version": "0.0.0"})
	os.WriteFile(filepath.Join(os.Getenv("FAKECLAUDE_OUT"), fmt.Sprintf("steward-%d.txt", time.Now().UnixNano())), in.Bytes(), 0o600)
	reply := "Nothing to start."
	if strings.Contains(in.Text(), "start the server") {
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), "IMGR_SERVE=1")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Start(); err != nil {
			reply = "couldn't start it: " + err.Error()
		} else {
			dir := os.Getenv("FAKECLAUDE_OUT")
			os.WriteFile(filepath.Join(dir, "server-pid.tmp"), []byte(strconv.Itoa(cmd.Process.Pid)), 0o600)
			os.Rename(filepath.Join(dir, "server-pid.tmp"), filepath.Join(dir, "server-pid"))
			reply = "The server is running."
		}
	}
	emit(map[string]any{"type": "result", "subtype": "success", "result": reply, "session_id": session})
	for in.Scan() {
	}
	return 0
}

// A server the steward starts in its turn keeps running, and answering, after the turn has
// ended, even though it holds the turn's output open; it ends when the hub stops (R-QD62,
// W-ZGYF). What a worker's run starts is still ended with the run (TestHubEndsWhatARunLeftRunning).
func TestStewardServerOutlivesItsTurn(t *testing.T) {
	if _, err := exec.LookPath(findPython()); err != nil {
		t.Skip("python is needed for the intent-kit stubs")
	}
	out := t.TempDir()
	t.Setenv("FAKECLAUDE_MODE", "stewardserver")
	t.Setenv("FAKECLAUDE_OUT", out)
	h, err := New(Config{Dir: t.TempDir(), Addr: "127.0.0.1:0", MaxWorkers: 2, Model: "fake",
		Claude: os.Args[0], Imgr: os.Args[0], RunTimeout: 30 * time.Second, ForceGuard: true})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := h.Start()
	if err != nil {
		t.Fatal(err)
	}
	var stop sync.Once
	stopHub := func() { stop.Do(func() { srv.Close(); h.Stop() }) }
	t.Cleanup(stopHub)
	th := &testHub{h, t, out}

	th.must("POST", "/v1/projects", map[string]any{"path": makeProject(t, false), "name": "notes"})
	sent := th.must("POST", "/v1/chat", map[string]any{"project": "notes", "text": "Please start the server."})
	if r := th.waitReply(strings.Fields(sent)[0]); !strings.Contains(r, "The server is running.") {
		t.Fatalf("the steward's reply: %s", r)
	}
	pid, err := strconv.Atoi(th.waitFile("server-pid"))
	if err != nil {
		t.Fatal(err)
	}
	port := th.waitFile("server-port")

	// The turn ends, though the server holds its output open.
	deadline := time.Now().Add(20 * time.Second)
	for {
		h.mu.Lock()
		n := len(h.procs)
		h.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the steward's turn never ended while its server held its output open")
		}
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(time.Second) // past anything the turn's end would have done
	if !running(pid) {
		t.Fatalf("the server the steward started (PID %d) was ended with its turn", pid)
	}
	resp, err := http.Get("http://127.0.0.1:" + port + "/")
	if err != nil {
		t.Fatalf("the server doesn't answer after the turn: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "ok" {
		t.Fatalf("the server answered %q", body)
	}
	h.mu.Lock()
	var logs []string
	for _, r := range h.st.Runs {
		logs = append(logs, dataPath(h.cfg.Dir, "runs", r.Log))
	}
	h.mu.Unlock()
	for _, l := range logs {
		for _, line := range readRunLog(l) {
			if data, _ := json.Marshal(line); strings.Contains(string(data), `"_hub":"ended"`) {
				t.Errorf("the steward's run log says the hub ended what it started: %s", data)
			}
		}
	}

	stopHub()
	if !waitEnded(pid, 10*time.Second) {
		t.Errorf("the steward's server (PID %d) is still running after the hub stopped", pid)
	}
}

// The steward's packet says what it starts outlives its turn and ends with the hub, and that
// it stops such processes by their own process ID, never by name (R-QD62).
func TestStewardPacketOnWhatItStarts(t *testing.T) {
	packet := StewardPacket(&Project{ID: "notes", Name: "notes", Path: t.TempDir()}, "steward-notes")
	for _, want := range []string{"keeps running after your turn ends", "ends when the hub stops",
		"stop it by its own process ID", "Never kill processes by name"} {
		if !strings.Contains(packet, want) {
			t.Errorf("the steward's packet lacks %q", want)
		}
	}
}
