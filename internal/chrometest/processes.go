package chrometest

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

// A Process is one running process.
type Process struct {
	PID         int
	CommandLine string
}

func (p Process) String() string { return fmt.Sprintf("%d %s", p.PID, p.CommandLine) }

// ProcessesNaming lists the running processes whose command line contains text.  On Windows it takes
// about a second, as it asks PowerShell.
func ProcessesNaming(text string) ([]string, error) {
	processes, err := running()
	if err != nil {
		return nil, err
	}
	var naming []string
	for _, process := range processes {
		if strings.Contains(process.CommandLine, text) {
			naming = append(naming, process.String())
		}
	}
	return naming, nil
}

// PIDsNaming is the process ids of the processes ProcessesNaming lists.
func PIDsNaming(text string) ([]int, error) {
	processes, err := running()
	if err != nil {
		return nil, err
	}
	var pids []int
	for _, process := range processes {
		if strings.Contains(process.CommandLine, text) {
			pids = append(pids, process.PID)
		}
	}
	return pids, nil
}

// KillNaming kills the processes ProcessesNaming lists: a cleanup for a spec that failed.
func KillNaming(text string) {
	processes, _ := running()
	for _, process := range processes {
		if text == "" || process.PID == os.Getpid() || !strings.Contains(process.CommandLine, text) {
			continue
		}
		if found, err := os.FindProcess(process.PID); err == nil {
			_ = found.Kill()
		}
	}
}

func running() ([]Process, error) {
	if runtime.GOOS == "windows" {
		return runningOnWindows()
	}
	out, err := exec.Command("ps", "-ax", "-ww", "-o", "pid=,command=").Output()
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}
	var processes []Process
	for line := range strings.SplitSeq(string(out), "\n") {
		pidText, commandLine, _ := strings.Cut(strings.TrimSpace(line), " ")
		if pid, err := strconv.Atoi(pidText); err == nil {
			processes = append(processes, Process{PID: pid, CommandLine: strings.TrimSpace(commandLine)})
		}
	}
	return processes, nil
}

func runningOnWindows() ([]Process, error) {
	out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command",
		"[Console]::OutputEncoding = [Text.Encoding]::UTF8; Get-CimInstance Win32_Process | Select-Object ProcessId, CommandLine | ConvertTo-Json -Compress").Output()
	if err != nil {
		return nil, fmt.Errorf("powershell: %w", err)
	}
	var listed []struct {
		ProcessId   int
		CommandLine string // null, so "", for a process we may not ask about
	}
	if err := json.Unmarshal(out, &listed); err != nil {
		return nil, fmt.Errorf("powershell's process list: %w", err)
	}
	processes := make([]Process, len(listed))
	for i, process := range listed {
		processes[i] = Process{PID: process.ProcessId, CommandLine: process.CommandLine}
	}
	return processes, nil
}
