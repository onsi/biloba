import {spawn, type ChildProcessByStdio} from "node:child_process";
import {availableParallelism, platform} from "node:os";
import type {Readable, Writable} from "node:stream";

import {BilobaError} from "../index.js";
import {resolveDaemonExecutable} from "./daemon-resolver.js";

export interface StartSharedBrowserOptions {
  /** Defaults, in order, to `BILOBA_DAEMON_EXECUTABLE` and then the per-platform bilobad npm
   *  package installed alongside `biloba` - see `resolveDaemonExecutable`. */
  executable?: string | undefined;
  chromePath?: string | undefined;
  mode?: "headless-shell" | "headless" | "headful" | undefined;
  chromeArgs?: readonly string[] | undefined;
  autoInstall?: boolean | undefined;
  chromeSandbox?: boolean | undefined;
  chromeSwiftShader?: boolean | undefined;
  chromeGPU?: boolean | undefined;
  windowSize?: {readonly width: number; readonly height: number} | undefined;
  readyTimeoutMs?: number | undefined;
  /** How many Vitest workers will connect: pass `project.config.maxWorkers` from global setup. Sets the
   *  automatic Chrome count.  Defaults to Vitest's own default (`VITEST_MAX_WORKERS`, else the
   *  available cores less one) in Vitest's main process, and to 1 anywhere else. */
  maxWorkers?: number | undefined;
  /** Launch exactly this many Chromes (at most `maxWorkers`) instead of the automatic count, which is one
   *  for a `"headful"` run.  `BILOBA_CHROME_INSTANCES` overrides it. */
  chromeInstances?: number | undefined;
  /** Receives the one-line notices naming the Chrome that was launched and, when there are several,
   *  how many. Defaults to stderr. */
  output?: ((text: string) => void) | undefined;
}

export interface SharedBrowserProcess {
  readonly connection: SharedBrowserConnection;
  /** The first Chrome's websocket URL. */
  readonly wsURL: string;
  /** Every Chrome's websocket URL, `wsURL` first. */
  readonly wsURLs: readonly string[];
  readonly launch: ResolvedLaunchMetadata & {readonly attached: false};
  readonly pid: number;
  stop(): Promise<void>;
}

export interface ResolvedLaunchMetadata { readonly mode: "headless-shell" | "headless" | "headful"; readonly executablePath: string; readonly chromeArgs: readonly string[]; readonly windowSize: {readonly width: number; readonly height: number}; readonly autoInstalled: boolean; readonly chromeProduct?: string; readonly chromeExecutable?: string }
/** What `connect({chromeConnection})` needs to attach a worker to the shared Chromes.  `wsURLs` lists
 *  every Chrome (`wsURL`, the first, alone when it is absent); `connect` picks one by Vitest worker. */
export interface SharedBrowserConnection { readonly wsURL: string; readonly wsURLs?: readonly string[] | undefined; readonly launch: ResolvedLaunchMetadata }

type BrowserChild = ChildProcessByStdio<Writable, Readable, Readable>;

