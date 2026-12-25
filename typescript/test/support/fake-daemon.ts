import type * as ChildProcess from "node:child_process";
import {readFileSync} from "node:fs";
import {chmod, writeFile} from "node:fs/promises";

/** Writes a program to `path` that stands in for bilobad: Node running `source` as CommonJS.
 *
 *  A test file that uses it needs this line, for Windows (see `spawningScripts`):
 *
 *      vi.mock("node:child_process", async (original) => (await import("./support/fake-daemon.js")).spawningScripts(await original()));
 */
export async function writeFakeDaemon(path: string, source: string): Promise<void> {
  await writeFile(path, `#!/usr/bin/env node\n${source}`);
  await chmod(path, 0o755);
}

/** node:child_process as it is, except that on Windows, which has no `#!` line, `spawn` runs a file
 *  that starts with one in Node.  The arguments and options are the caller's. */
export function spawningScripts(real: typeof ChildProcess): typeof ChildProcess {
  if (process.platform !== "win32") return real;
  const spawn = (command: string, args: readonly string[], options: ChildProcess.SpawnOptions) =>
    isScript(command) ? real.spawn(process.execPath, [command, ...args], options) : real.spawn(command, args, options);
  return {...real, spawn: spawn as typeof real.spawn};
}

function isScript(path: string): boolean {
  try {
    return readFileSync(path).subarray(0, 2).toString() === "#!";
  } catch {
    return false; // left to the real spawn to report
  }
}
