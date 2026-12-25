import {execFileSync, spawn, type ChildProcess} from "node:child_process";
import {existsSync} from "node:fs";
import {mkdtemp, rm, symlink, writeFile} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join} from "node:path";
import {fileURLToPath, pathToFileURL} from "node:url";
import {afterAll, beforeAll, describe, expect, inject, it} from "vitest";

import {chromeBrowserProcessesOf, chromeProcessesOf, processTable, type ProcessEntry} from "./processes.js";

// No Chrome and no profile directory outlives the process that launched it.  That process is a plain
// node one here, as Vitest's main process is, because the ways it can go away are what differs: it can
// stop the browser, exit without doing so, or be killed.  It runs the client itself, compiled to
// JavaScript, since how the client spawns bilobad and signals it is what decides the outcome.
const packageRoot = fileURLToPath(new URL("../../", import.meta.url));
let directory: string;
let script: string;

beforeAll(async () => {
  directory = await mkdtemp(join(tmpdir(), "biloba-cleanup-"));
  execFileSync(process.execPath, [join(packageRoot, "node_modules/typescript/bin/tsc"), "-p", join(packageRoot, "tsconfig.build.json"), "--outDir", join(directory, "dist")]);
  await writeFile(join(directory, "package.json"), JSON.stringify({type: "module"}));
  await symlink(join(packageRoot, "node_modules"), join(directory, "node_modules"), "junction");
  script = join(directory, "launcher.js");
  await writeFile(script, [
    `import {connect, startSharedBrowser} from ${JSON.stringify(pathToFileURL(join(directory, "dist/index.js")).href)};`,
    `const [start, executable] = process.argv.slice(2);`,
    `const browser = start === "connect"`,
    `  ? await connect({daemonExecutable: executable})`,
    `  : await startSharedBrowser({executable, maxWorkers: 2, chromeInstances: 2, output: () => {}});`,
    `process.on("message", async (how) => {`,
    `  if (how === "stops it") await (browser.stop ?? browser.close).call(browser);`,
    `  process.exit(0);`,
    `});`,
    `process.send("READY");`,
  ].join("\n"));
});
afterAll(async () => { await rm(directory, {recursive: true, force: true}); });

describe.each([
  {start: "startSharedBrowser", chromes: 2},
  {start: "connect", chromes: 1},
])("a process that launched Chrome with $start", ({start, chromes}) => {
  it.each(["stops it", "exits", "is killed"])("leaves no Chrome and no profile directory behind when it %s", async (how) => {
    const daemonExecutable = inject("daemonExecutable");
    const launcher = spawn(process.execPath, [script, start, daemonExecutable], {stdio: ["ignore", "ignore", "pipe", "ipc"]});
    let started: ProcessEntry[] = [];
    try {
      await ready(launcher);
      const daemon = processTable().find((entry) => entry.ppid === launcher.pid && entry.args.includes(daemonExecutable));
      expect(daemon, "the launcher should have a bilobad").toBeDefined();
      started = chromeProcessesOf(daemon!.pid);
      const profiles = chromeBrowserProcessesOf(daemon!.pid).flatMap((entry) => /--user-data-dir=([^"\s]+)/.exec(entry.args)?.[1] ?? []);
      expect(new Set(profiles).size).toBe(chromes);
      expect(profiles.filter((profile) => !existsSync(profile))).toEqual([]);

      if (how === "is killed") launcher.kill("SIGKILL");
      else launcher.send(how);

      await expect.poll(() => survivorsOf([daemon!, ...started]), {timeout: 10_000}).toEqual([]);
      expect(profiles.filter((profile) => existsSync(profile))).toEqual([]);
    } finally {
      launcher.kill("SIGKILL");
      for (const {pid} of survivorsOf(started)) try { process.kill(pid, "SIGKILL"); } catch { /* already gone */ }
    }
  });
});

function ready(launcher: ChildProcess): Promise<void> {
  return new Promise((resolve, reject) => {
    let stderr = "";
    launcher.stderr!.on("data", (chunk: Buffer) => { stderr += chunk.toString(); });
    launcher.once("message", () => resolve());
    launcher.once("error", reject);
    launcher.once("exit", (code) => reject(new Error(`the launcher exited early (${String(code)}): ${stderr}`)));
  });
}

/** The processes still running, by id and command line together, as an id alone can be reused. */
function survivorsOf(processes: readonly ProcessEntry[]): ProcessEntry[] {
  if (processes.length === 0) return [];
  return processTable().filter((entry) => processes.some(({pid, args}) => pid === entry.pid && args === entry.args));
}
