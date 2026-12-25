import {mkdtemp, readFile, rm} from "node:fs/promises";
import {availableParallelism, tmpdir} from "node:os";
import {join} from "node:path";
import {afterEach, describe, expect, it, vi} from "vitest";

import {connect, startSharedBrowser, type SharedBrowserConnection, type SharedBrowserProcess} from "../src/index.js";
import {defaultWorkers, selectChromeWsURL} from "../src/internal/browser-manager.js";
import {writeFakeDaemon} from "./support/fake-daemon.js";

vi.mock("node:child_process", async (original) => (await import("./support/fake-daemon.js")).spawningScripts(await original()));

const launch = {mode: "headless-shell", executablePath: "/opt/chrome-headless-shell", chromeArgs: [], windowSize: {width: 1024, height: 768}, autoInstalled: false} as const;
const chromes = ["ws://127.0.0.1:1001/devtools/browser/a", "ws://127.0.0.1:1002/devtools/browser/b", "ws://127.0.0.1:1003/devtools/browser/c"];

describe("several Chromes", () => {
  let browser: SharedBrowserProcess | undefined;
  let directory: string | undefined;

  afterEach(async () => {
    vi.unstubAllEnvs();
    await browser?.stop();
    browser = undefined;
    if (directory) await rm(directory, {recursive: true, force: true});
    directory = undefined;
  });

  describe("choosing a worker's Chrome", () => {
    const connection: SharedBrowserConnection = {wsURL: chromes[0]!, wsURLs: chromes, launch};

    it("deals Vitest workers to Chromes round-robin by VITEST_POOL_ID", () => {
      const chosen = [1, 2, 3, 4, 5, 6, 7].map((pool) => selectChromeWsURL(connection, {VITEST_POOL_ID: String(pool)}));
      expect(chosen).toEqual([chromes[0], chromes[1], chromes[2], chromes[0], chromes[1], chromes[2], chromes[0]]);
    });

    it("takes the first Chrome outside a Vitest worker, or for a pool id it cannot read", () => {
      for (const pool of [undefined, "", "zero", "0", "-1", "1.5"]) {
        expect(selectChromeWsURL(connection, pool === undefined ? {} : {VITEST_POOL_ID: pool})).toBe(chromes[0]);
      }
    });

    it("takes wsURL from a connection that lists no others", () => {
      expect(selectChromeWsURL({wsURL: chromes[1]!, launch}, {VITEST_POOL_ID: "2"})).toBe(chromes[1]);
      expect(selectChromeWsURL({wsURL: chromes[1]!, wsURLs: [], launch}, {VITEST_POOL_ID: "2"})).toBe(chromes[1]);
    });

    it("attaches connect's daemon to the chosen Chrome", async () => {
      directory = await mkdtemp(join(tmpdir(), "biloba-chrome-instances-test-"));
      const executable = join(directory, "fake-bilobad");
      const argumentsPath = join(directory, "arguments.json");
      await writeFakeDaemon(executable, `
require("node:fs").writeFileSync(${JSON.stringify(argumentsPath)}, JSON.stringify(process.argv.slice(2)));
process.exit(7);
`);

      vi.stubEnv("VITEST_POOL_ID", "5");
      await expect(connect({daemonExecutable: executable, chromeConnection: connection})).rejects.toMatchObject({code: "DRIVER_CLOSED"});
      expect(JSON.parse(await readFile(argumentsPath, "utf8"))).toContain(`--chrome-ws-url=${chromes[1]}`);
    });

    it("refuses a connection whose wsURLs is not a list of URLs", async () => {
      await expect(connect({daemonExecutable: "/nonexistent/bilobad", chromeConnection: {wsURL: chromes[0]!, wsURLs: [42 as unknown as string], launch}})).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    });
  });

  describe("how many workers startSharedBrowser plans for", () => {
    it("is Vitest's default for a run in Vitest's main process", () => {
      expect(defaultWorkers({VITEST: "true"})).toBe(Math.max(availableParallelism() - 1, 1));
    });

    it("honours VITEST_MAX_WORKERS in Vitest's main process", () => {
      expect(defaultWorkers({VITEST: "true", VITEST_MAX_WORKERS: "6"})).toBe(6);
      expect(defaultWorkers({VITEST: "true", VITEST_MAX_WORKERS: "50%"})).toBe(Math.max(availableParallelism() - 1, 1));
    });

    it("is one inside a Vitest worker, or outside Vitest", () => {
      expect(defaultWorkers({VITEST: "true", VITEST_POOL_ID: "3"})).toBe(1);
      expect(defaultWorkers({})).toBe(1);
    });
  });

  describe("startSharedBrowser", () => {
    // A host that records its arguments and reports the Chromes it was told to report.
    const fakeHost = async (ready: Record<string, unknown>): Promise<{executable: string; argumentsPath: string}> => {
      directory = await mkdtemp(join(tmpdir(), "biloba-chrome-instances-test-"));
      const executable = join(directory, "fake-bilobad");
      const argumentsPath = join(directory, "arguments.json");
      await writeFakeDaemon(executable, `
require("node:fs").writeFileSync(${JSON.stringify(argumentsPath)}, JSON.stringify(process.argv.slice(2)));
console.log(JSON.stringify({...${JSON.stringify(ready)}, pid: process.pid}));
process.stdin.resume();
process.stdin.on("end", () => process.exit(0));
setInterval(() => {}, 1000);
`);
      return {executable, argumentsPath};
    };

    it("passes maxWorkers and chromeInstances to the host, and hands every Chrome to the workers", async () => {
      const {executable, argumentsPath} = await fakeHost({wsURL: chromes[0], wsURLs: chromes, launch, notice: "Biloba: using chrome-headless-shell X", instancesNotice: "Biloba: launched 3 Chrome instances for 12 parallel processes"});
      const notices: string[] = [];

      browser = await startSharedBrowser({executable, maxWorkers: 12, chromeInstances: 3, output: (text) => notices.push(text)});

      expect(JSON.parse(await readFile(argumentsPath, "utf8"))).toEqual(["serve-browser", "--workers=12", "--chrome-instances=3"]);
      expect(browser.wsURL).toBe(chromes[0]);
      expect(browser.wsURLs).toEqual(chromes);
      expect(browser.connection).toEqual({wsURL: chromes[0], wsURLs: chromes, launch});
      expect(notices).toEqual(["Biloba: using chrome-headless-shell X\n", "Biloba: launched 3 Chrome instances for 12 parallel processes\n"]);
    });

    it("plans for Vitest's default worker count in Vitest's main process", async () => {
      const {executable, argumentsPath} = await fakeHost({wsURL: chromes[0], launch});
      vi.stubEnv("VITEST_POOL_ID", undefined);
      vi.stubEnv("VITEST_MAX_WORKERS", "9");

      browser = await startSharedBrowser({executable, output: () => {}});

      expect(JSON.parse(await readFile(argumentsPath, "utf8"))).toEqual(["serve-browser", "--workers=9"]);
    });

    it("tells the host the mode along with the worker count, so a headful run is planned as one Chrome there", async () => {
      // The count is the engine's rule, applied by the host: headful is automatically one Chrome,
      // and chromeInstances or BILOBA_CHROME_INSTANCES still ask for more (cmd/bilobad's specs).
      const {executable, argumentsPath} = await fakeHost({wsURL: chromes[0], launch});

      browser = await startSharedBrowser({executable, mode: "headful", maxWorkers: 16, output: () => {}});

      expect(JSON.parse(await readFile(argumentsPath, "utf8"))).toEqual(["serve-browser", "--workers=16", "--chrome-mode=headful"]);
    });

    it("reads a host that lists no wsURLs as one Chrome", async () => {
      const {executable} = await fakeHost({wsURL: chromes[0], launch});
      browser = await startSharedBrowser({executable, output: () => {}});
      expect(browser.wsURLs).toEqual([chromes[0]]);
      expect(browser.connection.wsURLs).toEqual([chromes[0]]);
    });

    it("rejects a host whose wsURLs do not start with wsURL", async () => {
      const {executable} = await fakeHost({wsURL: chromes[0], wsURLs: [chromes[1], chromes[0]], launch});
      await expect(startSharedBrowser({executable, readyTimeoutMs: 2_000})).rejects.toMatchObject({code: "DRIVER_ERROR"});
    });

    it.each([
      {maxWorkers: 0}, {maxWorkers: 1.5}, {maxWorkers: -2}, {chromeInstances: 0}, {chromeInstances: Number.NaN},
    ])("rejects %o before starting anything", async (options) => {
      await expect(startSharedBrowser({executable: "/nonexistent/bilobad", ...options})).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    });
  });
});
