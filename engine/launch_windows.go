//go:build windows

package engine

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/chromedp/chromedp"
	"golang.org/x/sys/windows"
)

/*
chromeProcesses holds the processes one launch attempt starts in a Windows job object, which every
process Chrome starts joins too.  The job is kill-on-close and only this process holds its handle, so
Windows ends all of them when this process goes away for any reason, a TerminateProcess included.  The
profile directory is only removed by end's caller, so a terminated process leaves that behind.

Chrome starts suspended and runs only once it is in the job, so nothing it starts can escape.  The job
holds Chrome alone: the caller's other child processes are not touched.  A job this process is already
in (sshd's, a CI runner's) is no obstacle, as Windows nests them.
*/
type chromeProcesses struct {
	logf func(string, ...any)

	mu     sync.Mutex
	job    windows.Handle // 0 when Windows gave us none, and once ended
	joined bool
	ended  bool
}

func newChromeProcesses(_ string, logf func(string, ...any)) *chromeProcesses {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	c := &chromeProcesses{logf: logf}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		logf("could not create a job object, so Chrome may outlive this process: %s", err)
		return c
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		logf("could not configure Chrome's job object, so Chrome may outlive this process: %s", err)
		_ = windows.CloseHandle(job)
		return c
	}
	c.job = job
	return c
}

// allocatorOptions has chromedp start Chrome suspended, and puts it in the job before it runs.
//
// chromedp starts the exec.Cmd itself and has no hook for after that.  os/exec reads a Stdin that is
// not an *os.File on a goroutine it starts once the process exists, so the first Read is that hook.
func (c *chromeProcesses) allocatorOptions() []chromedp.ExecAllocatorOption {
	return []chromedp.ExecAllocatorOption{chromedp.ModifyCmdFunc(func(cmd *exec.Cmd) {
		if cmd.SysProcAttr == nil {
			cmd.SysProcAttr = &syscall.SysProcAttr{}
		}
		// chrome-headless-shell is a console program: started by a process that has no console, such
		// as bilobad, it would open a console window of its own.
		cmd.SysProcAttr.CreationFlags |= windows.CREATE_SUSPENDED | windows.CREATE_NO_WINDOW
		cmd.Stdin = &onFirstRead{do: func() {
			c.add(cmd.Process)
			if err := resumeProcess(uint32(cmd.Process.Pid)); err != nil {
				c.logf("could not resume Chrome: %s", err)
				_ = cmd.Process.Kill()
			}
		}}
	})}
}

// started covers a Chrome whose caller passed a chromedp.ModifyCmdFunc, which replaces ours: it joins
// the job late, and only what it starts from now on follows it in.
func (c *chromeProcesses) started(process *os.Process) {
	c.mu.Lock()
	joined := c.joined
	c.mu.Unlock()
	if !joined && process != nil {
		c.add(process)
	}
}

// add puts process in the job, or kills it when the attempt has ended already.
func (c *chromeProcesses) add(process *os.Process) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ended {
		_ = process.Kill()
		return
	}
	if c.job == 0 {
		return
	}
	var err error
	if handleErr := process.WithHandle(func(handle uintptr) {
		err = windows.AssignProcessToJobObject(c.job, windows.Handle(handle))
	}); handleErr != nil {
		err = handleErr
	}
	if err != nil {
		c.logf("could not put Chrome in its job object, so Chrome may outlive this process: %s", err)
		return
	}
	c.joined = true
}

// end kills whatever is still in the job and waits for it to be gone, whether or not Chrome started:
// everything in the job is ours.
func (c *chromeProcesses) end(bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ended = true
	if c.job == 0 {
		return
	}
	_ = windows.TerminateJobObject(c.job, 1)
	for deadline := time.Now().Add(2 * time.Second); activeProcesses(c.job) > 0 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	_ = windows.CloseHandle(c.job)
	c.job = 0
}

// activeProcesses is how many processes are in job, or 0 when Windows does not say.
func activeProcesses(job windows.Handle) uint32 {
	// JOBOBJECT_BASIC_ACCOUNTING_INFORMATION, which x/sys/windows does not define.
	var accounting struct {
		TotalUserTime, TotalKernelTime, ThisPeriodTotalUserTime, ThisPeriodTotalKernelTime int64
		TotalPageFaultCount, TotalProcesses, ActiveProcesses, TotalTerminatedProcesses     uint32
	}
	const jobObjectBasicAccountingInformation = 1
	if err := windows.QueryInformationJobObject(job, jobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&accounting)), uint32(unsafe.Sizeof(accounting)), nil); err != nil {
		return 0
	}
	return accounting.ActiveProcesses
}

// resumeProcess resumes every thread of a process created suspended.  os/exec closes the handle to the
// main thread, so the threads are looked up.
func resumeProcess(pid uint32) error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	for err = windows.Thread32First(snapshot, &entry); err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if entry.OwnerProcessID != pid {
			continue
		}
		thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
		if err != nil {
			return err
		}
		_, err = windows.ResumeThread(thread)
		_ = windows.CloseHandle(thread)
		if err != nil {
			return err
		}
	}
	if err != windows.ERROR_NO_MORE_FILES {
		return err
	}
	return nil
}

// onFirstRead is an empty reader that calls do on its first Read.
type onFirstRead struct {
	once sync.Once
	do   func()
}

func (r *onFirstRead) Read([]byte) (int, error) {
	r.once.Do(r.do)
	return 0, io.EOF
}

// prepareProfile keeps full Chrome from signing in to Windows as the current user, which counts towards
// locking them out: by default Windows 11 locks an account for ten minutes after ten failures.
//
// Chrome checks whether the user's password is blank by trying a blank one, and remembers the answer in
// the profile, so with a new profile each launch is one failed sign-in.  It only looks again when the
// password was changed after the time it remembers (CheckBlankPasswordWithPrefs, in Chromium's
// chrome/browser/password_manager/password_manager_util_win.cc).  This is that answer in advance: not
// blank, which is also what Chrome assumes when it cannot tell, as of a time no password change is
// later than.  Chrome later puts the time of the last change in its place.
func prepareProfile(profile string) error {
	const localState = `{"password_manager":{"os_password_blank":false,"os_password_last_changed":"9223372036854775807"}}`
	return os.WriteFile(filepath.Join(profile, "Local State"), []byte(localState), 0o600)
}

// removeDir removes a directory Chrome has used: a profile, or a session's downloads.  Windows does not
// remove a directory while a file in it is open, which one can be for a moment after Chrome has exited,
// so this retries.
func removeDir(dir string) {
	for deadline := time.Now().Add(5 * time.Second); os.RemoveAll(dir) != nil && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
}
