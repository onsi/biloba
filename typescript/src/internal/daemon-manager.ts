import {spawn, type ChildProcessByStdio} from "node:child_process";
import {platform} from "node:os";
import type {Readable, Writable} from "node:stream";

import {BilobaError} from "../index.js";
import {StdioTransport} from "./stdio-transport.js";

export interface StartDaemonOptions {
  executable: string;
  chromePath?: string | undefined;
  chromeWsUrl?: string | undefined;
  mode?: "headless-shell" | "headless" | "headful" | undefined;
  chromeArgs?: readonly string[] | undefined;
  autoInstall?: boolean | undefined;
  chromeSandbox?: boolean | undefined;
  chromeSwiftShader?: boolean | undefined;
  chromeGPU?: boolean | undefined;
  windowSize?: {readonly width: number; readonly height: number} | undefined;
  attachedLaunchMetadata?: string | undefined;
  debugLog?: boolean | undefined;
  artifactDir?: string | undefined;
  visualArtifactDir?: string | undefined;
  screenshotBaselinesDir?: string | undefined;
  updateScreenshots?: boolean | undefined;
  screenshotPixelTolerance?: number | undefined;
  screenshotChannelTolerance?: number | undefined;
  maxScreenshotBytes?: number | undefined;
  readyTimeoutMs?: number | undefined;
}

export interface DaemonProcess {
  readonly pid: number;
  stop(): Promise<void>;
}

export interface ManagedDaemon extends DaemonProcess {
  readonly transport: StdioTransport;
}

type DaemonChild = ChildProcessByStdio<Writable, Readable, Readable>;

export async function startDaemon(options: StartDaemonOptions): Promise<ManagedDaemon> {
  const args = [
    ...(options.chromePath ? [`--chrome-path=${options.chromePath}`] : []),
    ...(options.chromeWsUrl ? [`--chrome-ws-url=${options.chromeWsUrl}`] : []),
    ...(options.mode ? [`--chrome-mode=${options.mode}`] : []),
    ...(options.chromeArgs ?? []).map((argument) => `--chrome-arg=${argument}`),
    ...(options.autoInstall !== undefined ? [`--auto-install=${String(options.autoInstall)}`] : []),
    ...(options.chromeSandbox !== undefined ? [`--chrome-sandbox=${String(options.chromeSandbox)}`] : []),
    ...(options.chromeSwiftShader !== undefined ? [`--chrome-swiftshader=${String(options.chromeSwiftShader)}`] : []),
    ...(options.chromeGPU !== undefined ? [`--chrome-gpu=${String(options.chromeGPU)}`] : []),
    ...(options.windowSize ? [`--window-width=${options.windowSize.width}`, `--window-height=${options.windowSize.height}`] : []),
    ...(options.attachedLaunchMetadata ? [`--attached-launch-metadata=${options.attachedLaunchMetadata}`] : []),
    ...(options.debugLog ? ["--debug-log"] : []),
    ...(options.artifactDir ? [`--artifact-dir=${options.artifactDir}`] : []),
    ...(options.visualArtifactDir ? [`--visual-artifact-dir=${options.visualArtifactDir}`] : []),
    ...(options.screenshotBaselinesDir ? [`--screenshot-baselines-dir=${options.screenshotBaselinesDir}`] : []),
    ...(options.updateScreenshots !== undefined ? [`--update-screenshots=${String(options.updateScreenshots)}`] : []),
    ...(options.screenshotPixelTolerance !== undefined ? [`--screenshot-pixel-tolerance=${String(options.screenshotPixelTolerance)}`] : []),
    ...(options.screenshotChannelTolerance !== undefined ? [`--screenshot-channel-tolerance=${String(options.screenshotChannelTolerance)}`] : []),
    ...(options.maxScreenshotBytes !== undefined ? [`--max-screenshot-bytes=${String(options.maxScreenshotBytes)}`] : []),
  ];
  // detached gives the daemon a process group of its own to signal on macOS and Linux.  On Windows it
  // keeps the daemon out of the job object Node ends its children with, so that a daemon whose parent
  // exits, or is killed, sees stdin close and cleans up instead of being killed along with it.
  const child = spawn(options.executable, args, {stdio: ["pipe", "pipe", "pipe"], detached: true});
  const stop = createStop(child);
  const killOnExit = () => askToStop(child);
  process.once("exit", killOnExit);
  const stderr = new StderrBuffer();
  child.stderr.on("data", (chunk: Buffer | string) => stderr.append(chunk.toString()));

  try {
    await waitForSpawn(child, options.readyTimeoutMs ?? 10_000, stderr);
    if (child.pid === undefined) {
      throw new BilobaError({code: "DRIVER_CLOSED", message: "bilobad did not expose a process id"});
    }
    const transport = new StdioTransport(child.stdout, child.stdin, {failOnEnd: false});
    child.once("exit", (code, signal) => transport.fail(new Error(
      `bilobad exited (code=${String(code)}, signal=${String(signal)})`,
    ), stderr.value));
    return {
      pid: child.pid,
      transport,
      async stop() {
        process.removeListener("exit", killOnExit);
        transport.close();
        await stop();
      },
    };
  } catch (error) {
    process.removeListener("exit", killOnExit);
    await stop();
    throw error;
  }
}

