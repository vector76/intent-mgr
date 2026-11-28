//go:build windows

package hub

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

// A hub's runs never outlive it (W-VGT9, R-N8PX). Windows doesn't end a process's children
// when it ends, so every run's process is put in a Job Object the hub holds open for its
// lifetime, with JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE. When the hub ends, however it ends
// (Ctrl+C, a closed window, Task Manager's End task, taskkill without /T, a crash), Windows
// closes its last handle to the job and ends every process in it. Processes a run starts
// (shells, tools, the guard) are in the job too, since a child inherits its parent's job.
//
// A run is started suspended and resumed only once it is in the job, so it can't start
// anything outside the job first.

var (
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW         = kernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject  = kernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJobObject = kernel32.NewProc("AssignProcessToJobObject")
	procThread32First            = kernel32.NewProc("Thread32First")
	procThread32Next             = kernel32.NewProc("Thread32Next")
	procOpenThread               = kernel32.NewProc("OpenThread")
	procResumeThread             = kernel32.NewProc("ResumeThread")
)

const (
	jobObjectExtendedLimitInformation = 9
	jobObjectLimitKillOnJobClose      = 0x2000
	createSuspended                   = 0x00000004
	processSetQuota                   = 0x0100
	processTerminate                  = 0x0001
	th32csSnapThread                  = 0x00000004
	threadSuspendResume               = 0x0002
)

type jobBasicLimitInformation struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type ioCounters struct {
	ReadOperationCount, WriteOperationCount, OtherOperationCount uint64
	ReadTransferCount, WriteTransferCount, OtherTransferCount    uint64
}

type jobExtendedLimitInformation struct {
	BasicLimitInformation jobBasicLimitInformation
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

type threadEntry32 struct {
	Size           uint32
	CntUsage       uint32
	ThreadID       uint32
	OwnerProcessID uint32
	BasePri        int32
	DeltaPri       int32
	Flags          uint32
}

// runJob is the Job Object a hub puts its runs in.
type runJob struct {
	h syscall.Handle
}

// newRunJob creates the hub's job. Its handle isn't inheritable, so no run can hold the
// job open after the hub has gone.
func newRunJob() (*runJob, error) {
	r, _, err := procCreateJobObjectW.Call(0, 0)
	if r == 0 {
		return nil, fmt.Errorf("creating the job object for runs: %v", err)
	}
	h := syscall.Handle(r)
	var info jobExtendedLimitInformation
	info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnJobClose
	r, _, err = procSetInformationJobObject.Call(uintptr(h), jobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
	if r == 0 {
		syscall.CloseHandle(h)
		return nil, fmt.Errorf("setting the job object for runs to end them with the hub: %v", err)
	}
	return &runJob{h: h}, nil
}

// prepare makes cmd start suspended, so adopt can put it in the job before it runs.
func (j *runJob) prepare(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= createSuspended
}

// adopt puts a process started with prepare in the job, then lets it run. On an error the
// process is still suspended; the caller kills it.
func (j *runJob) adopt(p *os.Process) error {
	ph, err := syscall.OpenProcess(processSetQuota|processTerminate, false, uint32(p.Pid))
	if err != nil {
		return fmt.Errorf("opening the run's process: %v", err)
	}
	defer syscall.CloseHandle(ph)
	if r, _, err := procAssignProcessToJobObject.Call(uintptr(j.h), uintptr(ph)); r == 0 {
		return fmt.Errorf("putting the run in the hub's job object: %v", err)
	}
	return resumeProcess(uint32(p.Pid))
}

// resumeProcess resumes the threads of a process started suspended (it has one).
func resumeProcess(pid uint32) error {
	snap, err := syscall.CreateToolhelp32Snapshot(th32csSnapThread, 0)
	if err != nil {
		return fmt.Errorf("listing the run's threads: %v", err)
	}
	defer syscall.CloseHandle(snap)
	var te threadEntry32
	te.Size = uint32(unsafe.Sizeof(te))
	resumed := 0
	r, _, err := procThread32First.Call(uintptr(snap), uintptr(unsafe.Pointer(&te)))
	for r != 0 {
		if te.OwnerProcessID == pid {
			th, _, oerr := procOpenThread.Call(threadSuspendResume, 0, uintptr(te.ThreadID))
			if th == 0 {
				return fmt.Errorf("opening the run's thread: %v", oerr)
			}
			n, _, rerr := procResumeThread.Call(th)
			syscall.CloseHandle(syscall.Handle(th))
			if int32(n) == -1 {
				return fmt.Errorf("resuming the run: %v", rerr)
			}
			resumed++
		}
		te.Size = uint32(unsafe.Sizeof(te))
		r, _, err = procThread32Next.Call(uintptr(snap), uintptr(unsafe.Pointer(&te)))
	}
	if resumed == 0 {
		return fmt.Errorf("resuming the run: no thread found (%v)", err)
	}
	return nil
}

// close closes the hub's handle to the job, which ends every process still in it.
func (j *runJob) close() {
	if j != nil && j.h != 0 {
		syscall.CloseHandle(j.h)
		j.h = 0
	}
}
