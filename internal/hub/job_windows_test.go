//go:build windows

package hub

import (
	"bufio"
	"os"
	"os/exec"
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
	if err := j.adopt(cmd.Process); err != nil {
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