export async function startSharedBrowser(options: StartSharedBrowserOptions): Promise<SharedBrowserProcess> {
  for (const name of ["maxWorkers", "chromeInstances"] as const) {
    const value = options[name];
    if (value !== undefined && (!Number.isInteger(value) || value < 1)) throw new BilobaError({code: "INVALID_ARGUMENT", message: `${name} must be a positive integer`});
  }
  const workers = options.maxWorkers ?? defaultWorkers(process.env);
  const executable = await resolveDaemonExecutable({explicit: options.executable});
  const child = spawn(executable, [
    "serve-browser",
    ...(workers > 1 ? [`--workers=${workers}`] : []),
    ...(options.chromeInstances !== undefined ? [`--chrome-instances=${options.chromeInstances}`] : []),
    ...(options.chromePath ? [`--chrome-path=${options.chromePath}`] : []),
    ...(options.mode ? [`--chrome-mode=${options.mode}`] : []),
    ...(options.chromeArgs ?? []).map((argument) => `--chrome-arg=${argument}`),
    ...(options.autoInstall !== undefined ? [`--auto-install=${String(options.autoInstall)}`] : []),
    ...(options.chromeSandbox !== undefined ? [`--chrome-sandbox=${String(options.chromeSandbox)}`] : []),
    ...(options.chromeSwiftShader !== undefined ? [`--chrome-swiftshader=${String(options.chromeSwiftShader)}`] : []),
    ...(options.chromeGPU !== undefined ? [`--chrome-gpu=${String(options.chromeGPU)}`] : []),
    ...(options.windowSize ? [`--window-width=${options.windowSize.width}`, `--window-height=${options.windowSize.height}`] : []),
  ], {stdio: ["pipe", "pipe", "pipe"], detached: true}); // on every platform: see daemon-manager.ts
  const stop = createStop(child);
  const killOnExit = () => askToStop(child);
  process.once("exit", killOnExit);
  try {
    const ready = await waitForReady(child, options.readyTimeoutMs ?? 60_000);
    if (child.pid === undefined || child.pid !== ready.pid) throw new BilobaError({code: "DRIVER_CLOSED", message: "browser host returned an invalid process id"});
    const output = options.output ?? ((text: string) => process.stderr.write(text));
    if (ready.notice) output(`${ready.notice}\n`);
    if (ready.instancesNotice) output(`${ready.instancesNotice}\n`);
    return {
      connection: {wsURL: ready.wsURL, wsURLs: ready.wsURLs, launch: ready.launch},
      wsURL: ready.wsURL,
      wsURLs: ready.wsURLs,
      launch: {...ready.launch, attached: false},
      pid: child.pid,
      async stop() {
        process.removeListener("exit", killOnExit);
        await stop();
      },
    };
  } catch (error) {
    process.removeListener("exit", killOnExit);
    await stop();
    throw error;
  }
}

// defaultWorkers is how many workers to plan Chromes for when the caller didn't say.  In Vitest's main
// process (global setup), that is Vitest's own default for a run; in a worker, or outside Vitest, the
// caller is the only one connecting.
export function defaultWorkers(env: NodeJS.ProcessEnv): number {
  if (env.VITEST !== "true" || env.VITEST_POOL_ID !== undefined) return 1;
  const configured = Number(env.VITEST_MAX_WORKERS);
  if (Number.isInteger(configured) && configured > 0) return configured;
  return Math.max(availableParallelism() - 1, 1);
}

// selectChromeWsURL picks the Chrome this worker drives: Vitest numbers the workers of a run 1 to
// maxWorkers (VITEST_POOL_ID), and worker p takes Chrome (p-1) mod k, as Ginkgo process p does.
export function selectChromeWsURL(connection: SharedBrowserConnection, env: NodeJS.ProcessEnv): string {
  const urls = connection.wsURLs?.length ? connection.wsURLs : [connection.wsURL];
  const pool = Number(env.VITEST_POOL_ID);
  const slot = Number.isInteger(pool) && pool > 0 ? pool : 1;
  return urls[(slot - 1) % urls.length]!;
}

type ReadyMessage = {wsURL: string; wsURLs: string[]; pid: number; launch: ResolvedLaunchMetadata; notice?: string; instancesNotice?: string};

function waitForReady(child: BrowserChild, timeoutMs: number): Promise<ReadyMessage> {
  return new Promise((resolve, reject) => {
    let stdout = "";
    let stderr = "";
    const timeout = setTimeout(() => fail(new BilobaError({
      code: "DRIVER_CLOSED",
      message: `shared Chrome did not become ready within ${timeoutMs}ms`,
      ...(stderr && {daemonDetail: stderr}),
    })), timeoutMs);
    const cleanup = () => {
      clearTimeout(timeout);
      child.stdout.removeListener("data", onStdout);
      child.removeListener("error", onError);
      child.removeListener("exit", onExit);
    };
    const fail = (error: Error) => { cleanup(); reject(error); };
    const onStderr = (chunk: Buffer | string) => { stderr = (stderr + chunk.toString()).slice(-64 * 1024); };
    const onStdout = (chunk: Buffer | string) => {
      stdout += chunk.toString();
      const lines = stdout.split(/\r?\n/);
      stdout = lines.pop() ?? "";
      for (const line of lines) {
        try {
          const ready = parseReady(JSON.parse(line));
          if (ready) {
            cleanup();
            resolve(ready);
            return;
          }
          fail(new BilobaError({code: "DRIVER_ERROR", message: "browser host wrote invalid startup metadata"}));
          return;
        } catch {
          fail(new BilobaError({code: "DRIVER_ERROR", message: "browser host wrote invalid startup JSON"}));
          return;
        }
      }
    };
    const onError = (error: Error) => fail(new BilobaError({code: "DRIVER_CLOSED", message: `Could not start browser host: ${error.message}`}));
    const onExit = (code: number | null, signal: NodeJS.Signals | null) => fail(new BilobaError({
      code: "DRIVER_CLOSED",
      message: `browser host exited before ready (code=${String(code)}, signal=${String(signal)})`,
      ...(stderr && {daemonDetail: stderr}),
    }));
    child.stdout.on("data", onStdout);
    child.stderr.on("data", onStderr);
    child.once("error", onError);
    child.once("exit", onExit);
  });
}

