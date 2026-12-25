// Package chrometest helps specs launch stand-ins for Chrome and look for the processes a launch
// leaves behind, on every platform.  Only test files import it.
package chrometest

import (
	"encoding/json"
	"io"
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

// Wrapping is a wrapper around the Chrome at real: every launch runs it, with the same arguments.
func Wrapping(dir string, setenv func(name, value string), real string) (StandIn, error) {
	return newStandIn(dir, setenv, "wrapping\n"+real)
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

// A Launch is one launch of a stand-in.
type Launch struct {
	Path      string   // the executable that ran: StandIn.Path, or the copy CopyTo made
	Arguments []string // without the program name
}

// Launches lists the launches so far.
func (s StandIn) Launches() []Launch {
	contents, _ := os.ReadFile(filepath.Join(s.dir, "launches"))
	var launches []Launch
	for line := range strings.Lines(string(contents)) {
		var launch Launch
		if json.Unmarshal([]byte(line), &launch) == nil { // a launch being written is not there yet
			launches = append(launches, launch)
		}
	}
	return launches
}

// Profiles lists the profile directory of each launch so far.
func (s StandIn) Profiles() []string {
	profiles := []string{}
	for _, launch := range s.Launches() {
		for _, argument := range launch.Arguments {
			if profile, ok := strings.CutPrefix(argument, "--user-data-dir="); ok {
				profiles = append(profiles, profile)
			}
		}
	}
	return profiles
}

// CopyTo copies the stand-in to path, for a spec that has to tell which of two binaries was launched.
// Launches lists the launches of both.
func (s StandIn) CopyTo(path string) error {
	from, err := os.Open(s.Path)
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(to, from); err != nil {
		to.Close()
		return err
	}
	return to.Close()
}

// IsolateCaches makes dir every per-user directory Biloba looks for a downloaded Chrome in, whatever
// the platform calls them, so a spec does not find the machine's own.  setenv is the spec's
// GinkgoT().Setenv.
func IsolateCaches(dir string, setenv func(name, value string)) {
	for _, name := range []string{"HOME", "XDG_CACHE_HOME", "USERPROFILE", "LOCALAPPDATA"} {
		setenv(name, dir)
	}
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
	self, err := os.Executable()
	exitOn(err)
	launches, err := os.OpenFile(filepath.Join(dir, "launches"), os.O_APPEND|os.O_CREATE|os.O_RDWR, 0o644)
	exitOn(err)
	before, err := launches.Stat()
	exitOn(err)
	launch, err := json.Marshal(Launch{Path: self, Arguments: args})
	exitOn(err)
	_, err = launches.Write(append(launch, '\n')) // in one write, as several can launch at once
	exitOn(err)
	exitOn(launches.Close())
	behavior, err := os.ReadFile(filepath.Join(dir, "behavior"))
	exitOn(err)
	kind, real, _ := strings.Cut(string(behavior), "\n")
	if kind == "exiting" {
		os.Stdout.WriteString("bad flag\n")
		os.Exit(1)
	}
	if kind == "wrapping" || (real != "" && before.Size() > 0) {
		_ = syscall.Exec(real, append([]string{real}, args...), os.Environ())
		exitOn(command(real, args...).Run()) // Windows has no exec
		os.Exit(0)
	}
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
