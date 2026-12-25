//go:build windows

package engine_test

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"github.com/chromedp/chromedp"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"golang.org/x/sys/windows"

	"github.com/onsi/biloba/engine"
	"github.com/onsi/biloba/internal/chrometest"
)

// launcherVar turns this test binary into a program that launches the Chrome it names, prints its
// profile directory, and waits to be killed.  launcherModifiesCmdVar has it pass a ModifyCmdFunc.
const (
	launcherVar            = "BILOBA_TEST_LAUNCHER_CHROME"
	launcherModifiesCmdVar = "BILOBA_TEST_LAUNCHER_MODIFIES_CMD"
)

func init() {
	path := os.Getenv(launcherVar)
	if path == "" {
		return
	}
	allocator := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(path))
	if os.Getenv(launcherModifiesCmdVar) != "" {
		allocator = append(allocator, chromedp.ModifyCmdFunc(func(*exec.Cmd) {}))
	}
	launched, err := engine.LaunchChrome(context.Background(), engine.LaunchOptions{ProfilePrefix: "biloba-engine-profile-", Allocator: allocator, Start: engine.PingContext, Logf: func(format string, args ...any) {
		fmt.Fprintf(os.Stderr, "launcher: "+format+"\n", args...)
	}})
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	fmt.Println(launched.Profile)
	time.Sleep(2 * time.Minute) // rather than forever, in case a failing spec leaves it behind
	os.Exit(0)
}

var _ = Describe("a launcher that is killed on Windows", func() {
	DescribeTable("takes its Chrome with it", func(ctx SpecContext, environment ...string) {
		self, err := os.Executable()
		Expect(err).NotTo(HaveOccurred())
		launcher := exec.CommandContext(ctx, self)
		launcher.Env = append(append(os.Environ(), launcherVar+"="+chromePath()), environment...)
		launcher.Stderr = GinkgoWriter
		stdout, err := launcher.StdoutPipe()
		Expect(err).NotTo(HaveOccurred())
		Expect(launcher.Start()).To(Succeed())
		DeferCleanup(func() { _ = launcher.Process.Kill() })
		profile, err := bufio.NewReader(stdout).ReadString('\n')
		Expect(err).NotTo(HaveOccurred())
		profile = strings.TrimSpace(profile)
		Expect(profile).To(BeADirectory())
		DeferCleanup(func() {
			chrometest.KillNaming(profile)
			// Nothing is left to remove the profile of a launcher that was killed.
			Eventually(os.RemoveAll).WithArguments(profile).WithTimeout(5 * time.Second).Should(Succeed())
		})
		chrome, err := chrometest.PIDsNaming(profile)
		Expect(err).NotTo(HaveOccurred())
		Expect(chrome).NotTo(BeEmpty())
		// Windows says when a process has ended through a handle to it.  Listing the processes again
		// instead would take PowerShell seconds on a busy machine, longer than Chrome takes to end.
		handles := map[int]windows.Handle{}
		for _, pid := range chrome {
			handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
			if err == windows.ERROR_INVALID_PARAMETER {
				continue // it has ended since it was listed
			}
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(func() { _ = windows.CloseHandle(handle) })
			handles[pid] = handle
		}
		Expect(handles).NotTo(BeEmpty())

		Expect(launcher.Process.Kill()).To(Succeed()) // TerminateProcess: the launcher gets to clean up nothing

		killed := time.Now()
		for pid, handle := range handles {
			event, err := windows.WaitForSingleObject(handle, uint32(max(0, 5*time.Second-time.Since(killed)).Milliseconds()))
			Expect(err).NotTo(HaveOccurred())
			Expect(event).To(BeEquivalentTo(windows.WAIT_OBJECT_0), "Chrome process %d is still running %s after its launcher was killed", pid, time.Since(killed))
		}
		GinkgoWriter.Printf("%d Chrome processes ended within %s of the kill\n", len(handles), time.Since(killed))
	},
		Entry("when Biloba starts Chrome in its job"),
		Entry("when the caller's own ModifyCmdFunc replaces Biloba's", launcherModifiesCmdVar+"=1"),
	)
})

var _ = Describe("a session's download directory on Windows", func() {
	It("is removed on Close even when a file in it stays open for a moment, as Chrome's can", func(ctx SpecContext) {
		session, err := browser.OpenSession(ctx)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(session.Close)
		dir := engine.SessionDownloadDirForTest(session)
		path, err := windows.UTF16PtrFromString(filepath.Join(dir, "held"))
		Expect(err).NotTo(HaveOccurred())
		file, err := windows.CreateFile(path, windows.GENERIC_WRITE, 0, nil, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
		Expect(err).NotTo(HaveOccurred())
		release := time.AfterFunc(300*time.Millisecond, func() { _ = windows.CloseHandle(file) })
		DeferCleanup(release.Stop)
		Expect(os.RemoveAll(dir)).NotTo(Succeed(), "Windows does not remove a file that is open")

		Expect(session.Close()).To(Succeed())

		Expect(dir).NotTo(BeADirectory())
	})
})

// failedSignIns is Windows' count of failed sign-ins to the current user's account, which locks the
// account when it gets high enough.  The Security event log lists each one, but takes an administrator
// to read.
func failedSignIns() (uint32, error) {
	// USER_INFO_2, which x/sys/windows does not define.
	type userInfo struct {
		Name, Password                                               *uint16
		PasswordAge, Privilege                                       uint32
		HomeDir, Comment                                             *uint16
		Flags                                                        uint32
		ScriptPath                                                   *uint16
		AuthFlags                                                    uint32
		FullName, UserComment, Parameters, Workstations              *uint16
		LastLogon, LastLogoff, AccountExpires, MaxStorage, WeekUnits uint32
		LogonHours                                                   *byte
		BadPasswordCount, LogonCount                                 uint32
	}
	name, err := windows.UTF16PtrFromString(os.Getenv("USERNAME"))
	if err != nil {
		return 0, err
	}
	var buffer *byte
	if err := windows.NetUserGetInfo(nil, name, 2, &buffer); err != nil {
		return 0, err
	}
	defer func() { _ = windows.NetApiBufferFree(buffer) }()
	return (*userInfo)(unsafe.Pointer(buffer)).BadPasswordCount, nil
}

var _ = Describe("launching full Chrome on Windows", func() {
	It("does not try to sign in to Windows as the current user, which could lock them out", func(ctx SpecContext) {
		before, err := failedSignIns()
		if err != nil {
			Skip("this user has no account on this machine for Windows to count failed sign-ins to: " + err.Error())
		}
		chrome, err := engine.StartBrowser(ctx, engine.BrowserConfig{Mode: engine.ChromeModeHeadless})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(chrome.Close)
		session, err := chrome.OpenSession(ctx)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(session.Close)
		Expect(session.Navigate(ctx, server.URL)).To(Succeed())

		// Chrome tries it as it starts.  The count only goes down when Windows resets it.
		Consistently(failedSignIns).WithTimeout(time.Second).Should(BeNumerically("<=", before))
	})
})
