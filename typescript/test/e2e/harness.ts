import {mkdir, readdir, readFile, rename, writeFile} from "node:fs/promises";
import {join} from "node:path";
import {expect, inject} from "vitest";

import {connect, type Browser, type Session} from "../../src/index.js";

export interface Worker {
  readonly name: string;
  readonly browser: Browser;
  readonly session: Session;
  readonly baseUrl: string;
}

/**
 * Attaches this worker process to one of the run's shared Chromes, through a bilobad of its own: the
 * one `connect` deals it by Vitest worker id.  The page URL names the worker, so a spec can find
 * which Chrome is showing it.
 */
export async function connectWorker(name: string): Promise<Worker> {
  const workerRoot = join(inject("rendezvousDir"), "visual", name);
  const browser = await connect({
    daemonExecutable: inject("daemonExecutable"),
    chromeConnection: inject("chromeConnection"),
    artifactDir: join(workerRoot, "artifacts"),
    screenshotBaselinesDir: join(workerRoot, "baselines"),
  });
  const session = await browser.openSession();
  await session.prepare();
  await session.navigate(`${inject("baseUrl")}/?worker=${name}`);
  return {name, browser, session, baseUrl: inject("baseUrl")};
}

/**
 * A file-backed barrier across worker processes.
 *
 * It is doing two jobs.  The obvious one is ordering: hold every worker at a known point so the
 * next assertion happens while the others are demonstrably still live.  The subtler one is that it
 * *proves the workers are concurrent processes at all* - if vitest ran these files serially, or in
 * one process, the first worker to arrive would wait here until it timed out.  A green run is
 * therefore evidence of the topology, not just of the assertions inside it.
 */
export async function rendezvous(stage: string, name: string, expected: number, payload: unknown = {}): Promise<Record<string, unknown>[]> {
  const directory = join(inject("rendezvousDir"), stage);
  await mkdir(directory, {recursive: true});
  // Arrive atomically.  writeFile creates the entry before it has any content, so a peer that
  // listed the directory inside that window would count this worker as arrived and then throw
  // inside JSON.parse on an empty read - a race that only shows up under load, in the one helper
  // every file depends on.  Writing beside the barrier and rename()ing in makes the name and the
  // content appear together (rename is atomic within a filesystem, and the run's rendezvous
  // directory is one mkdtemp tree), so the reader below needs no tolerance for a half-written
  // arrival.  The scratch file lives *outside* `directory` on purpose: in it, it would count.
  const scratch = join(inject("rendezvousDir"), `.${stage}.${name}.${process.pid}.tmp`);
  await writeFile(scratch, JSON.stringify({name, pid: process.pid, ...(payload as object)}));
  await rename(scratch, join(directory, `${name}.json`));

  const deadline = Date.now() + 30_000;
  for (;;) {
    const entries = await readdir(directory);
    if (entries.length >= expected) {
      return await Promise.all(entries.map(async (entry) =>
        JSON.parse(await readFile(join(directory, entry), "utf8")) as Record<string, unknown>));
    }
    if (Date.now() > deadline) {
      throw new Error(
        `rendezvous "${stage}" timed out: saw ${entries.length} of ${expected} workers (${entries.join(", ") || "none"}).\n` +
        "The e2e suite requires its test files to run concurrently, in separate processes - check " +
        "fileParallelism/maxWorkers in vitest.e2e.config.ts, and that no file failed before reaching this point.",
      );
    }
    await new Promise((resolve) => setTimeout(resolve, 25));
  }
}

/** Asserts this worker sees only the state it created - no bleed from the workers beside it. */
export async function expectOwnStateOnly(worker: Worker): Promise<void> {
  const state = await worker.session.evaluate<{cookie: string; stored: string | null}>(
    `({cookie: document.cookie, stored: window.localStorage.getItem("owner")})`,
  );
  expect(state.stored, `${worker.name} should see only its own localStorage`).toBe(worker.name);
  expect(state.cookie, `${worker.name} should see only its own cookie`).toBe(`owner=${worker.name}`);
}

/** Writes this worker's marker state into its own isolated browser context. */
export async function claimState(worker: Worker): Promise<void> {
  await worker.session.setCookies([{name: "owner", value: worker.name, domain: "127.0.0.1", path: "/"}]);
  await worker.session.evaluate(`window.localStorage.setItem("owner", ${JSON.stringify(worker.name)})`);
}

export async function expectScreenshotIsolation(worker: Worker): Promise<void> {
  const bytes = await worker.session.getByRole("heading", {name: "Biloba parity"}).captureScreenshot();
  expect([...bytes.subarray(0, 8)]).toEqual([137, 80, 78, 71, 13, 10, 26, 10]);
  const path = await worker.session.captureScreenshot({output: "path", name: "shared/capture"});
  const peers = await rendezvous("screenshots", worker.name, 3, {path});
  const paths = peers.map((peer) => String(peer["path"]));
  expect(new Set(paths).size).toBe(3);
  expect((await readFile(path)).subarray(0, 8)).toEqual(Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]));
}

/**
 * Asserts this worker drives the Chrome its Vitest worker id deals it - (VITEST_POOL_ID - 1) mod k -
 * by asking every Chrome which pages it is showing, and that the three workers use both Chromes.
 */
export async function expectDealtChrome(worker: Worker): Promise<void> {
  const connection = inject("chromeConnection");
  const urls = connection.wsURLs ?? [connection.wsURL];
  expect(urls).toHaveLength(2);
  const showing: string[] = [];
  for (const wsURL of urls) {
    const targets = await (await fetch(`http://${new URL(wsURL).host}/json/list`)).json() as {url: string}[];
    if (targets.some((target) => target.url.endsWith(`?worker=${worker.name}`))) showing.push(wsURL);
  }
  const pool = Number(process.env.VITEST_POOL_ID);
  expect(showing, `${worker.name} (VITEST_POOL_ID ${pool}) should be on Chrome ${(pool - 1) % urls.length}`).toEqual([urls[(pool - 1) % urls.length]]);
  const peers = await rendezvous("dealt", worker.name, 3, {pool, chrome: showing[0]});
  expect(new Set(peers.map((peer) => peer["pool"])).size, "each worker has its own VITEST_POOL_ID").toBe(3);
  expect(new Set(peers.map((peer) => peer["chrome"])).size, "three workers on two Chromes use both").toBe(2);
}
