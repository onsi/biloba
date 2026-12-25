import {execFileSync} from "node:child_process";

export interface ProcessEntry {
  readonly pid: number;
  readonly ppid: number;
  /** The process group; 0 on Windows, which has none. */
  readonly pgid: number;
  readonly args: string;
}

/**
 * Every process on the machine.  On Windows this asks PowerShell and takes about a second.
 *
 * `ps -A` rather than `-e`: BSD ps (macOS) reads `-e` as "also show the environment".  `-ww` keeps
 * the command line from being truncated, which matching on it depends on.
 */
export function processTable(): ProcessEntry[] {
  if (process.platform === "win32") return windowsProcessTable();
  return execFileSync("ps", ["-A", "-ww", "-o", "pid=,ppid=,pgid=,args="]).toString().split("\n").flatMap((line) => {
    const fields = /^\s*(\d+)\s+(\d+)\s+(\d+)\s+(\S.*?)\s*$/.exec(line);
    if (!fields?.[4]) return [];
    return [{pid: Number(fields[1]), ppid: Number(fields[2]), pgid: Number(fields[3]), args: fields[4]}];
  });
}

function windowsProcessTable(): ProcessEntry[] {
  const listed = JSON.parse(execFileSync("powershell", ["-NoProfile", "-NonInteractive", "-Command",
    "[Console]::OutputEncoding = [Text.Encoding]::UTF8; Get-CimInstance Win32_Process | " +
    "Select-Object ProcessId, ParentProcessId, CommandLine, @{n='Started';e={$_.CreationDate.ToFileTimeUtc()}} | ConvertTo-Json -Compress",
  ], {maxBuffer: 16 * 1024 * 1024}).toString()) as {ProcessId: number; ParentProcessId: number; CommandLine: string | null; Started: number | null}[];
  const started = new Map(listed.map((entry) => [entry.ProcessId, entry.Started ?? 0]));
  return listed.map((entry) => ({
    pid: entry.ProcessId,
    // Windows keeps the id of a parent that has exited, and may give that id to a new process.  A
    // parent younger than its child is such a stranger.
    ppid: (started.get(entry.ParentProcessId) ?? 0) <= (entry.Started ?? 0) ? entry.ParentProcessId : 0,
    pgid: 0,
    args: entry.CommandLine ?? "",
  }));
}

/**
 * The Chrome processes a bilobad started - and only those.
 *
 * The scoping is the whole point of this helper, because the crash suite SIGKILLs what it finds.  A
 * `pgrep -f chrome-headless-shell` would sweep the entire machine and take out a developer's own
 * browser, a concurrent `make test`, or another checkout's suite.  The client spawns bilobad detached
 * (browser-manager.ts), so on macOS and Linux it leads a process group of its own and every process
 * Chrome forks beneath it inherits that group id - which turns bilobad's pid into an exact, per-run
 * boundary.  It is the same boundary the client uses to stop the browser (`process.kill(-pid)`), and
 * unlike a parent-walk it still holds for a renderer that has been reparented away from its zygote.
 * Windows has no process groups to ask about, but nothing is reparented there either, so there the
 * boundary is bilobad's descendants.  bilobad itself is excluded: the crash suite kills Chrome, not
 * the daemon that is supposed to notice.
 */
export function chromeProcessesOf(daemonPid: number): ProcessEntry[] {
  const table = processTable();
  if (process.platform !== "win32") return table.filter((entry) => entry.pgid === daemonPid && entry.pid !== daemonPid);
  const found: ProcessEntry[] = [];
  for (let parents = [daemonPid]; parents.length > 0;) {
    const children = table.filter((entry) => parents.includes(entry.ppid) && entry.pid !== entry.ppid);
    found.push(...children);
    parents = children.map((entry) => entry.pid);
  }
  // Each Chrome has a conhost.exe: chrome-headless-shell is a console program.
  return found.filter((entry) => !/\\conhost\.exe\b/i.test(entry.args));
}

/** Chrome's browser processes: the ones that are not a `--type=` helper. */
export function chromeBrowserProcessesOf(daemonPid: number): ProcessEntry[] {
  return chromeProcessesOf(daemonPid).filter((entry) => !entry.args.includes("--type="));
}
