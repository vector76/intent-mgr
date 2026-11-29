//go:build !windows

package hub

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

// Off Windows (the hub runs on Windows, see job_windows.go) a run is started in a process
// group of its own, and when it ends the hub ends what is still in that group (R-8KPS,
// W-C4D4). A group is weaker than a job: a process that starts a new session or group of
// its own (a daemon, setsid) leaves it, and the hub's runs don't end with the hub as they
// do on Windows. Where /proc lists processes (Linux) the run's log names what was ended.
// A steward's turn (own false) has its group left alone when it ends, so what it starts
// keeps running (R-QD62).
type runJob struct{}

func newRunJob() (*runJob, error) { return &runJob{}, nil }

// prepare starts cmd in a process group of its own, whose ID is its process ID.
func (j *runJob) prepare(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

func (j *runJob) adopt(p *os.Process, own bool) (*procJob, error) {
	return &procJob{pgid: p.Pid, keep: !own}, nil
}
func (j *runJob) close() {}

// procJob is one run's process group.
type procJob struct {
	pgid  int
	keep  bool // a steward's turn: its group isn't ended, only its own process
	once  sync.Once
	ended []string
}

// exited is nil: off Windows the hub learns the run's process has ended from its own wait.
func (pj *procJob) exited() <-chan struct{} { return nil }

// end ends every process still in the run's group and returns those other than the run's
// own process, named where /proc says what they are.
func (pj *procJob) end() []string {
	pj.once.Do(func() {
		if pj.keep {
			return
		}
		listed, ok := groupMembers(pj.pgid)
		for _, m := range listed {
			if m != "" {
				pj.ended = append(pj.ended, m)
			}
		}
		// With /proc, signal the group only if it still has members, so a group ID that no
		// longer exists is never signalled.
		if !ok || len(listed) > 0 {
			_ = syscall.Kill(-pj.pgid, syscall.SIGKILL)
		}
	})
	return pj.ended
}

// groupMembers lists the processes in group pgid from /proc: "" for the group's leader (the
// run's own process), "name (PID n)" for the others. ok is false where /proc can't say.
func groupMembers(pgid int) (members []string, ok bool) {
	dirs, err := os.ReadDir("/proc")
	if err != nil {
		return nil, false
	}
	for _, d := range dirs {
		pid, err := strconv.Atoi(d.Name())
		if err != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join("/proc", d.Name(), "stat"))
		if err != nil {
			continue
		}
		// pid (comm) state ppid pgrp ...; comm may hold spaces and parentheses.
		s := string(data)
		open, close := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
		if open < 0 || close < open {
			continue
		}
		f := strings.Fields(s[close+1:])
		if len(f) < 3 || f[2] != strconv.Itoa(pgid) {
			continue
		}
		if pid == pgid {
			members = append(members, "")
		} else {
			members = append(members, fmt.Sprintf("%s (PID %d)", s[open+1:close], pid))
		}
	}
	return members, true
}