function parseReady(value: unknown): ReadyMessage | undefined {
  if (!value || typeof value !== "object") return undefined;
  const ready = value as {wsURL?: unknown; wsURLs?: unknown; pid?: unknown; launch?: unknown; notice?: unknown; instancesNotice?: unknown};
  if (typeof ready.wsURL !== "string" || !ready.wsURL.startsWith("ws://") || !Number.isInteger(ready.pid) || (ready.pid as number) <= 0 || !ready.launch || typeof ready.launch !== "object" || (ready.notice !== undefined && typeof ready.notice !== "string") || (ready.instancesNotice !== undefined && typeof ready.instancesNotice !== "string")) return undefined;
  // A host from before several Chromes sends no wsURLs: its one Chrome is wsURL.
  const wsURLs = ready.wsURLs === undefined ? [ready.wsURL] : ready.wsURLs;
  if (!Array.isArray(wsURLs) || wsURLs.length === 0 || wsURLs[0] !== ready.wsURL || !wsURLs.every((url) => typeof url === "string" && url.startsWith("ws://"))) return undefined;
  const launch = ready.launch as Record<string, unknown>;
  const size = launch.windowSize as Record<string, unknown> | undefined;
  if (!(["headless-shell", "headless", "headful"] as unknown[]).includes(launch.mode) || typeof launch.executablePath !== "string" || launch.executablePath.length === 0 || !Array.isArray(launch.chromeArgs) || !launch.chromeArgs.every((arg) => typeof arg === "string" && /^--[A-Za-z0-9][A-Za-z0-9-]*(=.*)?$/.test(arg)) || !size || !Number.isInteger(size.width) || (size.width as number) <= 0 || !Number.isInteger(size.height) || (size.height as number) <= 0 || typeof launch.autoInstalled !== "boolean" || (launch.chromeProduct !== undefined && typeof launch.chromeProduct !== "string") || (launch.chromeExecutable !== undefined && typeof launch.chromeExecutable !== "string")) return undefined;
  return {wsURL: ready.wsURL, wsURLs: [...wsURLs] as string[], pid: ready.pid as number, ...(ready.notice ? {notice: ready.notice} : {}), ...(ready.instancesNotice ? {instancesNotice: ready.instancesNotice} : {}), launch: {mode: launch.mode as ResolvedLaunchMetadata["mode"], executablePath: launch.executablePath, chromeArgs: [...launch.chromeArgs] as string[], windowSize: {width: size.width as number, height: size.height as number}, autoInstalled: launch.autoInstalled, ...(launch.chromeProduct ? {chromeProduct: launch.chromeProduct} : {}), ...(launch.chromeExecutable ? {chromeExecutable: launch.chromeExecutable} : {})}};
}

function createStop(child: BrowserChild): () => Promise<void> {
  let stopping: Promise<void> | undefined;
  return () => stopping ??= new Promise<void>((resolve) => {
    if (child.exitCode !== null || child.signalCode !== null) { resolve(); return; }
    const forceTimer = setTimeout(() => {
      if (child.exitCode === null && child.signalCode === null) killProcessGroup(child, "SIGKILL");
    }, 2_000);
    child.once("exit", () => { clearTimeout(forceTimer); resolve(); });
    // Same ordering as the daemon's stop (daemon-manager.ts): end stdin, then signal the group in
    // the same turn, while the leader is still alive and the pgid cannot have been recycled.
    child.stdin.end();
    askToStop(child);
  });
}

// askToStop is daemon-manager.ts's: Windows has no SIGTERM, so there the host goes by its stdin closing.
function askToStop(child: BrowserChild): void {
  if (platform() !== "win32") killProcessGroup(child, "SIGTERM");
}

function killProcessGroup(child: BrowserChild, signal: NodeJS.Signals): void {
  if (child.pid === undefined) return;
  try {
    if (platform() === "win32") child.kill(signal);
    else process.kill(-child.pid, signal);
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code !== "ESRCH") throw error;
  }
}
