//go:build !windows

package hub

import (
	"os"
	"os/exec"
)

// runJob does nothing off Windows: the hub runs on Windows (see job_windows.go), and other
// builds keep the behaviour they had, so the code still builds and its tests pass.
type runJob struct{}

func newRunJob() (*runJob, error)         { return &runJob{}, nil }
func (j *runJob) prepare(*exec.Cmd)       {}
func (j *runJob) adopt(*os.Process) error { return nil }
func (j *runJob) close()                  {}