function waitForSpawn(child: DaemonChild, timeoutMs: number, stderr: StderrBuffer): Promise<void> {
  return new Promise((resolve, reject) => {
    const timeout = setTimeout(() => {
      cleanup();
      reject(new BilobaError({
        code: "DRIVER_CLOSED",
        message: `bilobad did not start within ${timeoutMs}ms`,
        ...(stderr.value && {daemonDetail: stderr.value}),
      }));
    }, timeoutMs);
    const cleanup = () => {
      clearTimeout(timeout);
      child.removeListener("spawn", onSpawn);
      child.removeListener("error", onError);
      child.removeListener("exit", onExit);
    };
    const onSpawn = () => { cleanup(); resolve(); };
    const onError = (error: Error) => {
      cleanup();
      reject(new BilobaError({code: "DRIVER_CLOSED", message: `Could not start bilobad: ${error.message}`}));
    };
    const onExit = (code: number | null, signal: NodeJS.Signals | null) => {
      cleanup();
      reject(new BilobaError({
        code: "DRIVER_CLOSED",
        message: `bilobad exited during startup (code=${String(code)}, signal=${String(signal)})`,
        ...(stderr.value && {daemonDetail: stderr.value}),
      }));
    };
    child.once("spawn", onSpawn);
    child.once("error", onError);
    child.once("exit", onExit);
  });
}

class StderrBuffer {
  #value = "";
  append(value: string): void {
    this.#value = (this.#value + value).slice(-64 * 1024);
  }
  get value(): string { return this.#value; }
}

function createStop(child: DaemonChild): () => Promise<void> {
  let stopping: Promise<void> | undefined;
  return () => {
    stopping ??= new Promise<void>((resolve) => {
      if (child.exitCode !== null || child.signalCode !== null) {
        resolve();
        return;
      }
      const forceTimer = setTimeout(() => {
        // Escalation is only safe while the leader is still ours to signal (see below).
        if (child.exitCode === null && child.signalCode === null) killProcessGroup(child, "SIGKILL");
      }, 2_000);
      child.once("exit", () => {
        clearTimeout(forceTimer);
        resolve();
      });
      // Close stdin so bilobad can shut down over the protocol, then sweep the group in the same
      // turn - while the leader is still alive (or at worst an unreaped zombie, which keeps the
      // group id ours).  Signalling -pid from the exit handler instead would race pgid recycling
      // and could hit an unrelated process group.  bilobad treats SIGTERM as a clean shutdown
      // (cmd/bilobad/main.go's signal.NotifyContext), and any Chrome it spawned shares the group,
      // so the one signal both stops the daemon and reaps its descendants.
      child.stdin.end();
      askToStop(child);
    });
    return stopping;
  };
}

// askToStop sends the daemon SIGTERM.  Windows has no such signal - Node's kill there ends the process
// at once, before it can end its Chrome and remove the profile directory - so there the daemon goes by
// its stdin closing, which it also does when this process exits.
function askToStop(child: DaemonChild): void {
  if (platform() !== "win32") killProcessGroup(child, "SIGTERM");
}

function killProcessGroup(child: DaemonChild, signal: NodeJS.Signals): void {
  if (child.pid === undefined) return;
  try {
    if (platform() === "win32") child.kill(signal);
    else process.kill(-child.pid, signal);
  } catch (error) {
    const code = (error as NodeJS.ErrnoException).code;
    if (code !== "ESRCH") throw error;
  }
}
