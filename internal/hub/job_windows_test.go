//go:build windows

package hub

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The job helper: run as a child of the test with IMGR_JOB_HELPER set, it starts a
// grandchild (itself again), prints the grandchild's process ID and waits to be killed.
func TestJobHelper(t *testing.T) {
	switch os.Getenv("IMGR_JOB_HELPER") {
	case "child":
		gc := exec.Command(os.Args[0], "-test.run=^TestJobHelper$")
		gc.Env = append(os.Environ(), "IMGR_JOB_HELPER=grandchild")
		if err := gc.Start(); err != nil {
			os.Exit(3)
		}
		os.Stdout.WriteString(strconv.Itoa(gc.Process.Pid) + "\n")
		time.Sleep(2 * time.Minute)
		os.Exit(0)
	case "grandchild":
		time.Sleep(2 * time.Minute)
		os.Exit(0)
	}
}

// A process started in the hub's job, and what it starts, end when the job is closed:
// what happens to a hub's runs however the hub ends (W-VGT9).
func TestJobEndsRunsWhenClosed(t *testing.T) {
	j, err := newRunJob()
	if err != nil {
		t.Fatal(err)
	}
	defer j.close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestJobHelper$")
	cmd.Env = append(os.Environ(), "IMGR_JOB_HELPER=child")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	j.prepare(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := j.adopt(cmd.Process, true); err != nil {
		_ = cmd.Process.Kill()
		t.Fatal(err)
	}
	// The child runs once adopted: it starts the grandchild and says which it is.
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		_ = cmd.Process.Kill()
		t.Fatalf("reading the grandchild's ID: %v", err)
	}
	gpid, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		_ = cmd.Process.Kill()
		t.Fatalf("grandchild ID %q: %v", line, err)
	}
	gh, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, uint32(gpid))
	if err != nil {
		_ = cmd.Process.Kill()
		t.Fatalf("opening the grandchild: %v", err)
	}
	defer syscall.CloseHandle(gh)
	if ev, _ := syscall.WaitForSingleObject(gh, 0); ev != syscall.WAIT_TIMEOUT {
		t.Fatalf("the grandchild ended before the job was closed (%d)", ev)
	}

	j.close()

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("the child was still running 5s after the job was closed")
	}
	if ev, _ := syscall.WaitForSingleObject(gh, 5000); ev != syscall.WAIT_OBJECT_0 {
		t.Fatalf("the grandchild was still running 5s after the job was closed (%d)", ev)
	}
}

func running(pid int) bool {
	h, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	ev, _ := syscall.WaitForSingleObject(h, 0)
	return ev == syscall.WAIT_TIMEOUT
}

func waitEnded(pid int, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if !running(pid) {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

// Whatever a worker's run starts is ended by the hub when the run ends, however it ends,
// and named in the run's log; nothing outside the run is touched: not a program the owner
// started, nor what another run that is still going started (R-8KPS, W-C4D4).
func TestHubEndsWhatARunLeftRunning(t *testing.T) {
	th := newTestHub(t, "leftover")
	owner, err := startLeftover("")
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Process.Kill()

	th.must("POST", "/v1/projects", map[string]any{"path": makeProject(t, false), "name": "notes"})
	add := func(tag string) string {
		return th.newItem(NewItem{Project: "notes", Title: "Serve it [" + tag + "]", Goal: "Start a server.",
			Checks: "it serves", Cites: []string{"R-AB12"}, Approve: true})
	}
	pidOf := func(tag string) int {
		pid, err := strconv.Atoi(th.waitFile("leftover-" + tag))
		if err != nil {
			t.Fatal(err)
		}
		return pid
	}

	slow := add("slow")
	slowPID := pidOf("slow")

	for _, c := range []struct{ tag, status string }{
		// [refuse] uses the item's one automatic continue (R-QVRA), then carries on to done
		{"done", StDone}, {"ask", StParked}, {"refuse", StDone}, {"fail", StFailed}, {"stop", StStopped},
	} {
		id := add(c.tag)
		pid := pidOf(c.tag)
		if c.tag == "stop" {
			th.must("POST", "/v1/items/"+id+"/stop", nil)
		}
		th.waitStatus(id, c.status)
		if !waitEnded(pid, 10*time.Second) {
			t.Errorf("[%s]: the program the run left running (PID %d) is still running after the run ended", c.tag, pid)
		}
		if said := th.whatRunsSaid(id); !strings.Contains(said, fmt.Sprintf("(PID %d)", pid)) {
			t.Errorf("[%s]: the run's log doesn't name what was ended:\n%s", c.tag, said)
		}
		if !running(slowPID) {
			t.Fatalf("[%s]: a run ending ended what another run, still going, had started", c.tag)
		}
		if !running(owner.Process.Pid) {
			t.Fatalf("[%s]: a run ending ended a program the owner started", c.tag)
		}
	}

	os.WriteFile(filepath.Join(th.out, "go-slow"), nil, 0o600)
	th.waitStatus(slow, StDone)
	if !waitEnded(slowPID, 10*time.Second) {
		t.Errorf("the slow run's program (PID %d) is still running after its run ended", slowPID)
	}
	if !running(owner.Process.Pid) {
		t.Errorf("the owner's program was ended")
	}
}
