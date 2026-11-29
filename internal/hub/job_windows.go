//go:build windows

package hub

import (
	"fmt"
	"os"
	"os/exec"
	"sync"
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
//
// Each run also has a job of its own, nested inside the hub's (R-8KPS, W-C4D4), so
// everything the run starts, however deep, is in that run's job and no other run's. When
// the run's own process ends (or the hub ends the run), the hub lists what is still in the
// run's job, ends it all and names it in the run's log. Nothing outside the run's job is
// touched: the owner's programs, the hub, the steward and other runs are in other jobs or
// none.
//
// A steward's turn is the exception (R-QD62, W-ZGYF): it is put in the hub's job only, with
// no job of its own, so what it starts (a server the owner asked for) keeps running after the
// turn ends, and still ends when the hub does.

var (
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW         = kernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject  = kernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJobObject = kernel32.NewProc("AssignProcessToJobObject")
	procThread32First            = kernel32.NewProc("Thread32First")
	procThread32Next             = kernel32.NewProc("Thread32Next")
	procOpenThread               = kernel32.NewProc("OpenThread")
	procResumeThread             = kernel32.NewProc("ResumeThread")
	procQueryInformationJob      = kernel32.NewProc("QueryInformationJobObject")
	procTerminateJobObject       = kernel32.NewProc("TerminateJobObject")
)

const (
	jobObjectBasicProcessIDList       = 3
	jobObjectExtendedLimitInformation = 9
	jobObjectLimitKillOnJobClose      = 0x2000
	createSuspended                   = 0x00000004
	processSetQuota                   = 0x0100
	processTerminate                  = 0x0001
	th32csSnapThread                  = 0x00000004
	threadSuspendResume               = 0x0002
	th32csSnapProcess                 = 0x00000002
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
	h, err := newKillOnCloseJob()
	if err != nil {
		return nil, fmt.Errorf("creating the job object for runs: %v", err)
	}
	return &runJob{h: h}, nil
}

// newKillOnCloseJob creates a job that ends every process in it when its last handle closes.
func newKillOnCloseJob() (syscall.Handle, error) {
	r, _, err := procCreateJobObjectW.Call(0, 0)
	if r == 0 {
		return 0, err
	}
	h := syscall.Handle(r)
	var info jobExtendedLimitInformation
	info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnJobClose
	r, _, err = procSetInformationJobObject.Call(uintptr(h), jobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
	if r == 0 {
		syscall.CloseHandle(h)
		return 0, fmt.Errorf("setting it to end its processes when closed: %v", err)
	}
	return h, nil
}

// prepare makes cmd start suspended, so adopt can put it in the job before it runs.
func (j *runJob) prepare(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= createSuspended
}

// adopt puts a process started with prepare in the hub's job and, when own is set, in a job
// of its own nested inside it, then lets it run. Without one (a steward's turn) what it starts
// outlives the run and ends with the hub. On an error the process is still suspended; the
// caller kills it.
func (j *runJob) adopt(p *os.Process, own bool) (*procJob, error) {
	ph, err := syscall.OpenProcess(processSetQuota|processTerminate|syscall.SYNCHRONIZE, false, uint32(p.Pid))
	if err != nil {
		return nil, fmt.Errorf("opening the run's process: %v", err)
	}
	if r, _, err := procAssignProcessToJobObject.Call(uintptr(j.h), uintptr(ph)); r == 0 {
		syscall.CloseHandle(ph)
		return nil, fmt.Errorf("putting the run in the hub's job object: %v", err)
	}
	// The run's own job: assigning a process that is already in the hub's job nests it
	// there, so the hub's job still ends it with the hub.
	var rh syscall.Handle
	if own {
		if rh, err = ownJob(ph); err != nil {
			syscall.CloseHandle(ph)
			return nil, err
		}
	}
	pj := &procJob{h: rh, main: uint32(p.Pid), exit: make(chan struct{})}
	if err := resumeProcess(uint32(p.Pid)); err != nil {
		syscall.CloseHandle(ph)
		pj.end()
		return nil, err
	}
	go func() { // the run's own process ending is the run ending
		syscall.WaitForSingleObject(ph, syscall.INFINITE)
		syscall.CloseHandle(ph)
		close(pj.exit)
	}()
	return pj, nil
}

// ownJob creates a run's own job, nested in the hub's, and puts the run's process in it.
func ownJob(ph syscall.Handle) (syscall.Handle, error) {
	rh, err := newKillOnCloseJob()
	if err != nil {
		return 0, fmt.Errorf("creating the run's job object: %v", err)
	}
	if r, _, err := procAssignProcessToJobObject.Call(uintptr(rh), uintptr(ph)); r == 0 {
		syscall.CloseHandle(rh)
		return 0, fmt.Errorf("putting the run in its own job object: %v", err)
	}
	return rh, nil
}

// procJob is one run's own job: the run's process and everything it starts. h is 0 for a run
// without a job of its own (a steward's turn): it only says when the run's process has ended.
type procJob struct {
	h     syscall.Handle
	main  uint32        // the run's own process
	exit  chan struct{} // closed when the run's own process has ended
	once  sync.Once
	ended []string
}

// exited is closed when the run's own process has ended.
func (pj *procJob) exited() <-chan struct{} { return pj.exit }

// end ends every process still in the run's job and returns the ones other than the run's
// own process, named for the run's log. Only the first call does anything; later calls
// return what it ended. A run without a job of its own has nothing ended.
func (pj *procJob) end() []string {
	pj.once.Do(func() {
		if pj.h == 0 {
			return
		}
		names := processNames()
		for _, pid := range pj.pids() {
			if pid != pj.main {
				pj.ended = append(pj.ended, describeProcess(names, pid))
			}
		}
		procTerminateJobObject.Call(uintptr(pj.h), 1)
		syscall.CloseHandle(pj.h) // the job ends anything that slipped in after the list, as it closes
		pj.h = 0
	})
	return pj.ended
}

// pids lists the processes in the run's job.
func (pj *procJob) pids() []uint32 {
	var list struct {
		Assigned, InList uint32
		IDs              [4096]uintptr
	}
	r, _, _ := procQueryInformationJob.Call(uintptr(pj.h), jobObjectBasicProcessIDList,
		uintptr(unsafe.Pointer(&list)), unsafe.Sizeof(list), 0)
	if r == 0 {
		return nil
	}
	out := make([]uint32, 0, list.InList)
	for _, id := range list.IDs[:list.InList] {
		out = append(out, uint32(id))
	}
	return out
}

// processNames maps process IDs to their program names, from a snapshot of all processes.
func processNames() map[uint32]string {
	names := map[uint32]string{}
	snap, err := syscall.CreateToolhelp32Snapshot(th32csSnapProcess, 0)
	if err != nil {
		return names
	}
	defer syscall.CloseHandle(snap)
	var pe syscall.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = syscall.Process32First(snap, &pe); err == nil; err = syscall.Process32Next(snap, &pe) {
		names[pe.ProcessID] = syscall.UTF16ToString(pe.ExeFile[:])
	}
	return names
}

func describeProcess(names map[uint32]string, pid uint32) string {
	if n := names[pid]; n != "" {
		return fmt.Sprintf("%s (PID %d)", n, pid)
	}
	return fmt.Sprintf("PID %d", pid)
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
