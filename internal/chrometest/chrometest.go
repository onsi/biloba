// Package chrometest helps specs launch stand-ins for Chrome and look for the processes a launch
// leaves behind, on every platform.  Only test files import it.
package chrometest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// SilentChild is the first argument of the child a silent stand-in leaves running.
const SilentChild = "biloba-silent-child"

// standInVar names the directory a stand-in reads its behavior from and records its launches in.
const standInVar = "BILOBA_TEST_CHROME_STAND_IN"

// A StandIn takes Chrome's place in a launch.
type StandIn struct {
	// Path is what to launch.  It is the test binary itself, since a shell script does not run on
	// Windows: importing this package is what makes it act the part.
	Path string
	dir  string
}

// Silent is a Chrome that starts a child holding stdout and never prints a DevTools line, the shape of
// Chrome's fork child deadlocking before it execs.  The child's command line keeps every argument
// Chrome got.  When real is not empty, every launch after the first runs it instead.  setenv is the
// spec's GinkgoT().Setenv, and dir a temporary directory of its own.
func Silent(dir string, setenv func(name, value string), real string) (StandIn, error) {
	return newStandIn(dir, setenv, "silent\n"+real)
}

// Exiting is a Chrome that prints "bad flag" and exits with status 1.
func Exiting(dir string, setenv func(name, value string)) (StandIn, error) {
	return newStandIn(dir, setenv, "exiting\n")
}

func newStandIn(dir string, setenv func(name, value string), behavior string) (StandIn, error) {
	self, err := os.Executable()
	if err != nil {
		return StandIn{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, "behavior"), []byte(behavior), 0o644); err != nil {
		return StandIn{}, err
	}
	setenv(standInVar, dir)
	return StandIn{Path: self, dir: dir}, nil
}

// Profiles lists the profile directory of each launch so far.
func (s StandIn) Profiles() []string {
	contents, _ := os.ReadFile(filepath.Join(s.dir, "profiles"))
	return strings.Split(strings.TrimSuffix(string(contents), "\n"), "\n")[:strings.Count(string(contents), "\n")]
}

func init() {
	if dir := os.Getenv(standInVar); dir != "" {
		actAsChrome(dir)
	}
}

func actAsChrome(dir string) {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == SilentChild {
		time.Sleep(2 * time.Minute) // rather than forever, in case a failing spec leaves it behind
		os.Exit(0)
	}
	profiles, err := os.OpenFile(filepath.Join(dir, "profiles"), os.O_APPEND|os.O_CREATE|os.O_RDWR, 0o644)
	exitOn(err)
	before, err := profiles.Stat()
	exitOn(err)
	for _, arg := range args {
		if profile, ok := strings.CutPrefix(arg, "--user-data-dir="); ok {
			_, err = profiles.WriteString(profile + "\n")
			exitOn(err)
		}
	}
	exitOn(profiles.Close())
	behavior, err := os.ReadFile(filepath.Join(dir, "behavior"))
	exitOn(err)
	kind, real, _ := strings.Cut(string(behavior), "\n")
	if kind == "exiting" {
		os.Stdout.WriteString("bad flag\n")
		os.Exit(1)
	}
	if real != "" && before.Size() > 0 {
		_ = syscall.Exec(real, append([]string{real}, args...), os.Environ())
		exitOn(command(real, args...).Run()) // Windows has no exec
		os.Exit(0)
	}
	self, err := os.Executable()
	exitOn(err)
	exitOn(command(self, append([]string{SilentChild}, args...)...).Run())
	os.Exit(0)
}

func command(path string, args ...string) *exec.Cmd {
	cmd := exec.Command(path, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd
}

func exitOn(err error) {
	if err != nil {
		os.Stderr.WriteString("Chrome stand-in: " + err.Error() + "\n")
		os.Exit(1)
	}
}
