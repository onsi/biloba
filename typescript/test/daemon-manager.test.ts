import {mkdtemp, readFile, rm, writeFile, chmod} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join, resolve} from "node:path";
import {afterEach, describe, expect, it} from "vitest";

import {connect, startDaemon, startSharedBrowser, type DaemonProcess, type SharedBrowserProcess} from "../src/index.js";
import {resolveUpdateScreenshots, resolveVisualConnectOptions} from "../src/internal/client.js";

describe("bilobad process manager", () => {
  let daemon: DaemonProcess | undefined;
  let browser: SharedBrowserProcess | undefined;
  let directory: string | undefined;

  afterEach(async () => {
    await daemon?.stop();
    await browser?.stop();
    if (directory) await rm(directory, {recursive: true, force: true});
  });

  it("spawns a supplied executable with protocol-only stdio", async () => {
    directory = await mkdtemp(join(tmpdir(), "biloba-daemon-test-"));
    const executable = join(directory, "fake-bilobad");
    const argumentsPath = join(directory, "arguments.json");
    await writeFile(executable, `#!/usr/bin/env node
const fs = require("node:fs");
fs.writeFileSync(${JSON.stringify(argumentsPath)}, JSON.stringify(process.argv.slice(2)));
process.on("SIGTERM", () => process.exit(0));
process.stdin.resume();
process.stdin.on("end", () => process.exit(0));
setInterval(() => {}, 1000);
`);
    await chmod(executable, 0o755);

    daemon = await startDaemon({
      executable,
      chromePath: "/opt/chrome",
      mode: "headless",
      chromeArgs: ["--site-per-process", "--lang=en-US"],
      autoInstall: true,
      chromeSandbox: false,
      windowSize: {width: 640, height: 480},
      artifactDir: "/tmp/biloba-artifacts",
      screenshotBaselinesDir: "/tmp/biloba-baselines",
      updateScreenshots: true,
      screenshotPixelTolerance: 0.02,
      screenshotChannelTolerance: 8,
      maxScreenshotBytes: 1024,
    });

    await expect.poll(async () => await readFile(argumentsPath, "utf8").catch(() => "")).not.toBe("");
    expect(JSON.parse(await readFile(argumentsPath, "utf8"))).toEqual([
      "--chrome-path=/opt/chrome",
      "--chrome-mode=headless",
      "--chrome-arg=--site-per-process",
      "--chrome-arg=--lang=en-US",
      "--auto-install=true",
      "--chrome-sandbox=false",
      "--window-width=640",
      "--window-height=480",
      "--artifact-dir=/tmp/biloba-artifacts",
      "--screenshot-baselines-dir=/tmp/biloba-baselines",
      "--update-screenshots=true",
      "--screenshot-pixel-tolerance=0.02",
      "--screenshot-channel-tolerance=8",
      "--max-screenshot-bytes=1024",
    ]);
    expect(daemon.pid).toBeGreaterThan(0);

    const pid = daemon.pid;
    await daemon.stop();
    expect(() => process.kill(pid, 0)).toThrow();
  });

  it("reports retained stderr when the daemon exits before handshake", async () => {
    directory = await mkdtemp(join(tmpdir(), "biloba-daemon-test-"));
    const executable = join(directory, "broken-bilobad");
    await writeFile(executable, `#!/usr/bin/env node
process.stderr.write("chrome executable is missing\\n");
process.exit(7);
`);
    await chmod(executable, 0o755);

    await expect(connect({daemonExecutable: executable})).rejects.toMatchObject({
      code: "DRIVER_CLOSED",
      daemonDetail: "chrome executable is missing\n",
    });
  });

  it("parses every screenshot-update environment spelling and warns on invalid values", () => {
    const warnings: string[] = [];
    for (const value of ["1", "t", "true", "y", "yes", "on", " TRUE "]) {
      expect(resolveUpdateScreenshots(undefined, value, (message) => warnings.push(message))).toBe(true);
    }
    for (const value of ["0", "f", "false", "n", "no", "off", "", " ", undefined]) {
      expect(resolveUpdateScreenshots(undefined, value, (message) => warnings.push(message))).toBe(false);
    }
    expect(resolveUpdateScreenshots(undefined, " definitely ", (message) => warnings.push(message))).toBe(false);
    expect(warnings).toEqual([expect.stringContaining("unrecognized value")]);
    expect(resolveUpdateScreenshots(true, " definitely ", (message) => warnings.push(message))).toBe(true);
    expect(resolveUpdateScreenshots(false, "true", (message) => warnings.push(message))).toBe(false);
    expect(warnings).toHaveLength(1);
  });

  it("resolves explicit visual roots over environment roots over absolute defaults", () => {
    const defaults = resolveVisualConnectOptions({}, {}, () => undefined);
    expect(defaults).toMatchObject({
      artifactDir: resolve("biloba-screenshots"),
      screenshotBaselinesDir: resolve("biloba-baselines"),
      updateScreenshots: false,
      screenshotPixelTolerance: 0,
      screenshotChannelTolerance: 0,
      maxScreenshotBytes: 16 * 1024 * 1024,
    });
    const environment = resolveVisualConnectOptions({}, {
      BILOBA_SCREENSHOTS_DIR: "env-artifacts",
      BILOBA_SCREENSHOT_BASELINES_DIR: "env-baselines",
      BILOBA_UPDATE_SCREENSHOTS: "yes",
    }, () => undefined);
    expect(environment).toMatchObject({artifactDir: resolve("env-artifacts"), screenshotBaselinesDir: resolve("env-baselines"), updateScreenshots: true});
    const explicit = resolveVisualConnectOptions({
      artifactDir: "explicit-artifacts",
      screenshotBaselinesDir: "explicit-baselines",
      updateScreenshots: false,
      screenshotPixelTolerance: 0.02,
      screenshotChannelTolerance: 8,
      maxScreenshotBytes: 1024,
    }, {
      BILOBA_SCREENSHOTS_DIR: "env-artifacts",
      BILOBA_SCREENSHOT_BASELINES_DIR: "env-baselines",
      BILOBA_UPDATE_SCREENSHOTS: "yes",
    }, () => undefined);
    expect(explicit).toMatchObject({
      artifactDir: resolve("explicit-artifacts"),
      screenshotBaselinesDir: resolve("explicit-baselines"),
      updateScreenshots: false,
      screenshotPixelTolerance: 0.02,
      screenshotChannelTolerance: 8,
      maxScreenshotBytes: 1024,
    });
    for (const options of [
      {maxScreenshotBytes: 0}, {maxScreenshotBytes: 16 * 1024 * 1024 + 1},
      {screenshotPixelTolerance: Number.NaN}, {screenshotPixelTolerance: Number.POSITIVE_INFINITY}, {screenshotPixelTolerance: -0.01}, {screenshotPixelTolerance: 1.01},
      {screenshotChannelTolerance: -1}, {screenshotChannelTolerance: 256}, {screenshotChannelTolerance: 1.5},
    ]) expect(() => resolveVisualConnectOptions(options, {}, () => undefined)).toThrow();
  });

  it("starts a shared-browser host and reads its websocket endpoint", async () => {
    directory = await mkdtemp(join(tmpdir(), "biloba-browser-test-"));
    const executable = join(directory, "fake-bilobad");
    await writeFile(executable, `#!/usr/bin/env node
if (process.argv[2] !== "serve-browser") process.exit(2);
console.log(JSON.stringify({wsURL: "ws://127.0.0.1:43123/devtools/browser/test", pid: process.pid, launch: {mode: "headless", executablePath: "/opt/chrome", chromeArgs: ["--site-per-process"], windowSize: {width: 640, height: 480}, autoInstalled: false}}));
process.stdin.resume();
process.stdin.on("end", () => process.exit(0));
setInterval(() => {}, 1000);
`);
    await chmod(executable, 0o755);

    browser = await startSharedBrowser({executable, chromePath: "/opt/chrome", mode: "headless", chromeArgs: ["--site-per-process"], windowSize: {width: 640, height: 480}, output: () => {}});
    expect(browser.wsURL).toBe("ws://127.0.0.1:43123/devtools/browser/test");
    expect(browser.connection.launch).toEqual({mode: "headless", executablePath: "/opt/chrome", chromeArgs: ["--site-per-process"], windowSize: {width: 640, height: 480}, autoInstalled: false});
    expect(browser.pid).toBeGreaterThan(0);
  });

  it("passes chromeSandbox through to the shared-browser host as --chrome-sandbox", async () => {
    directory = await mkdtemp(join(tmpdir(), "biloba-browser-test-"));
    const executable = join(directory, "fake-bilobad");
    const argumentsPath = join(directory, "arguments.json");
    await writeFile(executable, `#!/usr/bin/env node
const fs = require("node:fs");
fs.writeFileSync(${JSON.stringify(argumentsPath)}, JSON.stringify(process.argv.slice(2)));
console.log(JSON.stringify({wsURL: "ws://127.0.0.1:43123/devtools/browser/test", pid: process.pid, launch: {mode: "headless-shell", executablePath: "/opt/chrome-headless-shell", chromeArgs: ["--no-sandbox"], windowSize: {width: 1024, height: 768}, autoInstalled: false}}));
process.stdin.resume();
process.stdin.on("end", () => process.exit(0));
setInterval(() => {}, 1000);
`);
    await chmod(executable, 0o755);

    browser = await startSharedBrowser({executable, chromeSandbox: false, output: () => {}});
    expect(JSON.parse(await readFile(argumentsPath, "utf8"))).toEqual(["serve-browser", "--chrome-sandbox=false"]);
    expect(browser.connection.launch.chromeArgs).toEqual(["--no-sandbox"]);
  });

  it("passes chromeSwiftShader through to the shared-browser host as --chrome-swiftshader", async () => {
    directory = await mkdtemp(join(tmpdir(), "biloba-browser-test-"));
    const executable = join(directory, "fake-bilobad");
    const argumentsPath = join(directory, "arguments.json");
    await writeFile(executable, `#!/usr/bin/env node
const fs = require("node:fs");
fs.writeFileSync(${JSON.stringify(argumentsPath)}, JSON.stringify(process.argv.slice(2)));
console.log(JSON.stringify({wsURL: "ws://127.0.0.1:43123/devtools/browser/test", pid: process.pid, launch: {mode: "headless-shell", executablePath: "/opt/chrome-headless-shell", chromeArgs: [], windowSize: {width: 1024, height: 768}, autoInstalled: false}}));
process.stdin.resume();
process.stdin.on("end", () => process.exit(0));
setInterval(() => {}, 1000);
`);
    await chmod(executable, 0o755);

    browser = await startSharedBrowser({executable, chromeSwiftShader: false, output: () => {}});
    expect(JSON.parse(await readFile(argumentsPath, "utf8"))).toEqual(["serve-browser", "--chrome-swiftshader=false"]);
  });

  it("passes chromeGPU through to the shared-browser host as --chrome-gpu", async () => {
    directory = await mkdtemp(join(tmpdir(), "biloba-browser-test-"));
    const executable = join(directory, "fake-bilobad");
    const argumentsPath = join(directory, "arguments.json");
    await writeFile(executable, `#!/usr/bin/env node
const fs = require("node:fs");
fs.writeFileSync(${JSON.stringify(argumentsPath)}, JSON.stringify(process.argv.slice(2)));
console.log(JSON.stringify({wsURL: "ws://127.0.0.1:43123/devtools/browser/test", pid: process.pid, launch: {mode: "headless-shell", executablePath: "/opt/chrome-headless-shell", chromeArgs: [], windowSize: {width: 1024, height: 768}, autoInstalled: false}}));
process.stdin.resume();
process.stdin.on("end", () => process.exit(0));
setInterval(() => {}, 1000);
`);
    await chmod(executable, 0o755);

    browser = await startSharedBrowser({executable, chromeGPU: true, output: () => {}});
    expect(JSON.parse(await readFile(argumentsPath, "utf8"))).toEqual(["serve-browser", "--chrome-gpu=true"]);
  });

  it("prints the host's one-line notice naming the Chrome it launched", async () => {
    directory = await mkdtemp(join(tmpdir(), "biloba-browser-test-"));
    const executable = join(directory, "fake-bilobad");
    await writeFile(executable, `#!/usr/bin/env node
console.log(JSON.stringify({wsURL: "ws://127.0.0.1:43123/devtools/browser/test", pid: process.pid, launch: {mode: "headless-shell", executablePath: "/opt/chrome-headless-shell", chromeArgs: ["--enable-unsafe-swiftshader"], windowSize: {width: 1024, height: 768}, autoInstalled: false, chromeProduct: "HeadlessChrome/159.0.8154.59", chromeExecutable: "/opt/real/chrome-headless-shell"}, notice: "Biloba: using chrome-headless-shell HeadlessChrome/159.0.8154.59 (/opt/real/chrome-headless-shell)"}));
process.stdin.resume();
process.stdin.on("end", () => process.exit(0));
setInterval(() => {}, 1000);
`);
    await chmod(executable, 0o755);
    const notices: string[] = [];

    browser = await startSharedBrowser({executable, output: (text) => notices.push(text)});

    expect(notices).toEqual(["Biloba: using chrome-headless-shell HeadlessChrome/159.0.8154.59 (/opt/real/chrome-headless-shell)\n"]);
    expect(browser.connection.launch.chromeProduct).toBe("HeadlessChrome/159.0.8154.59");
    expect(browser.connection.launch.chromeExecutable).toBe("/opt/real/chrome-headless-shell");
    expect(browser.connection.launch.executablePath).toBe("/opt/chrome-headless-shell");
  });

  it("rejects and reaps a host that writes malformed ready metadata", async () => {
    directory = await mkdtemp(join(tmpdir(), "biloba-browser-test-"));
    const executable = join(directory, "fake-bilobad");
    await writeFile(executable, `#!/usr/bin/env node
console.log(JSON.stringify({wsURL: "ws://127.0.0.1:43123/devtools/browser/test", pid: process.pid, launch: {mode: "unknown", executablePath: "", chromeArgs: [42], windowSize: {width: 0, height: 768}, autoInstalled: "no"}}));
process.stdin.resume(); setInterval(() => {}, 1000);
`);
    await chmod(executable, 0o755);
    await expect(startSharedBrowser({executable, readyTimeoutMs: 2_000})).rejects.toMatchObject({code: "DRIVER_ERROR"});
  });

  it.runIf(process.platform !== "win32")("signals the process group while the daemon is still alive", async () => {
    directory = await mkdtemp(join(tmpdir(), "biloba-daemon-test-"));
    const executable = join(directory, "slow-bilobad");
    const signalPath = join(directory, "sigterm.txt");
    const readyPath = join(directory, "ready.txt");
    // Exits a beat after stdin closes, so a group signal sent only from the exit handler - once the
    // pgid may already have been recycled - would never reach this process at all.
    await writeFile(executable, `#!/usr/bin/env node
const fs = require("node:fs");
process.on("SIGTERM", () => { fs.writeFileSync(${JSON.stringify(signalPath)}, "sigterm"); process.exit(0); });
fs.writeFileSync(${JSON.stringify(readyPath)}, "ready");
process.stdin.resume();
process.stdin.on("end", () => setTimeout(() => process.exit(0), 100));
setInterval(() => {}, 1000);
`);
    await chmod(executable, 0o755);
    daemon = await startDaemon({executable});
    await expect.poll(async () => await readFile(readyPath, "utf8").catch(() => "")).toBe("ready");

    await daemon.stop();

    expect(await readFile(signalPath, "utf8").catch(() => "")).toBe("sigterm");
  });

  it.runIf(process.platform !== "win32")("reaps descendant processes when the daemon stops", async () => {
    directory = await mkdtemp(join(tmpdir(), "biloba-daemon-test-"));
    const executable = join(directory, "daemon-with-child");
    const descendantPath = join(directory, "descendant.pid");
    await writeFile(executable, `#!/usr/bin/env node
const fs = require("node:fs");
const {spawn} = require("node:child_process");
const child = spawn(process.execPath, ["-e", "setInterval(() => {}, 1000)"], {stdio: "ignore"});
fs.writeFileSync(${JSON.stringify(descendantPath)}, String(child.pid));
process.stdin.resume();
process.stdin.on("end", () => process.exit(0));
setInterval(() => {}, 1000);
`);
    await chmod(executable, 0o755);
    daemon = await startDaemon({executable});
    await expect.poll(async () => await readFile(descendantPath, "utf8").catch(() => "")).not.toBe("");
    const descendantPid = Number(await readFile(descendantPath, "utf8"));

    await daemon.stop();

    await expect.poll(() => processExists(descendantPid), {timeout: 2_000}).toBe(false);
  });
});

function processExists(pid: number): boolean {
  try {
    process.kill(pid, 0);
    return true;
  } catch (error) {
    return (error as NodeJS.ErrnoException).code !== "ESRCH";
  }
}
