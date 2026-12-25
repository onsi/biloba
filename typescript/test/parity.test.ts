import {createReadStream} from "node:fs";
import {mkdtemp, readFile, rm, writeFile} from "node:fs/promises";
import {createServer, type Server} from "node:http";
import {tmpdir} from "node:os";
import {join} from "node:path";
import {fileURLToPath} from "node:url";
import {afterAll, beforeAll, beforeEach, describe, expect, it} from "vitest";

import {
  allOf,
  anything,
  BilobaError,
  connect,
  contains,
  empty,
  equalTo,
  allMatches,
  not,
  numeric,
  optionLabel,
  Keys,
  endsWith,
  startSharedBrowser,
  xpath,
  type Browser,
  type SerializableValue,
  type Session,
  type SharedBrowserProcess,
} from "../src/index.js";
import {expectTimedOutAction, expectTimedOutAssertion} from "./support/assertions.js";

const fixturePath = fileURLToPath(new URL("../../fixtures/graft-parity.html", import.meta.url));
const expectedPath = fileURLToPath(new URL("../../fixtures/graft-parity-expected.json", import.meta.url));
const daemonExecutable = process.env.BILOBA_DAEMON_EXECUTABLE;
// The Go suite's own fixtures, so the pointer, screencast, and clock specs here drive the pages Go's
// pointer_test.go, screencast_test.go, and clock_test.go do.
const goFixture = (name: string) => fileURLToPath(new URL(`../../fixtures/${name}`, import.meta.url));
// The Go fixtures this server hands out as they are, by request path.
const goFixtures = new Set([
  "/pointer.html",
  "/screencast.html",
  "/clock.html",
  "/key_events.html",
  "/webgl.html",
  "/locator-attributes.html",
  "/locator-visibility.html",
  "/select_labels.html",
  "/radio_groups.html",
  "/disabled_fieldset.html",
  "/geometry.html",
  "/geometry_moving.html",
  "/zero_size.html",
  "/realistic.html",
  "/realistic_dragging.html",
  "/pseudo_elements.html",
  "/realistic_frame_overlay.html",
  "/realistic_frame_overlay_child.html",
  "/realistic_pointer_races.html",
  "/realistic_frame_scaled.html",
  "/realistic_frame_scaled_child.html",
  "/realistic_radio_races.html",
  "/xpath_order.html",
  "/shadow.html",
  "/iframe-content.html",
  "/focus.html",
  "/scrolling.html",
]);

// This is the only test that drives the real daemon against a real Chrome, so it fails loudly when
// it is not configured rather than skipping.  A suite that silently reports 4 skipped, exit 0 looks
// exactly like a suite that passed.  Opt out deliberately with BILOBA_SKIP_PARITY=true.
describe.skipIf(process.env.BILOBA_SKIP_PARITY === "true")("Go and TypeScript parity contract", () => {
  let server: Server;
  let childServer: Server;
  let baseUrl: string;
  let childBaseUrl: string;
  let browser: Browser;
  let session: Session;
  let sharedBrowser: SharedBrowserProcess;
  let artifactDir: string;
  let baselineDir: string;
  const screenshotWarnings: string[] = [];
  let pointerReleases = 0;

  beforeAll(async () => {
    if (!daemonExecutable) {
      throw new Error(
        "BILOBA_DAEMON_EXECUTABLE is not set, so the Go/TypeScript parity contract cannot run.\n" +
        "Run `make driver-parity` from the repository root, or build the daemon with " +
        "`go build -o .bin/bilobad ./cmd/bilobad` and point BILOBA_DAEMON_EXECUTABLE at it.\n" +
        "Set BILOBA_SKIP_PARITY=true to skip this suite on purpose.",
      );
    }
    server = createServer((request, response) => {
      if (request.url === "/download") { response.setHeader("content-disposition", "attachment; filename=eventful.bin"); response.end(Buffer.from([0xff, 0x00, 0x41])); return; }
      if (request.url === "/slow-download") { response.setHeader("content-disposition", "attachment; filename=slow.bin"); response.write(Buffer.alloc(1024)); const timer = setInterval(() => { if (response.destroyed) { clearInterval(timer); return; } response.write(Buffer.alloc(1024)); }, 50); setTimeout(() => { clearInterval(timer); response.end(); }, 1_000); return; }
      if (request.url === "/echo-request") { const chunks: Buffer[] = []; request.on("data", (chunk: Buffer) => chunks.push(chunk)); request.on("end", () => { response.setHeader("content-type", "application/json"); response.end(JSON.stringify({method: request.method, header: request.headers["x-modified"], body: Buffer.concat(chunks).toString("utf8")})); }); return; }
      if (request.url?.startsWith("/network-json") || request.url?.startsWith("/callback")) { response.setHeader("content-type", "text/plain"); response.setHeader("x-duplicate", ["first", "second"]); response.end(request.url.startsWith("/callback") ? "callback" : "network"); return; }
      if (request.url && goFixtures.has(request.url)) { response.setHeader("content-type", "text/html"); createReadStream(goFixture(request.url.slice(1))).pipe(response); return; }
      if (request.url === "/released") { pointerReleases++; response.end(); return; }
      if (request.url === "/user-agent") { response.setHeader("content-type", "text/plain"); response.end(request.headers["user-agent"] ?? ""); return; }
      if (request.url === "/empty") { response.statusCode = 202; response.end(); return; }
      if (request.url === "/slow") { setTimeout(() => response.end("slow"), 100); return; }
      if (request.url === "/slow-callback") {
        response.setHeader("content-type", "text/plain");
        response.flushHeaders();
        setTimeout(() => response.end("slow body"), 600);
        return;
      }
      if (request.url === "/redirect-response") {
        response.statusCode = 302;
        response.setHeader("location", "/redirect-final");
        response.end();
        return;
      }
      if (request.url === "/redirect-final") { response.end("redirect final"); return; }
      response.setHeader("content-type", "text/html");
      // A 4xx that still renders HTML - the case that makes navigate()'s 200 assertion something you
      // need a way out of, rather than a rule that is always right.
      if (request.url === "/not-found") response.statusCode = 404;
      createReadStream(fixturePath).pipe(response);
    });
    await new Promise<void>((resolve, reject) => {
      server.once("error", reject);
      server.listen(0, "127.0.0.1", resolve);
    });
    const address = server.address();
    if (!address || typeof address === "string") throw new Error("fixture server did not bind TCP");
    baseUrl = `http://127.0.0.1:${address.port}`;

    childServer = createServer((request, response) => {
      if (request.url === "/pointer.html" || request.url === "/clock.html") { response.setHeader("content-type", "text/html"); createReadStream(goFixture(request.url.slice(1))).pipe(response); return; }
      const id = new URL(request.url ?? "/", "http://child.test").searchParams.get("id") ?? "child";
      const serializedId = JSON.stringify(id);
      response.setHeader("content-type", "text/html");
      response.end(`<!doctype html><title>${id}</title><script>window.frameState = {id: ${serializedId}, count: 1}; let frameLexical = "lexical-" + ${serializedId};</script><form onsubmit="event.preventDefault(); success.hidden=false; success.textContent=document.querySelector('input').value"><label>Email <input name="email"></label><button type="submit">Submit</button></form><div id="success" hidden></div><input id="frame-upload" type="file">`);
    });
    await new Promise<void>((resolve, reject) => {
      childServer.once("error", reject);
      childServer.listen(0, "127.0.0.1", resolve);
    });
    const childAddress = childServer.address();
    if (!childAddress || typeof childAddress === "string") throw new Error("child fixture server did not bind TCP");
    childBaseUrl = `http://127.0.0.1:${childAddress.port}`;
    artifactDir = await mkdtemp(join(tmpdir(), "biloba-parity-"));
    baselineDir = join(artifactDir, "baselines");
    // No chromePath: bilobad runs the same runner-neutral Chrome search the Go suite does, so this
    // exercises the resolution path a real worker takes.
    // BILOBA_TEST_HIGH_FIDELITY=true runs the contract against full headless Chrome, the Go suite's second lane.
    sharedBrowser = await startSharedBrowser({executable: daemonExecutable, output: () => {}, ...(process.env.BILOBA_TEST_HIGH_FIDELITY === "true" && {mode: "headless" as const})});
    browser = await connect({daemonExecutable: daemonExecutable, chromeConnection: sharedBrowser.connection, artifactDir, screenshotBaselinesDir: baselineDir, onScreenshotWarning: ({message}) => screenshotWarnings.push(message)});
    session = await browser.openSession();
  });

  it("drives same-site cross-origin frames through the TypeScript client", async () => {
    expect(browser.launch).toMatchObject({attached: true, source: "shared-host", chromeArgs: ["--enable-unsafe-swiftshader"], windowSize: {width: 1024, height: 768}});
    const frameOwner = await browser.openSession();
    expect(frameOwner.contextId).not.toBe(session.contextId);
    await frameOwner.navigate(baseUrl);
    await frameOwner.evaluate(`url => {
      document.body.innerHTML = '<button id="parent-trap" style="position:fixed;left:0;top:0;width:250px;height:150px">Parent</button><input id="parent-upload" type="file">';
      document.querySelector("#parent-trap").onclick = event => { event.currentTarget.dataset.clicked = "yes"; };
      for (const [index, id] of ["one", "two"].entries()) {
        const frame = document.createElement("iframe");
        frame.id = id;
        frame.style.cssText = "position:fixed;left:400px;top:" + (100 + index * 300) + "px;width:320px;height:220px;border:8px solid black;transform:rotate(1deg);transform-origin:top left";
        frame.src = url + "/child-form?id=" + id;
        document.body.append(frame);
      }
    }`, [childBaseUrl]);

    const frame = await frameOwner.waitForFrame({url: {kind: "contains", expected: "id=one"}, has: 'input[name="email"]'}, {timeoutMs: 5_000});
    const second = await frameOwner.waitForFrame({title: "two"}, {timeoutMs: 5_000});
    expect(frame).toMatchObject({isFrame: true, frameUrl: expect.stringContaining("id=one"), frameId: expect.any(String)});
    expect(second.frameId).not.toBe(frame.frameId);
    expect(await frameOwner.frames()).toHaveLength(2);

    await frameOwner.evaluate(`window.frameState = {id: "parent", count: 10}; window.frameLexical = "parent"`);
    expect(await frame.evaluate(`[window.frameState.id, window.frameState.count, frameLexical]`)).toEqual(["one", 1, "lexical-one"]);
    await frame.evaluate(`window.frameState.count = 2; frameLexical = "changed-in-one"`);
    expect(await frame.evaluate(`[window.frameState.count, frameLexical]`)).toEqual([2, "changed-in-one"]);
    expect(await second.evaluate(`[window.frameState.id, window.frameState.count, frameLexical]`)).toEqual(["two", 1, "lexical-two"]);
    expect(await frameOwner.evaluate(`[window.frameState.id, window.frameState.count, window.frameLexical]`)).toEqual(["parent", 10, "parent"]);

    await frame.locator('input[name="email"]').setValue("ada@example.com");
    await frame.locator('button[type="submit"]').realistic().click();
    await frame.locator("#success").expectVisible();
    await frame.locator("#success").expectText("ada@example.com");
    expect(await frameOwner.evaluate(`document.querySelector('#parent-trap').dataset.clicked || ''`)).toBe("");
    const frameUpload = join(artifactDir, "frame-upload.txt");
    await writeFile(frameUpload, "frame");
    await frame.locator("#frame-upload").setUploadFiles([frameUpload]);
    expect(await frame.evaluate(`document.querySelector('#frame-upload').files[0].name`)).toBe("frame-upload.txt");
    expect(await frameOwner.evaluate(`document.querySelector('#parent-upload').files.length`)).toBe(0);
    await second.locator('input[name="email"]').setValue("grace@example.com");
    await frame.locator('input[name="email"]').expectValue("ada@example.com");

    // A same-process frame shares its tab's renderer attachment: tab controls must refuse rather than
    // act on the parent page, and the handle must still see its own document's console output.
    await expect(frame.navigate(`${childBaseUrl}/child-form?id=elsewhere`)).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    await expect(frame.addInitScript("window.fromFrameInitScript = true")).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    await expect(frame.setOffline(true)).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    await expect(frame.setUserAgent("BilobaFrame/1.0")).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    await expect(frame.setDeviceMetrics({width: 400, height: 300, touch: true})).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    await frameOwner.expectUrl(`${baseUrl}/`, {exact: true});
    await frame.evaluate(`console.log("frame-console-" + window.frameState.id)`);
    expect((await frame.expectConsoleMessage("frame-console-one")).text).toBe("frame-console-one");

    await frameOwner.evaluate(`document.querySelector("#one").remove()`);
    await expect(frame.locator("#success").expectVisible()).rejects.toMatchObject({code: "TARGET_NOT_FOUND"});
    await expect(frame.evaluate(`window.frameState.id`)).rejects.toMatchObject({code: "TARGET_NOT_FOUND"});

    await frameOwner.evaluate(`url => { document.querySelector("#two").src = url + "/child-form?id=replaced"; }`, [childBaseUrl]);
    const replacement = await frameOwner.waitForFrame({url: {kind: "contains", expected: "id=replaced"}}, {timeoutMs: 5_000});
    await expect(second.locator('input[name="email"]').expectVisible()).rejects.toMatchObject({code: "TARGET_NOT_FOUND"});
    await expect(second.evaluate(`window.frameState.id`)).rejects.toMatchObject({code: "TARGET_NOT_FOUND"});
    expect(await replacement.evaluate(`[window.frameState.id, frameLexical]`)).toEqual(["replaced", "lexical-replaced"]);

    await frameOwner.navigate(baseUrl);
    await expect(replacement.locator('input[name="email"]').expectVisible()).rejects.toMatchObject({code: "TARGET_NOT_FOUND"});
    await expect(replacement.evaluate(`window.frameState.id`)).rejects.toMatchObject({code: "TARGET_NOT_FOUND"});
    await expect(replacement.waitForRequest({url: contains("/never")}, {timeoutMs: 100})).rejects.toMatchObject({code: "TARGET_NOT_FOUND"});
    await expect(replacement.expectNetworkIdle({timeoutMs: 100})).rejects.toMatchObject({code: "TARGET_NOT_FOUND"});

    await frameOwner.evaluate(`url => { const frame = document.createElement("iframe"); frame.src = url + "/child-form?id=prepare"; document.body.append(frame); }`, [childBaseUrl]);
    const preparedFrame = await frameOwner.waitForFrame({title: "prepare"}, {timeoutMs: 5_000});
    await frameOwner.prepare();
    await expect(preparedFrame.title()).rejects.toMatchObject({code: "DRIVER_CLOSED"});
    await frameOwner.close();
    expect(await session.title()).toBe("");
  });

  it("drives an out-of-process iframe through its own renderer target", async () => {
    const isolatedChrome = await startSharedBrowser({executable: daemonExecutable!, chromeArgs: ["--site-per-process"], output: () => {}});
    let isolatedBrowser: Browser | undefined;
    try {
      isolatedBrowser = await connect({daemonExecutable: daemonExecutable!, chromeConnection: isolatedChrome.connection, artifactDir});
      expect(isolatedBrowser.launch.chromeArgs).toContain("--site-per-process");
      const owner = await isolatedBrowser.openSession();
      const otherTab = await owner.newTab();
      await Promise.all([owner.navigate(baseUrl), otherTab.navigate(baseUrl)]);
      const oopifBaseUrl = childBaseUrl.replace("127.0.0.1", "localhost");
      await owner.evaluate(`url => {
        window.frameState = {id: "parent", count: 10};
        document.body.innerHTML = '<input id="parent-upload" type="file"><iframe id="oopif" style="width:360px;height:240px" src="' + url + '/child-form?id=oopif"></iframe><iframe id="peer" style="width:360px;height:240px" src="' + url + '/child-form?id=peer"></iframe>';
      }`, [oopifBaseUrl]);

      const frame = await owner.waitForFrame({title: "oopif", has: 'input[name="email"]'}, {timeoutMs: 5_000});
      const peer = await owner.waitForFrame({title: "peer"}, {timeoutMs: 5_000});
      expect(frame).toMatchObject({isFrame: true, frameUrl: `${oopifBaseUrl}/child-form?id=oopif`});
      expect(frame.targetId).not.toBe(owner.targetId);
      expect(frame.targetId).not.toBe("");
      expect(await frame.evaluate(`[window.frameState.id, window.frameState.count, frameLexical]`)).toEqual(["oopif", 1, "lexical-oopif"]);
      expect(await owner.evaluate(`window.frameState`)).toEqual({id: "parent", count: 10});

      await frame.locator('input[name="email"]').realistic().setValue("oopif@example.com");
      await frame.locator('button[type="submit"]').realistic().click();
      await frame.locator("#success").expectText("oopif@example.com");
      const upload = join(artifactDir, "oopif-upload.txt");
      await writeFile(upload, "oopif");
      await frame.locator("#frame-upload").setUploadFiles([upload]);
      expect(await frame.evaluate(`document.querySelector("#frame-upload").files[0].name`)).toBe("oopif-upload.txt");
      expect(await peer.locator('input[name="email"]').value()).toBe("");
      expect(await owner.evaluate(`document.querySelector("#parent-upload").files.length`)).toBe(0);
      expect(await otherTab.getByTestId("upload").value()).toBe("");

      await expect(frame.navigate(`${oopifBaseUrl}/child-form?id=elsewhere`)).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
      await expect(frame.addInitScript("window.fromFrameInitScript = true")).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
      await expect(frame.setOffline(true)).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
      await expect(frame.setUserAgent("BilobaFrame/1.0")).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
      await expect(frame.captureScreenshot()).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("capture the iframe element")});
      expect((await owner.locator("#oopif").captureScreenshot()).byteLength).toBeGreaterThan(0);

      await frame.close();
      expect(await owner.evaluate(`document.querySelector("#oopif").isConnected`)).toBe(true);
      expect(await peer.evaluate(`window.frameState.id`)).toBe("peer");
      expect(await otherTab.getByRole("heading", {name: "Biloba parity"}).text()).toBe("Biloba parity");

      const reopened = await owner.waitForFrame({title: "oopif"}, {timeoutMs: 5_000});
      await owner.evaluate(`url => { document.querySelector("#oopif").src = url + "/child-form?id=replaced"; }`, [oopifBaseUrl]);
      const replacement = await owner.waitForFrame({title: "replaced"}, {timeoutMs: 5_000});
      await expect(reopened.evaluate(`window.frameState.id`)).rejects.toMatchObject({code: "TARGET_NOT_FOUND"});
      expect(await replacement.evaluate(`window.frameState.id`)).toBe("replaced");
      await owner.navigate(baseUrl);
      await expect(replacement.waitForRequest({url: contains("/never")}, {timeoutMs: 100})).rejects.toMatchObject({code: "TARGET_NOT_FOUND"});
      expect(await otherTab.title()).toBe("");
    } finally {
      await isolatedBrowser?.close();
      await isolatedChrome.stop();
    }
  });

  it("captures raw screenshots and runs the visual baseline workflow through the real daemon", async () => {
    // Native controls can rasterize differently when Chrome moves a tab between foreground and
    // background. The full-page contract covers everything else; control captures are tested below.
    const nativeControlMasks = ["input", "select", "button"];
    await session.prepare();
    await session.navigate(baseUrl);
    const page = await session.captureScreenshot();
    expect([...page.subarray(0, 8)]).toEqual([137, 80, 78, 71, 13, 10, 26, 10]);
    const heading = await session.getByRole("heading", {name: "Biloba parity"}).captureScreenshot({mask: ["#count"]});
    expect([...heading.subarray(0, 8)]).toEqual([137, 80, 78, 71, 13, 10, 26, 10]);
    expect((await session.xpath(xpath("h1").withText("Biloba parity")).captureScreenshot()).byteLength).toBeGreaterThan(0);
    const path = await session.captureScreenshot({output: "path", name: "raw/page"});
    expect(path.startsWith(artifactDir)).toBe(true);
    expect((await readFile(path)).subarray(0, 8)).toEqual(Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]));

    // chromeConnection, not chromeWsUrl: a bare URL carries no launch metadata, so against full
    // headless Chrome the updater would skip the viewport emulation `session` gets and write
    // baselines at Chrome's un-emulated 1024x732 instead of 1024x768.
    const updater = await connect({daemonExecutable: daemonExecutable, chromeConnection: sharedBrowser.connection, artifactDir, screenshotBaselinesDir: baselineDir, updateScreenshots: true});
    const updateSession = await updater.openSession();
    await updateSession.navigate(baseUrl);
    const created = await updateSession.getByRole("heading", {name: "Biloba parity"}).expectScreenshot("visual/heading");
    expect(created.schemes[0]?.status).toBe("created");
    expect((await updateSession.expectScreenshot("visual/page", {mask: nativeControlMasks})).schemes[0]?.status).toBe("created");
    const unchanged = await updateSession.getByRole("heading", {name: "Biloba parity"}).expectScreenshot("visual/heading");
    expect(unchanged.schemes[0]?.status).toBe("unchanged");
    await updateSession.getByRole("heading", {name: "Biloba parity"}).expectScreenshot("visual/changed");
    await updateSession.evaluate(`document.querySelector("h1").style.background = "rgb(0, 0, 255)"`);
    const updated = await updateSession.getByRole("heading", {name: "Biloba parity"}).expectScreenshot("visual/changed");
    expect(updated.schemes[0]).toMatchObject({status: "updated", previousDiff: {match: false}});
    expect(updated.schemes[0]?.updateSummary).toContain("pixels changed");
    await updateSession.evaluate(`document.querySelector("h1").style.background = ""`);
    const schemes = await updateSession.getByRole("heading", {name: "Biloba parity"}).expectScreenshot("visual/schemes", {colorSchemes: ["light", "dark"]});
    expect(schemes.schemes.map(({scheme, status}) => [scheme, status])).toEqual([["light", "created"], ["dark", "created"]]);
    await updateSession.getByRole("heading", {name: "Biloba parity"}).expectScreenshot("visual/masked", {mask: ["h1"]});
    await updateSession.evaluate(`document.body.insertAdjacentHTML("beforeend", '<div id="tolerance" style="width:20px;height:20px;background:rgb(0,0,0)"></div>')`);
    await updateSession.locator("#tolerance").expectScreenshot("visual/tolerance");
    await updater.close();

    const matched = await session.getByRole("heading", {name: "Biloba parity"}).expectScreenshot("visual/heading");
    expect(matched.schemes[0]?.status).toBe("matched");
    // channelTolerance, not pixelTolerance: what varies between two captures of the same page is
    // rasterization noise - a small delta on many pixels. Chromium's inactive control outlines
    // vary by up to 16 channel levels even with their interiors masked. A pixel budget would
    // instead license a handful of pixels to change by any amount, which is exactly the small-glyph
    // or one-pixel-border regression worth catching.
    await expect(session.expectScreenshot("visual/page", {timeoutMs: 20_000, channelTolerance: 16, mask: nativeControlMasks})).resolves.toMatchObject({match: true});
    await expect(session.xpath(xpath("h1").withText("Biloba parity")).expectScreenshot("visual/heading")).resolves.toMatchObject({match: true});
    await expect(session.getByRole("heading", {name: "Biloba parity"}).expectScreenshot("visual/missing", {timeoutMs: 500})).rejects.toMatchObject({
      code: "VISUAL_BASELINE",
      visual: {match: false, schemes: [{status: "missing"}]},
    });
    await session.evaluate(`document.querySelector("h1").style.background = "rgb(0, 255, 0)"`);
    await expect(session.getByRole("heading", {name: "Biloba parity"}).expectScreenshot("visual/masked", {mask: ["h1"]})).resolves.toMatchObject({match: true});
    await session.evaluate(`document.querySelector("h1").style.background = ""`);
    await expect(session.getByRole("heading", {name: "Biloba parity"}).expectScreenshot("visual/schemes", {colorSchemes: ["light", "dark"]})).resolves.toMatchObject({match: true});
    await session.evaluate(`document.body.insertAdjacentHTML("beforeend", '<div id="tolerance" style="position:relative;width:20px;height:20px;background:rgb(0,0,0)"><i style="position:absolute;width:1px;height:1px;background:white"></i></div>')`);
    await expect(session.locator("#tolerance").expectScreenshot("visual/tolerance", {timeoutMs: 50, intervalMs: 10})).rejects.toMatchObject({code: "TIMEOUT"});
    await expect(session.locator("#tolerance").expectScreenshot("visual/tolerance", {pixelTolerance: 0.01})).resolves.toMatchObject({match: true});
    await session.evaluate(`document.querySelector("#tolerance").innerHTML = ""; document.querySelector("#tolerance").style.background = "rgb(1,1,1)"`);
    await expect(session.locator("#tolerance").expectScreenshot("visual/tolerance", {timeoutMs: 50, intervalMs: 10})).rejects.toMatchObject({code: "TIMEOUT"});
    await expect(session.locator("#tolerance").expectScreenshot("visual/tolerance", {channelTolerance: 1})).resolves.toMatchObject({match: true});
    await session.evaluate(`document.querySelector("h1").style.background = "rgb(255, 0, 0)"`);
    let mismatch: unknown;
    try { await session.getByRole("heading", {name: "Biloba parity"}).expectScreenshot("visual/heading", {timeoutMs: 100, intervalMs: 10}); } catch (error) { mismatch = error; }
    expect(mismatch).toMatchObject({
      code: "TIMEOUT",
      visual: {match: false, attemptCount: expect.any(Number), schemes: [{status: "mismatched", diagnosis: expect.stringContaining("differs from baseline")}]},
    });
    expect((mismatch as BilobaError).artifactPaths.some((entry) => entry.endsWith(".actual.png"))).toBe(true);
    expect((mismatch as BilobaError).artifactPaths.some((entry) => entry.endsWith(".diff.png"))).toBe(true);
    // The diagnosis and the artifact paths have to be in the message.  Carried only as error
    // properties they are invisible: Vitest renders message and stack, so a mismatch read as
    // "did not match" while the diff PNG sat on disk unmentioned.
    const rendered = (mismatch as BilobaError).message;
    expect(rendered).toContain("differs from baseline");
    expect(rendered).toMatch(/^diff: .*\.diff\.png$/m);
    expect(rendered).toMatch(/^actual: .*\.actual\.png$/m);
    expect(rendered).toMatch(/^baseline: .*\.png$/m);
  });

  it("records page errors and Chrome's own console messages", async () => {
    await session.prepare();
    await session.navigate(baseUrl);
    const live: string[] = [];
    const stop = session.onPageError((pageError) => live.push(pageError.message));
    await session.evaluate(`setTimeout(function explode() { throw new TypeError("parity boom") })`);
    const pageError = await session.expectPageError(contains("parity boom"), {timeoutMs: 2_000});
    expect(pageError.message).toBe("Uncaught TypeError: parity boom");
    expect(pageError.stack[0]).toMatchObject({functionName: "explode"});
    expect(pageError.line).toBeGreaterThanOrEqual(0);
    expect((await session.pageErrors()).map(({message}) => message)).toEqual(["Uncaught TypeError: parity boom"]);
    await expect.poll(() => live, {timeout: 2_000}).toEqual(["Uncaught TypeError: parity boom"]);
    stop();

    await session.evaluateAsync(`fetch("/not-found").then(response => response.text())`);
    await session.evaluate(`console.error("page's own error")`);
    await expect.poll(async () => (await session.consoleMessages()).map(({source, type}) => `${source}:${type}`), {timeout: 2_000}).toEqual(expect.arrayContaining(["network:error", ":error"]));

    await session.prepare();
    expect(await session.pageErrors()).toEqual([]);
  });

  it("preserves capture warnings and visual lifecycle state across cancellation", async () => {
    screenshotWarnings.length = 0;
    await session.prepare();
    await session.navigate(baseUrl);
    await session.evaluate(`document.body.insertAdjacentHTML("beforeend", '<div id="clip" style="width:20px;height:20px;overflow:hidden"><div id="clipped" style="margin-top:40px;width:10px;height:10px;background:red"></div></div>')`);
    const clipped = await session.locator("#clipped").captureScreenshot();
    expect(clipped.byteLength).toBeGreaterThan(0);
    expect(screenshotWarnings.some((warning) => warning.includes("clipped"))).toBe(true);

    await session.evaluate(`document.body.insertAdjacentHTML("beforeend", '<style>@keyframes visual-red {from{background:#a00}to{background:#a00}} #animated-visual{width:40px;height:30px;background:#0a0;animation:visual-red 100000s linear forwards}</style><div id="animated-visual"></div>')`);
    // A plain capture leaves the page running, as Go's does; frozen is expectScreenshot's freeze.
    const plain = await session.locator("#animated-visual").captureScreenshot();
    const frozen = await session.locator("#animated-visual").captureScreenshot({frozen: true});
    expect(plain).not.toEqual(frozen);
    expect(await session.evaluate(`document.querySelectorAll("#_biloba-freeze").length`)).toBe(0);
    expect(await session.locator("#animated-visual").captureScreenshot({hideCaret: true})).toEqual(plain);
    expect(await session.evaluate(`document.querySelectorAll("#_biloba-caret").length`)).toBe(0);

    const {width, height} = await session.evaluate<{width: number; height: number}>(`({width: Math.round(visualViewport.width), height: Math.round(visualViewport.height)})`);
    expect(pngSize(await session.captureScreenshot({viewport: true}))).toEqual({width, height});
    expect(pngSize(await session.captureScreenshot({clip: {x: 2, y: 3, width: 30, height: 20}}))).toEqual({width: 30, height: 20});
    await expect(session.captureScreenshot({clip: {x: 0, y: height - 5, width: 10, height: 10}})).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("reaches outside")});
    await session.evaluate(`document.body.insertAdjacentHTML("beforeend", '<div id="below-fold" style="margin-top:3000px;width:10px;height:10px"></div>')`);
    await expect(session.locator("#below-fold").captureScreenshot({viewport: true})).rejects.toMatchObject({message: expect.stringContaining("not entirely in the viewport")});
    await session.evaluate(`document.querySelector("#below-fold").remove()`);

    await session.setMedia({colorScheme: "dark", reducedMotion: "reduce"});
    const before = await session.evaluate(`[matchMedia("(prefers-color-scheme: dark)").matches, matchMedia("(prefers-reduced-motion: reduce)").matches]`);
    expect(before).toEqual([true, true]);
    await expect(session.getByRole("heading", {name: "Biloba parity"}).expectScreenshot("visual/schemes", {colorSchemes: ["light", "dark"]})).resolves.toMatchObject({match: true});
    expect(await session.evaluate(`[matchMedia("(prefers-color-scheme: dark)").matches, matchMedia("(prefers-reduced-motion: reduce)").matches]`)).toEqual([true, true]);

    await session.evaluate(`_biloba.fontsReady = () => new Promise(() => {})`);
    const controller = new AbortController();
    setTimeout(() => controller.abort("cancel visual capture"), 30);
    await expect(session.captureScreenshot({signal: controller.signal, timeoutMs: 2_000})).rejects.toMatchObject({code: "CANCELLED"});
    await session.navigate(baseUrl);
    expect(await session.evaluate("1 + 1")).toBe(2);
  });

  describe("WebGL", () => {
    const highFidelity = process.env.BILOBA_TEST_HIGH_FIDELITY === "true";

    it("creates a context in the default browser, which was launched with --enable-unsafe-swiftshader", async () => {
      const tab = await browser.openSession();
      await tab.navigate(`${baseUrl}/webgl.html`);

      expect(await tab.evaluate("window.webglOK")).toBe(true);
      expect(await tab.evaluate<string>("window.webglRenderer")).not.toBe("");
      expect(sharedBrowser.launch.chromeArgs).toContain("--enable-unsafe-swiftshader");
      await tab.close();
    });

    it("passes no flag when chromeSwiftShader: false, and says which Chrome it launched", async () => {
      const notices: string[] = [];
      const isolated = await startSharedBrowser({executable: daemonExecutable!, chromeSwiftShader: false, output: (text) => notices.push(text), ...(highFidelity && {mode: "headless" as const})});
      try {
        expect(isolated.launch.chromeArgs).not.toContain("--enable-unsafe-swiftshader");
        expect(notices).toEqual([expect.stringMatching(/^Biloba: using (chrome-headless-shell|full Chrome) \w*Chrome\/\d+\.\d+\.\d+\.\d+ \(.+\)\n$/)]);
      } finally {
        await isolated.stop();
      }
    });

    // Chrome 159 dropped the implicit SwiftShader fallback.  Full headless Chrome can render on a
    // hardware GPU instead (it does on macOS and Windows), which keeps WebGL without the flag, and an
    // older shell still falls back to SwiftShader.
    it.skipIf(highFidelity)("has no context when chromeSwiftShader: false turns the flag off, except on Windows, which has a software renderer of its own", async (context) => {
      const major = Number(/\/(\d+)\./.exec(sharedBrowser.launch.chromeProduct ?? "")?.[1]);
      if (!(major >= 159)) context.skip();
      const isolated = await startSharedBrowser({executable: daemonExecutable!, chromeSwiftShader: false, output: () => {}});
      let worker: Browser | undefined;
      try {
        worker = await connect({daemonExecutable: daemonExecutable!, chromeConnection: isolated.connection, artifactDir});
        const tab = await worker.openSession();
        await tab.navigate(`${baseUrl}/webgl.html`);
        const windows = process.platform === "win32";
        expect(await tab.evaluate("window.webglOK")).toBe(windows);
        // WARP, the software renderer that is part of Direct3D 11
        if (windows) expect(await tab.evaluate<string>("window.webglRenderer")).toContain("Microsoft Basic Render Driver");
      } finally {
        await worker?.close();
        await isolated.stop();
      }
    });

    const rendererOf = async (host: Browser) => {
      const tab = await host.openSession();
      try {
        await tab.navigate(`${baseUrl}/webgl.html`);
        return await tab.evaluate<string>("window.webglRenderer");
      } finally {
        await tab.close();
      }
    };

    // Skipped in the high-fidelity lane because full headless Chrome renders on the GPU on macOS and
    // Windows without being asked, and on Linux because CI runners have no GPU to leave unused.
    it.skipIf(process.platform === "linux" || highFidelity)("renders in SwiftShader by default, whether or not there is a GPU", async () => {
      expect(await rendererOf(browser)).toContain("SwiftShader");
    });

    // A Linux or Windows machine may have no GPU, as CI runners do not; only a Mac is known to have one.
    it.skipIf(process.platform !== "darwin")("renders on the GPU, not in SwiftShader, when chromeGPU: true", async () => {
      const accelerated = await startSharedBrowser({executable: daemonExecutable!, chromeGPU: true, output: () => {}});
      let worker: Browser | undefined;
      try {
        expect(accelerated.launch.chromeArgs).toContain("--enable-gpu");
        worker = await connect({daemonExecutable: daemonExecutable!, chromeConnection: accelerated.connection, artifactDir});
        expect(await rendererOf(worker), "chromeGPU: true should render on this Mac's GPU; a SwiftShader renderer means Chrome could not use it (a VM, or a blocklisted GPU)").not.toContain("SwiftShader");
      } finally {
        await worker?.close();
        await accelerated.stop();
      }
    });

    it("names the Chrome in the failure diagnostics", async () => {
      expect(sharedBrowser.launch.chromeProduct).toMatch(/Chrome\/\d+\./);
      const diagnostics = await session.captureDiagnostics({purpose: "failure"});
      expect(sharedBrowser.launch.chromeExecutable).toBeTruthy();
      expect(diagnostics.chrome).toBe(`${sharedBrowser.launch.chromeProduct} (${sharedBrowser.launch.chromeExecutable})`);
    });
  });

  describe("the pointer", () => {
    type PointerEvent = {type: string; pointerType: string; buttons: number; x: number; y: number; pressure: number};
    const pointerLog = async (on: Session) => await on.evaluate<PointerEvent[]>("window.pointerLog");
    // On Linux, chrome-headless-shell moves the mouse to (0, 0) when a page from a new site renders its
    // first frame, so the log starts once the page has rendered two (see settlePointerLog in pointer_test.go).
    const settle = async (on: Session) => { await on.expectEvaluation("window.framesRendered", true); await on.evaluate("window.pointerLog = []"); };
    const event = (type: string, pointerType: string, buttons: number, x: number, y: number) => expect.objectContaining({type, pointerType, buttons, x: expect.closeTo(x, 0), y: expect.closeTo(y, 0)});
    let tab: Session;

    beforeAll(async () => { tab = await browser.openSession(); });
    afterAll(async () => { await tab.close(); });

    it("dispatches real moves, presses, and releases, with buttons=1 while pressed", async () => {
      await tab.navigate(`${baseUrl}/pointer.html`);
      await settle(tab);
      const p = tab.pointer();
      await p.moveTo(30, 30);
      await p.down();
      await p.moveTo(60, 40);
      await p.moveTo(90, 50);
      await p.up();
      await p.moveTo(100, 60);
      expect(await pointerLog(tab)).toEqual([
        event("pointermove", "mouse", 0, 30, 30), event("pointerdown", "mouse", 1, 30, 30), event("pointermove", "mouse", 1, 60, 40),
        event("pointermove", "mouse", 1, 90, 50), event("pointerup", "mouse", 0, 90, 50), event("pointermove", "mouse", 0, 100, 60),
      ]);
    });

    it("dispatches pen events with pressure while the pen touches", async () => {
      await tab.navigate(`${baseUrl}/pointer.html`);
      await settle(tab);
      const pen = tab.pointer({type: "pen"});
      await pen.moveTo(30, 30);
      await pen.down();
      await pen.moveTo(60, 40);
      await pen.up();
      const log = await pointerLog(tab);
      expect(log).toEqual([event("pointermove", "pen", 0, 30, 30), event("pointerdown", "pen", 1, 30, 30), event("pointermove", "pen", 1, 60, 40), event("pointerup", "pen", 0, 60, 40)]);
      expect(log.map(({pressure}) => pressure)).toEqual([0, 0.5, 0.5, 0]);
    });

    it("moves to elements, polling for one that shows up late, and drags a slider", async () => {
      await tab.navigate(`${baseUrl}/pointer.html`);
      await settle(tab);
      const p = tab.pointer();
      await p.moveToElement("#pad");
      await p.moveToElement(tab.locator("#pad"), {position: {x: 5, y: 10}});
      await tab.evaluate(`setTimeout(() => { let d = document.createElement("div"); d.id = "late"; d.style.cssText = "position:absolute;left:300px;top:300px;width:40px;height:40px"; document.body.appendChild(d) }, 200)`);
      await p.moveToElement("#late");
      expect(await pointerLog(tab)).toEqual([event("pointermove", "mouse", 0, 120, 60), event("pointermove", "mouse", 0, 25, 30), event("pointermove", "mouse", 0, 320, 320)]);

      await p.moveToElement("#track", {position: {x: 0, y: 10}});
      await p.down();
      await p.moveTo(70, 170);
      expect(await tab.locator("#track").getAttribute("data-value")).toBe("25");
      await p.moveTo(170, 170);
      await p.up();
      expect(await tab.locator("#track").getAttribute("data-value")).toBe("75");
    });

    it("does not scroll, fails on a missing element at the deadline, and refuses a second press", async () => {
      await tab.navigate(`${baseUrl}/pointer.html`);
      await settle(tab);
      const p = tab.pointer();
      await expect(p.moveToElement("#far", {immediate: true})).rejects.toMatchObject({code: "TIMEOUT", daemonDetail: expect.stringContaining("the pointer does not scroll")});
      expect(await tab.evaluate("window.scrollY")).toBe(0);
      await expect(p.moveToElement("#missing", {timeoutMs: 150})).rejects.toMatchObject({code: "TIMEOUT"});
      await expect(p.up()).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("the pointer is not pressed")});
      await p.down();
      await expect(p.down()).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("the pointer is already pressed")});
      await p.up();
      expect(await pointerLog(tab)).toEqual([event("pointerdown", "mouse", 1, 0, 0), event("pointerup", "mouse", 0, 0, 0)]);
    });

    it("works in a cross-origin frame's viewport", async () => {
      await tab.navigate(baseUrl);
      await tab.evaluate(`url => { document.body.innerHTML = '<iframe style="position:absolute;left:100px;top:120px;width:360px;height:260px;border:6px solid black"></iframe>'; document.querySelector("iframe").src = url }`, [`${childBaseUrl}/pointer.html`]);
      const frame = await tab.waitForFrame({has: "#pad"}, {timeoutMs: 5_000});
      await settle(frame);
      const p = frame.pointer();
      await p.moveTo(30, 30);
      await p.down();
      await p.moveToElement("#pad", {position: {x: 100, y: 40}});
      await p.up();
      expect(await pointerLog(frame)).toEqual([event("pointermove", "mouse", 0, 30, 30), event("pointerdown", "mouse", 1, 30, 30), event("pointermove", "mouse", 1, 120, 60), event("pointerup", "mouse", 0, 120, 60)]);
      await expect(p.moveToElement(tab.locator("#pad"))).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    });

    it("is released by prepare() when a test leaves it pressed, and starts again at (0, 0)", async () => {
      await tab.navigate(`${baseUrl}/pointer.html`);
      await settle(tab);
      await tab.evaluate(`document.addEventListener("pointerup", () => navigator.sendBeacon("/released"))`);
      pointerReleases = 0;
      const p = tab.pointer();
      await p.moveTo(40, 40);
      await p.down();
      await tab.prepare();
      await expect.poll(() => pointerReleases).toBe(1);
      await tab.navigate(`${baseUrl}/pointer.html`);
      await settle(tab);
      await p.down();
      await p.up();
      expect(await pointerLog(tab)).toEqual([event("pointerdown", "mouse", 1, 0, 0), event("pointerup", "mouse", 0, 0, 0)]);
    });
  });

  // realistic_test.go's "realistic DragTo inside a scroll container": both endpoints are measured at one
  // scroll position, so a drag lands where it was aimed, and one whose endpoints never share the pane
  // fails naming both rather than pressing and releasing at one point (a click on the target).
  describe("realistic dragTo inside a scroll container", () => {
    let tab: Session;

    beforeAll(async () => { tab = await browser.openSession(); });
    afterAll(async () => { await tab.close(); });
    beforeEach(async () => {
      await tab.setWindowSize(800, 600); // pins the pane's band, so which rows can share it is the same everywhere
      await tab.navigate(`${baseUrl}/realistic_dragging.html`);
    });

    it("drags between rows already in the pane's band, to a row the pane has to scroll to, and across two panes", async () => {
      for (const [source, target] of [["#row-4", "#row-7"], ["#row-4", "#row-9"], ["#row-4", "#other-10"]] as const) {
        await tab.navigate(`${baseUrl}/realistic_dragging.html`);
        await tab.locator(source).realistic().dragTo(target);
        await tab.locator("#drag-result").expectText(`${source.slice(1)} -> ${target.slice(1)}`);
      }
    });

    it("fails, naming both endpoints, when no scroll position can show them together", async () => {
      const failure = await tab.locator("#row-1").realistic().dragTo("#row-20", {timeoutMs: 300, intervalMs: 150}).catch((error: unknown) => error);
      expect(failure).toMatchObject({code: "TIMEOUT"});
      const reasons = JSON.stringify((failure as BilobaError).trajectory);
      expect(reasons).toContain("could not put both drag endpoints on screen at the same time");
      expect(reasons).toContain("#row-1");
      expect(reasons).toContain("#row-20");
      expect(reasons).toContain("scrolled out of view inside div#list");
      expect(await tab.locator("#drag-result").textContent()).toBe("none");
      expect(await tab.locator("#press-count").textContent()).toBe("0");
    });
  });

  describe("realistic radios", () => {
    let tab: Session;

    beforeAll(async () => { tab = await browser.openSession(); });
    afterAll(async () => { await tab.close(); });
    beforeEach(async () => { await tab.navigate(`${baseUrl}/realistic.html`); });

    // the ids of the elements Chrome itself clicked, in order (the fixtures record isTrusted clicks)
    const trustedClicks = async () => await tab.evaluate<string[]>("window.trustedClicks");

    it("selects the option holding the value with one real click, and sends none when it is already selected", async () => {
      const sizes = tab.locator("#size-radios input");
      await sizes.realistic().setValue("large");
      await tab.locator("#size-radios input[value=large]").expectChecked();
      await tab.locator("#size-changed").expectText("large");
      expect(await trustedClicks()).toEqual(["size-large"]);

      await sizes.realistic().setValue("small");
      expect(await sizes.value()).toBe("small");
      await tab.locator("#size-changed").expectText("small");
      expect(await trustedClicks()).toEqual(["size-large", "size-small"]);

      await tab.evaluate("document.getElementById('size-changed').textContent = 'reset'");
      await sizes.realistic().setValue("small");
      await tab.locator("#size-radios input[value=large]").realistic().setValue("small");
      await tab.locator("#size-changed").expectText("reset");
      expect(await trustedClicks()).toEqual(["size-large", "size-small"]);
    });

    it("clicks the radio in the form it was asked about when two forms have a same-named group", async () => {
      await tab.navigate(`${baseUrl}/radio_groups.html`);
      await tab.locator("#b-red").realistic().setValue("red");
      expect(await trustedClicks()).toEqual(["b-red"]);
      await tab.locator("#b-red").expectChecked();
      expect(await tab.locator("#a-red").value()).toBeNull();
      expect(await tab.locator("#loose-red").value()).toBeNull();

      await tab.locator("#b-red").realistic().setValue("red"); // already selected: no second click
      await tab.locator("#a-blue").realistic().setValue("red");
      expect(await trustedClicks()).toEqual(["b-red", "a-red"]);
      expect(await tab.locator("#b-blue").value()).toBe("red");
    });

    it("sets a group outside any form, a value with a quote in it, and a radio with no value attribute", async () => {
      await tab.navigate(`${baseUrl}/radio_groups.html`);
      await tab.locator("#loose-red").realistic().setValue("blue");
      await tab.locator("#quote-slash").realistic().setValue('say "hi"');
      await tab.locator("#agree-no").realistic().setValue("on");
      expect(await trustedClicks()).toEqual(["loose-blue", "quote-double", "agree-on"]);
      expect(await tab.locator("#loose-red").value()).toBe("blue");
      expect(await tab.locator("#quote-slash").value()).toBe('say "hi"');
      expect(await tab.locator("#agree-no").value()).toBe("on");
      expect(await tab.locator("#b-red").value()).toBe("blue"); // form B's own selection was not touched
    });

    it("clicks only the reachable matches of a realistic clickAll, skipping a covered and a disabled one", async () => {
      await tab.locator(".reach-btn").realistic().clickAll();
      expect(await trustedClicks()).toEqual(["reach-open"]);
    });

    it("refuses a radio its fieldset disables, and clicks nothing", async () => {
      await tab.navigate(`${baseUrl}/disabled_fieldset.html`);
      const failure = await tab.locator("#locked-a").realistic().setValue("b", {timeoutMs: 60, intervalMs: 5}).catch((error: unknown) => error);
      expectTimedOutAction(failure, {locator: `locator("#locked-a")`, operation: "setValue"});
      expect(await trustedClicks()).toEqual([]);
    });

    it("refuses an offset click or tap on a control its fieldset disables, and acts on the enabled legend's button", async () => {
      await tab.navigate(`${baseUrl}/disabled_fieldset.html`);
      const fast = {timeoutMs: 60, intervalMs: 5};
      const click = await tab.locator("#locked-btn").realistic().click({position: {x: 5, y: 5}, ...fast}).catch((error: unknown) => error);
      expectTimedOutAction(click, {locator: `locator("#locked-btn")`, operation: "click"});
      const tap = await tab.locator("#locked-btn").realistic().tap({position: {x: 5, y: 5}, ...fast}).catch((error: unknown) => error);
      expectTimedOutAction(tap, {locator: `locator("#locked-btn")`, operation: "tap"});
      expect(await trustedClicks()).toEqual([]);
      await tab.locator("#result").expectText("none");

      await tab.locator("#legend-btn").realistic().click({position: {x: 5, y: 5}});
      await tab.locator("#result").expectText("legend-btn");
    });

    describe("typed text values", () => {
      const typed = async (value: SerializableValue) => {
        await tab.locator("#text-input").realistic().setValue(value);
        return await tab.locator("#text-input").value();
      };

      it("types a number as the digits it was written with, a boolean as true or false, and null as nothing", async () => {
        expect(await typed(12345678901)).toBe("12345678901");
        expect(await typed(1.5)).toBe("1.5");
        expect(await typed(true)).toBe("true");
        expect(await typed(null)).toBe("");
      });

      it("refuses an option label on anything but a select, and a checkbox value that is not a boolean, at once in either mode", async () => {
        const started = Date.now();
        const refusals: [string, SerializableValue, RegExp][] = [
          ["#text-input", optionLabel("Sonnet"), /ValueLabel is only supported for <select> elements/],
          ["#check-input", "yes", /checkboxes only accept boolean values/i],
        ];
        for (const [selector, value, message] of refusals) {
          for (const locator of [tab.locator(selector), tab.locator(selector).realistic()]) {
            await expect(locator.setValue(value, {timeoutMs: 10_000})).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringMatching(message)});
          }
        }
        expect(Date.now() - started).toBeLessThan(5_000);
        expect(await tab.locator("#text-input").value()).toBe("old");
        expect(await tab.locator("#check-input").value()).toBe(false);
      });
    });

    it("sets a custom-styled radio whose native input is transparent and laid over its label", async () => {
      await tab.locator("#styled-radios input").realistic().setValue("blue");
      await tab.locator("#styled-radios input[value=blue]").expectChecked();
      expect(await tab.locator("#styled-radios input").value()).toBe("blue");
    });

    it("refuses to click a radio an overlay covers, unlike plain setValue", async () => {
      const fits = tab.locator("#covered-radios input");
      await fits.setValue("loose");
      expect(await fits.value()).toBe("loose");
      await fits.setValue("snug");

      const failure = await fits.realistic().setValue("loose", {timeoutMs: 60, intervalMs: 5}).catch((error: unknown) => error);
      expectTimedOutAction(failure, {locator: `locator("#covered-radios input")`, operation: "setValue"});
      expect(await fits.value()).toBe("snug");
    });
  });

  it("middle-clicks with auxclick, except on Windows, where the click starts Chrome's autoscroll unless the page prevents its mousedown", async () => {
    const tab = await browser.openSession();
    try {
      await tab.navigate(`${baseUrl}/realistic.html`);
      await tab.locator("#aux-guarded-btn").realistic().middleClick();
      await tab.locator("#aux-events").expectText("mousedown mouseup auxclick");

      await tab.navigate(`${baseUrl}/realistic.html`);
      await tab.locator("#aux-btn").realistic().middleClick();
      await tab.locator("#aux-events").expectText(process.platform === "win32" ? "mousedown mouseup" : "mousedown mouseup auxclick");
      await tab.locator("#aux-result").expectText(process.platform === "win32" ? "no" : "middle");
    } finally {
      await tab.close();
    }
  });

  describe("saying why a realistic click was refused", () => {
    let tab: Session;
    const fast = {timeoutMs: 300, intervalMs: 5};

    beforeAll(async () => { tab = await browser.openSession(); });
    afterAll(async () => { await tab.close(); });
    beforeEach(async () => { await tab.navigate(`${baseUrl}/realistic.html`); });

    // the reason the attempts gave for retrying (the last attempt is usually cut off by the deadline, which says nothing about the page)
    const refusedWith = async (attempt: Promise<unknown>) => {
      const failure = await attempt.then(() => undefined, (error: unknown) => error);
      expect(failure).toMatchObject({code: "TIMEOUT"});
      const reasons = (failure as BilobaError).trajectory.map((entry) => entry.retryReason ?? "").filter((reason) => !reason.includes("context deadline exceeded"));
      expect(reasons.length).toBeGreaterThan(0);
      return reasons[reasons.length - 1] ?? "";
    };

    it("names the element covering the centre of the target", async () => {
      const reason = await refusedWith(tab.locator("#covered-btn").realistic().click(fast));
      expect(reason).toContain("hit-test at its centre → viewport (");
      expect(reason).toContain("landed on div#cover, not the target; target rect ");
      expect(reason).not.toContain("ancestor");
    });

    it("names the offset, for a click or a tap", async () => {
      expect(await refusedWith(tab.locator("#covered-btn").realistic().click({position: {x: 3, y: 4}, ...fast}))).toContain("hit-test at offset (3,4) → viewport (");
      expect(await refusedWith(tab.locator("#covered-btn").realistic().tap({position: {x: 3, y: 4}, ...fast}))).toContain("hit-test at offset (3,4) → viewport (");
    });

    it("says an ancestor is what a rounded corner hit-tests to, rather than an overlay", async () => {
      const reason = await refusedWith(tab.locator("#round-btn").realistic().click({position: {x: 2, y: 2}, ...fast}));
      expect(reason).toContain('landed on div#round-wrap.round-wrap[data-testid="round-wrap"], not the target; target rect ');
      expect(reason).toContain("(an ancestor of the target, likely a rounded corner, padding or a non-hit-testable part of the target at that point)");
      expect(reason).not.toContain("pixel-snapped"); // 2px from the edge is not on it
    });

    it("says to move the offset inward when a point sits on the edge of an inline span", async () => {
      const {width} = await tab.locator("#inline-span").boundingBox();
      const reason = await refusedWith(tab.locator("#inline-span").realistic().click({position: {x: width + 0.5, y: 4}, ...fast}));
      expect(reason).toContain("landed on p#inline-p, not the target");
      expect(reason).toContain("(an ancestor of the target");
      expect(reason).toContain("text and inline boxes hit-test against pixel-snapped bounds; move the offset inward");
    });

    it("says the point is outside the viewport", async () => {
      expect(await refusedWith(tab.locator("#plain-btn").realistic().click({position: {x: 5000, y: 5}, ...fast}))).toContain("the point is outside the viewport (it is at (");
    });

    it("says the target is disabled, including through a disabled fieldset", async () => {
      expect(await refusedWith(tab.locator("#disabled-btn").realistic().click(fast))).toContain("the target is disabled");
      await tab.navigate(`${baseUrl}/disabled_fieldset.html`);
      expect(await refusedWith(tab.locator("#locked-btn").realistic().click({position: {x: 5, y: 5}, ...fast}))).toContain("the target is disabled");
      expect(await refusedWith(tab.locator("#locked-btn").realistic().tap(fast))).toContain("the target is disabled");
    });

    it("names what the embedding page puts over a frame's element", async () => {
      await tab.navigate(`${baseUrl}/realistic_frame_overlay.html`);
      await tab.locator("#frame >>> #in-btn").expectVisible();
      expect(await refusedWith(tab.locator("#frame >>> #in-btn").realistic().click(fast))).toContain("the point is covered in the embedding document by div#overlay");
    });
  });

  describe("realistic actions through a transformed same-origin frame", () => {
    let tab: Session;
    const fast = {timeoutMs: 300, intervalMs: 5};

    beforeAll(async () => { tab = await browser.openSession(); });
    afterAll(async () => { await tab.close(); });
    beforeEach(async () => {
      await tab.navigate(`${baseUrl}/realistic_frame_scaled.html`);
      for (const frame of ["scaled", "rotated", "plain"]) await tab.locator(`#${frame} >>> #near`).expectVisible();
    });

    const trustedClicks = async () => await tab.evaluate<string[]>("window.trustedClicks");

    it("clicks the right control through a frame scaled to half size, as through one that is not", async () => {
      await tab.locator("#scaled >>> #near").realistic().click();
      await tab.locator("#scaled >>> #far").realistic().click();
      await tab.locator("#plain >>> #near").realistic().click();
      expect(await trustedClicks()).toEqual(["scaled:near", "scaled:far", "plain:near"]);
    });

    it("clicks the right control at an offset, and taps it", async () => {
      await tab.locator("#scaled >>> #far").realistic().click({position: {x: 10, y: 10}});
      await tab.locator("#scaled >>> #near").realistic().tap({position: {x: 10, y: 10}});
      expect(await trustedClicks()).toEqual(["scaled:far", "scaled:near"]);
    });

    it("refuses a rotated frame, and says why", async () => {
      const failure = await tab.locator("#rotated >>> #near").realistic().click(fast).catch((error: unknown) => error);
      expectTimedOutAction(failure, {locator: `locator("#rotated >>> #near")`, operation: "click"});
      expect(JSON.stringify((failure as BilobaError).trajectory)).toContain("the frame is rotated or skewed; realistic clicks can't map points through it");
      expect(await trustedClicks()).toEqual([]);
    });
  });

  describe("realistic clicks the page changes when the pointer arrives", () => {
    let tab: Session;
    const fast = {timeoutMs: 300, intervalMs: 5};

    beforeAll(async () => { tab = await browser.openSession(); });
    afterAll(async () => { await tab.close(); });
    beforeEach(async () => {
      await tab.navigate(`${baseUrl}/realistic_pointer_races.html`);
      await tab.locator("#enter-box").expectVisible();
    });

    const trustedClicks = async () => await tab.evaluate<string[]>("window.trustedClicks");
    const reasons = (failure: unknown) => (failure as BilobaError).trajectory.map((entry) => entry.retryReason ?? "").join("\n");

    it("leaves a checkbox alone that the page checks when the pointer arrives", async () => {
      await tab.locator("#enter-box").realistic().setValue(true);
      await tab.locator("#enter-box").expectChecked();
      expect(await trustedClicks()).toEqual([]); // a click now would have unchecked it
    });

    it("leaves a radio alone that the page selects when the pointer arrives", async () => {
      await tab.locator("#enter-radios input").realistic().setValue("b");
      await tab.locator("#enter-b").expectChecked();
      expect(await trustedClicks()).toEqual([]);
    });

    it("refuses a click on a button the page covers when the pointer arrives, and says so", async () => {
      const failure = await tab.locator("#cover-btn").realistic().click(fast).catch((error: unknown) => error);
      expectTimedOutAction(failure, {locator: `locator("#cover-btn")`, operation: "click"});
      expect(reasons(failure)).toContain("the page changed the target when the pointer moved onto it: ");
      expect(reasons(failure)).toContain("landed on div#move-cover, not the target");
      expect(await trustedClicks()).toEqual([]);
    });

    it("refuses a click on a button the page disables when the pointer arrives", async () => {
      const failure = await tab.locator("#disable-btn").realistic().click(fast).catch((error: unknown) => error);
      expectTimedOutAction(failure, {locator: `locator("#disable-btn")`, operation: "click"});
      expect(reasons(failure)).toContain("the page changed the target when the pointer moved onto it: ");
      expect(reasons(failure)).toContain("the target is disabled");
      expect(await trustedClicks()).toEqual([]);
    });

    it("starts again when the page moves the button away, and clicks it where it went", async () => {
      await tab.locator("#shift-btn").realistic().click();
      expect(await trustedClicks()).toEqual(["shift-btn"]);
    });
  });

  describe("realistic actions the page interferes with", () => {
    let tab: Session;
    const fast = {timeoutMs: 100, intervalMs: 5};

    beforeAll(async () => { tab = await browser.openSession(); });
    afterAll(async () => { await tab.close(); });

    const trustedClicks = async () => await tab.evaluate<string[]>("window.trustedClicks");

    describe("through a same-origin frame the page covers", () => {
      beforeEach(async () => {
        await tab.navigate(`${baseUrl}/realistic_frame_overlay.html`);
        await tab.locator("#frame >>> #in-btn").expectVisible();
      });

      it("refuses to click an element, and clicks it once the cover is gone", async () => {
        const failure = await tab.locator("#frame >>> #in-btn").realistic().click(fast).catch((error: unknown) => error);
        expectTimedOutAction(failure, {locator: `locator("#frame >>> #in-btn")`, operation: "click"});
        expect(await trustedClicks()).toEqual([]);
        await tab.locator("#frame >>> #in-result").expectText("no");

        await tab.evaluate("document.getElementById('overlay').remove()");
        await tab.locator("#frame >>> #in-btn").realistic().click();
        await tab.locator("#frame >>> #in-result").expectText("clicked");
        expect(await trustedClicks()).toEqual(["frame:in-btn"]);
      });

      it("refuses to click or tap at an offset, and acts once the cover is gone", async () => {
        const click = await tab.locator("#frame >>> #in-btn").realistic().click({position: {x: 20, y: 5}, ...fast}).catch((error: unknown) => error);
        expectTimedOutAction(click, {locator: `locator("#frame >>> #in-btn")`, operation: "click"});
        const tap = await tab.locator("#frame >>> #in-btn").realistic().tap({position: {x: 20, y: 5}, ...fast}).catch((error: unknown) => error);
        expectTimedOutAction(tap, {locator: `locator("#frame >>> #in-btn")`, operation: "tap"});
        expect(await trustedClicks()).toEqual([]);
        await tab.locator("#frame >>> #in-result").expectText("no");

        await tab.evaluate("document.getElementById('overlay').remove()");
        await tab.locator("#frame >>> #in-btn").realistic().click({position: {x: 20, y: 5}});
        await tab.locator("#frame >>> #in-result").expectText("clicked");
        expect(await trustedClicks()).toEqual(["frame:in-btn"]);

        await tab.evaluate("document.querySelector('#frame').contentDocument.getElementById('in-result').textContent = 'no'");
        await tab.locator("#frame >>> #in-btn").realistic().tap({position: {x: 20, y: 5}});
        await tab.locator("#frame >>> #in-result").expectText("clicked");
      });

      it("refuses an offset that something in the frame covers though the element's center is clear", async () => {
        await tab.evaluate("document.getElementById('overlay').remove()");
        const failure = await tab.locator("#frame >>> #in-btn").realistic().click({position: {x: 2, y: 2}, ...fast}).catch((error: unknown) => error);
        expectTimedOutAction(failure, {locator: `locator("#frame >>> #in-btn")`, operation: "click"});
        expect(await trustedClicks()).toEqual([]);

        await tab.locator("#frame >>> #in-btn").realistic().click(); // the center is clear
        expect(await trustedClicks()).toEqual(["frame:in-btn"]);
      });

      it("refuses to click a radio, and clicks it once the cover is gone", async () => {
        const failure = await tab.locator("#frame >>> input").realistic().setValue("two", fast).catch((error: unknown) => error);
        expectTimedOutAction(failure, {locator: `locator("#frame >>> input")`, operation: "setValue"});
        expect(await trustedClicks()).toEqual([]);
        expect(await tab.locator("#frame >>> input").value()).toBeNull();

        await tab.evaluate("document.getElementById('overlay').remove()");
        await tab.locator("#frame >>> input").realistic().setValue("two");
        expect(await tab.locator("#frame >>> input").value()).toBe("two");
        expect(await trustedClicks()).toEqual(["frame:pick-two"]);
      });
    });

    describe("a checkbox the page changes while it scrolls into view", () => {
      beforeEach(async () => {
        await tab.navigate(`${baseUrl}/realistic_radio_races.html`);
        await tab.locator("#race-box").expectVisible();
      });
      const onScroll = (js: string) => tab.evaluate(`window.onScrollOnce = () => {${js}}`);

      it("clicks a checkbox that needs toggling exactly once", async () => {
        await tab.locator("#race-box").realistic().setValue(true);
        expect(await tab.evaluate("document.getElementById('race-box').checked")).toBe(true);
        expect(await trustedClicks()).toEqual(["race-box@1"]);
      });

      it("sends no click when the page puts it in the desired state during the stability wait", async () => {
        await onScroll("document.getElementById('race-box').checked = true");
        await tab.locator("#race-box").realistic().setValue(true);
        expect(await tab.evaluate("document.getElementById('race-box').checked")).toBe(true); // a click now would toggle it off
        expect(await trustedClicks()).toEqual([]);
      });

      it("never clicks where a checkbox the page replaced used to be, and clicks its replacement once", async () => {
        await onScroll("replaceElsewhere('race-box')");
        await tab.locator("#race-box").realistic().setValue(true);
        expect(await tab.evaluate("document.getElementById('race-box').checked")).toBe(true);
        expect(await trustedClicks()).toEqual(["race-box@2"]);
      });

      it("sends no click when the subject stopped being a checkbox during the stability wait", async () => {
        await onScroll("document.getElementById('race-box').type = 'radio'"); // a radio takes a string, so the true is refused
        const failure = await tab.locator("#race-box").realistic().setValue(true, {timeoutMs: 200, intervalMs: 5}).catch((error: unknown) => error);
        expect(failure).toMatchObject({code: "TIMEOUT"});
        expect(await trustedClicks()).toEqual([]);
      });
    });

    describe("radios the page changes while they scroll into view", () => {
      beforeEach(async () => {
        await tab.navigate(`${baseUrl}/realistic_radio_races.html`);
        await tab.locator("#race-q").expectVisible(); // below the fold, but laid out
      });
      const onScroll = (js: string) => tab.evaluate(`window.onScrollOnce = () => {${js}}`);

      it("sends no click when the page selects the radio during the stability wait", async () => {
        await onScroll("document.getElementById('race-q').checked = true");
        await tab.locator("#race-p").realistic().setValue("q");
        expect(await tab.locator("#race-p").value()).toBe("q");
        expect(await trustedClicks()).toEqual([]);
      });

      it("never clicks where a radio the page replaced used to be, and clicks its replacement once", async () => {
        // a decoy now sits at the old radio's point and the replacement is a long way off, so a click sent
        // to the point measured before the wait lands on the decoy and is recorded as one
        await onScroll("replaceElsewhere('race-q')");
        await tab.locator("#race-p").realistic().setValue("q");
        expect(await tab.locator("#race-p").value()).toBe("q");
        expect(await trustedClicks()).toEqual(["race-q@2"]);
      });

      it("sends no click when the subject stopped being a radio during the stability wait", async () => {
        await onScroll("document.getElementById('race-p').type = 'checkbox'"); // a checkbox can never take "q", so the retry refuses it at once
        const failure = await tab.locator("#race-p").realistic().setValue("q", {timeoutMs: 10_000, intervalMs: 5}).catch((error: unknown) => error);
        expect(failure).toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("checkboxes only accept boolean values")});
        expect(await trustedClicks()).toEqual([]);
        expect(await tab.evaluate("document.getElementById('race-q').checked")).toBe(false);
      });
    });
  });

  describe("XPath results in document order", () => {
    let tab: Session;
    beforeAll(async () => { tab = await browser.openSession(); });
    afterAll(async () => { await tab.close(); });
    beforeEach(async () => { await tab.navigate(`${baseUrl}/xpath_order.html`); });

    // a union written in reverse document order: unordered evaluation may hand back either
    const reversed = () => tab.xpath(xpath("//p[@id='c'] | //p[@id='a'] | //p[@id='b']"));

    it("acts on the first match in document order, and lists every match in it", async () => {
      expect(await reversed().innerText()).toBe("Alpha");
      expect(await reversed().currentInnerTexts()).toEqual(["Alpha", "Beta", "Gamma"]);
    });

    it("expands an allMatches slot in document order", async () => {
      const boxes = await tab.boundingBoxes([allMatches(reversed())]);
      expect(boxes.map((box) => box.top)).toEqual([...boxes.map((box) => box.top)].sort((a, b) => a - b));
      expect(boxes).toHaveLength(3);
    });
  });

  describe("blurring and asserting on the focused element", () => {
    // fixtures/focus.html, the page focus_test.go drives
    const blurred = async (on: Session) => await on.evaluate<string[]>("window.blurred");
    let tab: Session;

    beforeAll(async () => { tab = await browser.openSession(); });
    afterAll(async () => { await tab.close(); });
    beforeEach(async () => { await tab.navigate(`${baseUrl}/focus.html`); });

    it("blurs the focused element, firing its blur handler", async () => {
      await tab.locator("#name").focus();
      await tab.locator("#name").expectFocused();
      await expect(tab.expectNothingFocused({timeoutMs: 40, intervalMs: 5})).rejects.toMatchObject({code: "TIMEOUT"});
      await tab.blurFocused();
      expect(await blurred(tab)).toEqual(["name"]);
      await tab.expectNothingFocused();
    });

    it("passes on a fresh page, and blurring with nothing focused succeeds", async () => {
      expect(await tab.evaluate("document.activeElement === document.body")).toBe(true);
      await tab.expectNothingFocused();
      await tab.blurFocused();
      expect(await blurred(tab)).toEqual([]);
      await tab.expectNothingFocused();
    });

    it("counts a null activeElement as nothing focused", async () => {
      await tab.evaluate(`Object.defineProperty(document, "activeElement", {configurable: true, get: () => null})`);
      await tab.expectNothingFocused();
      await tab.blurFocused();
    });

    it("names the focused element when the assertion times out", async () => {
      await tab.locator("#name").focus();
      const failure = await tab.expectNothingFocused({timeoutMs: 40, intervalMs: 5}).catch((error: unknown) => error);
      expect(failure).toMatchObject({code: "TIMEOUT", expected: "nothing focused", observed: "<input#name.search>"});
      expect((failure as Error).message).toContain("<input#name.search>");
    });

    it("polls: it passes once the page drops focus", async () => {
      await tab.locator("#name").focus();
      await tab.evaluate("setTimeout(() => document.activeElement.blur(), 100)");
      await tab.expectNothingFocused();
    });

    it("counts a focused iframe as something, and blurs it from the parent", async () => {
      await tab.evaluate(`document.getElementById("widget").focus()`);
      const failure = await tab.expectNothingFocused({timeoutMs: 40, intervalMs: 5}).catch((error: unknown) => error);
      expect(failure).toMatchObject({code: "TIMEOUT", observed: "<iframe#widget>"});
      await tab.blurFocused();
      await tab.expectNothingFocused();
      await tab.evaluate(`document.getElementById("widget").contentDocument.getElementById("iframe-btn").focus()`);
      await expect(tab.expectNothingFocused({timeoutMs: 40, intervalMs: 5})).rejects.toMatchObject({code: "TIMEOUT"});
      await tab.blurFocused();
      await tab.expectNothingFocused();
    });

    it("looks at, and blurs, a frame handle's own document", async () => {
      await tab.evaluate(`url => {
        const frame = document.createElement("iframe");
        frame.id = "remote";
        frame.src = url + "/child-form?id=remote";
        document.body.append(frame);
      }`, [childBaseUrl]);
      const remote = await tab.waitForFrame({title: "remote", has: 'input[name="email"]'}, {timeoutMs: 5_000});
      await remote.expectNothingFocused();
      await remote.locator('input[name="email"]').focus();
      const failure = await remote.expectNothingFocused({timeoutMs: 40, intervalMs: 5}).catch((error: unknown) => error);
      expect(failure).toMatchObject({code: "TIMEOUT", observed: "<input>"});
      // the embedding page sees the frame as the thing that holds focus
      expect(await tab.evaluate("document.activeElement.id")).toBe("remote");
      await expect(tab.expectNothingFocused({timeoutMs: 40, intervalMs: 5})).rejects.toMatchObject({code: "TIMEOUT"});
      await remote.blurFocused();
      await remote.expectNothingFocused();
    });
  });

  describe("typed keys", () => {
    // fixtures/key_events.html, the page keyboard_test.go types into
    const events = async (on: Session) => await on.evaluate<string[]>(`[...document.querySelectorAll("#events li")].map(li => li.innerText)`);
    let tab: Session;

    beforeAll(async () => { tab = await browser.openSession(); });
    afterAll(async () => { await tab.close(); });
    beforeEach(async () => { await tab.navigate(`${baseUrl}/key_events.html`); });

    it("types nothing, and fires no keypress or input, for a keydown the page cancels", async () => {
      await tab.locator("#cancels-enter").type(Keys.Enter);
      expect(await events(tab)).toEqual(["keydown:Enter", "keyup:Enter"]);
      expect(await tab.locator("#cancels-enter").value()).toBe("");
      await tab.locator("#cancels-every-key").type("a");
      expect(await events(tab)).toEqual(["keydown:Enter", "keyup:Enter", "keydown:a", "keyup:a"]);
      expect(await tab.locator("#cancels-every-key").value()).toBe("");
    });

    it("types Enter into a page that leaves the keydown alone", async () => {
      await tab.locator("#plain-textarea").type(Keys.Enter);
      expect(await events(tab)).toEqual(["keydown:Enter", "keypress:Enter", "beforeinput:insertLineBreak", "input:insertLineBreak", "keyup:Enter"]);
      expect(await tab.locator("#plain-textarea").value()).toBe("\n");
      await tab.locator("#solo-input").type(Keys.Enter);
      expect((await events(tab)).slice(5)).toEqual(["keydown:Enter", "keypress:Enter", "beforeinput:insertLineBreak", "submit", "keyup:Enter"]);
    });
  });

  describe("geometry that is not laid out yet, and geometry that moves", () => {
    // fixtures/geometry.html and fixtures/geometry_moving.html, the pages geometry_test.go reads
    let tab: Session;
    const fast = {timeoutMs: 200, intervalMs: 5};
    const retryReasons = (error: unknown) => (error as BilobaError).trajectory.map((attempt) => attempt.retryReason ?? "");

    beforeAll(async () => { tab = await browser.openSession(); });
    afterAll(async () => { await tab.close(); });

    describe("an element that is in the DOM but has no layout box", () => {
      beforeEach(async () => { await tab.navigate(`${baseUrl}/geometry.html`); });

      it("does not satisfy anything(), and keeps retrying the read", async () => {
        const error = await tab.expectBoundingBoxes(["#col-1", "#col-late"], anything(), fast).then(() => undefined, (rejected: unknown) => rejected);
        expect(error).toMatchObject({code: "TIMEOUT"});
        expect((error as BilobaError).trajectory.length).toBeGreaterThan(1);
        // The deadline can land in the middle of the last read, which then reports the cut rather than
        // the page; every read that finished must have found no layout box.
        const reasons = retryReasons(error);
        const finished = reasons.at(-1)?.includes("context deadline exceeded") ? reasons.slice(0, -1) : reasons;
        expect(finished.filter((reason) => !reason.includes('locator("#col-late") (selector 2 of 2) was present but had no layout box'))).toEqual([]);
        await expect(tab.locator("#late").expectBoundingBox(anything(), fast)).rejects.toMatchObject({code: "TIMEOUT"});
      });

      it("does not satisfy the negation of a matcher either", async () => {
        await expect(tab.expectBoundingBoxes(["#col-1", "#col-late"], not(equalTo([])), fast)).rejects.toMatchObject({code: "TIMEOUT"});
        await expect(tab.locator("#late").expectBoundingBox(not(equalTo({})), fast)).rejects.toMatchObject({code: "TIMEOUT"});
        await expect(tab.locator("#late").expectBoundingBox(not(equalTo({})), {immediate: true})).rejects.toMatchObject({code: "TIMEOUT"});
      });

      it("waits for the layout, including an element inside an allMatches slot", async () => {
        await tab.evaluate("setTimeout(layoutColumns, 100)");
        const boxes = await tab.expectBoundingBoxes(["#hero", allMatches(".col")], anything(), {timeoutMs: 5000}).then(() => tab.boundingBoxes(["#hero", allMatches(".col")]));
        expect(boxes).toHaveLength(5);
        expect(boxes[4]?.height).toBe(50);
      });

      it("fails at once, after one attempt, when the read is immediate", async () => {
        const started = Date.now();
        const error = await tab.boundingBoxes(["#hero", allMatches(".col")], {immediate: true, timeoutMs: 5000}).then(() => undefined, (rejected: unknown) => rejected);
        expect(error).toMatchObject({code: "TIMEOUT"});
        expect((error as BilobaError).trajectory).toHaveLength(1);
        expect(Date.now() - started).toBeLessThan(2000);
        await expect(tab.expectBoundingBoxes(["#col-late"], anything(), {immediate: true})).rejects.toMatchObject({code: "TIMEOUT"});
      });

      it("names the missing subject as well as the missing comparison target", async () => {
        const subject = await tab.locator("#nope").expectSameComputedStyleAs("#style-a", "font-size", fast).then(() => undefined, (rejected: unknown) => rejected);
        expect(subject).toMatchObject({code: "TIMEOUT"});
        expect(retryReasons(subject).join("\n")).toContain('could not find DOM element matching selector: locator("#nope")');
        const other = await tab.locator("#style-a").expectSameComputedStyleAs("#nope", "font-size", fast).then(() => undefined, (rejected: unknown) => rejected);
        expect(retryReasons(other).join("\n")).toContain('could not find DOM element matching other selector: locator("#nope")');
      });
    });

    describe("zero-size boxes", () => {
      // fixtures/zero_size.html, the page zero_size_test.go reads: #grip is a width:0 separator 120px tall
      // between #column and #rail; #frames holds #frame-1, #hidden-frame (display:none), #folded-frame
      // (height 0) and #frame-4.
      beforeEach(async () => { await tab.navigate(`${baseUrl}/zero_size.html`); });
      const reasons = async (attempt: Promise<unknown>) => retryReasons(await attempt.then(() => undefined, (rejected: unknown) => rejected)).join("\n");

      it("reads an allowZeroSize locator's box as it stands, per slot", async () => {
        const grip = tab.locator("#grip").allowZeroSize();
        const box = await grip.boundingBox({immediate: true});
        expect([box.width, Math.round(box.height), Math.round(box.left)]).toEqual([0, 120, 210]);
        const brush = await tab.locator("#brush").allowZeroSize().boundingBox({immediate: true});
        expect([brush.width, brush.height]).toEqual([0, 0]);
        await grip.expectBoundingBox(anything(), {immediate: true});
        const boxes = await tab.boundingBoxes(["#column", grip, allMatches(".tab")], {immediate: true});
        expect(boxes).toHaveLength(4);
        expect(boxes[1]?.width).toBe(0);
        expect(await tab.boundingBoxes([allMatches(tab.locator(".frame").allowZeroSize())], {immediate: true})).toHaveLength(4);
        expect(await reasons(tab.boundingBoxes([grip, "#folded-frame"], fast))).toContain('locator("#folded-frame") (selector 2 of 2) was present but had no layout box (width 300, height 0)');
        expect(await reasons(tab.locator("#grip").boundingBox(fast))).toContain('locator("#grip") was present but had no layout box (width 0, height 120)');
      });

      it("honours allowZeroSize on either side of the pairwise reads and in the offset and viewport reads", async () => {
        const grip = tab.locator("#grip").allowZeroSize();
        await tab.locator("#column").expectLeftOf(grip, {immediate: true});
        await tab.locator("#rail").expectRightOf(grip, {immediate: true});
        await grip.expectRightOf("#column", {immediate: true});
        await tab.locator("#row").expectEncloses(grip, {immediate: true});
        await tab.locator(".tab").expectGeometry("overlaps", grip, {negated: true, immediate: true});
        await grip.expectGeometry("overlaps", "#column", {negated: true, immediate: true});
        expect(Math.round((await grip.gapBetween("#column", {immediate: true})).left)).toBe(200);
        expect(Math.round((await grip.offsetWithin("#row", {immediate: true})).left)).toBe(200);
        await grip.expectInViewport({immediate: true});
      });

      it("refuses allowZeroSize everywhere else, naming the locator", async () => {
        const grip = tab.locator("#grip").allowZeroSize();
        const started = Date.now();
        for (const refused of [
          () => grip.click({timeoutMs: 10_000}),
          () => grip.expectExists({timeoutMs: 10_000}),
          () => grip.computedStyle("width", {timeoutMs: 10_000}),
          () => grip.scrollOffset({timeoutMs: 10_000}),
          () => tab.locator("#rail").expectAfter(grip, {timeoutMs: 10_000}),
          () => tab.locator("div").within(grip).boundingBox({timeoutMs: 10_000}),
        ]) {
          await expect(refused()).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining('css="#grip" is an AllowZeroSize locator, which only the box reads')});
        }
        expect(Date.now() - started).toBeLessThan(5_000);
      });

      it("does not let a negated geometry assertion pass on an element it could not measure", async () => {
        const other = 'the other element locator("#grip") was present but had no layout box (width 0, height 120)';
        const subject = 'the subject locator("#grip") was present but had no layout box (width 0, height 120)';
        for (const relation of ["above", "below", "leftOf", "rightOf", "encloses", "overlaps"] as const) {
          expect(await reasons(tab.locator("#column").expectGeometry(relation, "#grip", {...fast, negated: true}))).toContain(other);
          expect(await reasons(tab.locator("#grip").expectGeometry(relation, "#column", {...fast, negated: true}))).toContain(subject);
        }
        const alone = 'locator("#grip") was present but had no layout box (width 0, height 120)';
        expect(await reasons(tab.locator("#grip").expectInViewport({...fast, negated: true}))).toContain(alone);
        expect(await reasons(tab.locator("#grip").expectInViewport({...fast, fully: true, negated: true}))).toContain(alone);
        expect(await reasons(tab.locator("#grip").expectBoundingBox(not(equalTo({})), fast))).toContain(alone);
        expect(await reasons(tab.locator("#grip").expectOffsetWithin("#row", not(equalTo({})), fast))).toContain(alone);
        expect(await reasons(tab.locator("#column").expectGapBetween("#grip", not(equalTo({})), fast))).toContain(other);
        expect(await reasons(tab.locator("#column").expectRelativeBoxes("#grip", not(equalTo({})), fast))).toContain(other);
        expect(await reasons(tab.expectBoundingBoxes(["#column", "#grip"], not(equalTo([])), fast))).toContain('locator("#grip") (selector 2 of 2) was present but had no layout box');
        await expect(tab.locator("#grip").expectInViewport({negated: true, immediate: true})).rejects.toMatchObject({code: "TIMEOUT"});
        // a box that was measured still answers the negation
        await tab.locator("#column").expectGeometry("overlaps", "#rail", {negated: true, immediate: true});
      });

      it("tells an element with no box at all from one laid out at zero size", async () => {
        // display:contents and display:none have no box of their own, so allowZeroSize() is not suggested
        const noBox = (display: string) => `was present but has no box of its own (display: ${display})`;
        const reasonsFor = async (attempt: Promise<unknown>) => {
          const text = await reasons(attempt);
          expect(text).not.toContain("allowZeroSize");
          expect(text).not.toContain("layout box");
          return text;
        };
        expect(await reasonsFor(tab.locator("#column").expectGeometry("overlaps", "#contents-row", {...fast, negated: true}))).toContain(`the other element locator("#contents-row") ${noBox("contents")}`);
        expect(await reasonsFor(tab.locator("#contents-row").expectGeometry("overlaps", "#column", {...fast, negated: true}))).toContain(`the subject locator("#contents-row") ${noBox("contents")}`);
        expect(await reasonsFor(tab.locator("#contents-row").expectInViewport({...fast, negated: true}))).toContain(`locator("#contents-row") ${noBox("contents")}`);
        const contents = await reasonsFor(tab.locator("#contents-row").boundingBox(fast));
        expect(contents).toContain(noBox("contents"));
        expect(contents).toContain("assert on a child");
        expect(await reasonsFor(tab.expectBoundingBoxes(["#column", "#contents-row"], not(equalTo([])), fast))).toContain(`locator("#contents-row") (selector 2 of 2) ${noBox("contents")}`);
        expect(await reasonsFor(tab.locator("#column").expectGeometry("above", "#hidden-frame", {...fast, negated: true}))).toContain(`the other element locator("#hidden-frame") ${noBox("none")}`);
        expect(await reasonsFor(tab.locator("#hidden-frame").boundingBox(fast))).toContain(noBox("none"));
        // laid out at zero size still gets the hint
        expect(await reasons(tab.locator("#grip").boundingBox(fast))).toContain("if a zero-size box is the answer, read it through a locator with allowZeroSize()");
      });

      it("lets an allMatches slot match nothing with allowNone", async () => {
        expect(await tab.boundingBoxes(["#column", allMatches(".card", {allowNone: true})], {immediate: true})).toHaveLength(1);
        await tab.expectBoundingBoxes([allMatches(".card", {allowNone: true})], equalTo([]), {immediate: true});
        expect(await reasons(tab.boundingBoxes(["#column", allMatches(".card")], fast))).toContain('could not find DOM element matching selector: locator(".card") (selector 2 of 2)');
        await tab.evaluate("addCard()");
        expect(await tab.boundingBoxes(["#column", allMatches(".card", {allowNone: true})], {immediate: true})).toHaveLength(2);
      });

      it("drops zero-size matches with skipZeroSize, alone and with allowNone", async () => {
        const boxes = await tab.boundingBoxes(["#column", allMatches(".frame", {skipZeroSize: true})], {immediate: true});
        expect(boxes.slice(1).map((box) => Math.round(box.top))).toEqual([300, 320]);
        expect(await reasons(tab.boundingBoxes([allMatches("#hidden-frame", {skipZeroSize: true})], fast))).toContain('every match of locator("#hidden-frame") (selector 1 of 1) had zero size and skipZeroSize dropped them all');
        expect(await tab.boundingBoxes([allMatches("#hidden-frame", {skipZeroSize: true, allowNone: true})], {immediate: true})).toEqual([]);
        expect(await tab.boundingBoxes([allMatches(".card", {skipZeroSize: true, allowNone: true})], {immediate: true})).toEqual([]);
        await tab.evaluate("showHidden()");
        expect(await tab.boundingBoxes([allMatches(".frame", {skipZeroSize: true})], {immediate: true})).toHaveLength(3);
      });

      it("refuses skipZeroSize on an allowZeroSize locator at once", async () => {
        const started = Date.now();
        await expect(tab.boundingBoxes(["#column", allMatches(tab.locator(".frame").allowZeroSize(), {skipZeroSize: true})], {timeoutMs: 10_000})).rejects.toMatchObject({
          code: "INVALID_ARGUMENT", message: expect.stringContaining("SkipZeroSize cannot be combined with an AllowZeroSize locator (selector 2 of 2)"),
        });
        expect(Date.now() - started).toBeLessThan(5_000);
      });
    });

    describe("elements the page moves together on every frame", () => {
      beforeEach(async () => {
        await tab.navigate(`${baseUrl}/geometry_moving.html`);
        await tab.locator("#mv-1").expectVisible();
      });

      // Probes until at least sixty reads were checked and the page was seen to have changed between them.
      // A fixed number of reads can finish between two ticks of a page whose timers a loaded machine is
      // slow to run, which says nothing about atomicity, so the movement is waited for.  A read that shows
      // the invariant broken fails at once; one that sees nothing move fails after fifteen seconds.
      const probeUntilMoved = async (probe: () => Promise<string>) => {
        const seen = new Set<string>();
        const deadline = Date.now() + 15_000;
        for (let probes = 0; (probes < 60 || seen.size < 2) && Date.now() < deadline; probes++) seen.add(await probe());
        expect(seen.size, "the page was moving while it was read").toBeGreaterThan(1);
      };

      it("reads every box from one layout instant", async () => {
        await probeUntilMoved(async () => {
          const [one, two, three] = await tab.boundingBoxes(["#mv-1", "#mv-2", "#mv-3"]);
          const first = two!.left - one!.right;
          expect(Math.abs(first - (three!.left - two!.right))).toBeLessThan(0.5);
          return String(Math.round(first));
        });
        await tab.expectBoundingBoxes(["#mv-1", allMatches(".mv")], anything(), {immediate: true});
      });

      it("compares the style of two elements from one instant", async () => {
        // an immediate comparison is one attempt that must already agree, so each probe is a full check
        await probeUntilMoved(async () => {
          await tab.locator("#twin-a").expectSameComputedStyleAs("#twin-b", "font-size", {immediate: true});
          return await tab.locator("#twin-a").computedStyle("font-size");
        });
      });
    });
  });

  describe("scrolling", () => {
    // fixtures/scrolling.html, the page scrolling_test.go drives: every scroller, the page included, is
    // scroll-behavior: smooth, so a scroll that honored the CSS would not have arrived by the next read.
    let tab: Session;
    beforeAll(async () => { tab = await browser.openSession(); });
    afterAll(async () => { await tab.close(); });
    beforeEach(async () => { await tab.navigate(`${baseUrl}/scrolling.html`); });
    const now = {immediate: true} as const;
    const centerDelta = async (el: string, scroller: string) => await tab.evaluate(`((el, s) => {
      let e = document.querySelector(el).getBoundingClientRect(), sc = document.querySelector(s)
      let c = sc === document.documentElement ? {top: 0, left: 0} : sc.getBoundingClientRect()
      let top = c.top + sc.clientTop, left = c.left + sc.clientLeft
      return [(e.top + e.bottom) / 2 - (top + sc.clientHeight / 2), (e.left + e.right) / 2 - (left + sc.clientWidth / 2)]
    })(${JSON.stringify(el)}, ${JSON.stringify(scroller)})`) as [number, number];

    it("aligns scrollIntoView natively through every ancestor, or against one container", async () => {
      await tab.locator("#bar").scrollIntoView({block: "center"});
      expect((await tab.locator("#card-body").scrollOffset(now)).top).toBeGreaterThan(0);
      expect(Math.abs((await centerDelta("#bar", "#card-body"))[0])).toBeLessThan(1);
      expect(Math.abs((await centerDelta("#bar", ".scroller"))[0])).toBeLessThan(1);

      await tab.locator("html").scrollTo({top: 200});
      await tab.locator("#thumb-5").scrollIntoView({block: "nearest", inline: "center"});
      expect(Math.abs((await centerDelta("#thumb-5", ".gallery"))[1])).toBeLessThan(1);
      expect(await tab.evaluate("window.scrollY")).toBeCloseTo(200, 0);

      await tab.locator("#target").scrollIntoView({within: ".scroller", block: "center", inline: "center"});
      const [dy, dx] = await centerDelta("#target", ".scroller");
      expect(Math.abs(dy)).toBeLessThan(1);
      expect(Math.abs(dx)).toBeLessThan(1);
      expect(await tab.evaluate("window.scrollY")).toBeCloseTo(200, 0);

      await tab.locator("#target").scrollIntoView({within: ".scroller"});
      expect((await tab.locator(".scroller").scrollOffset(now)).top).toBeCloseTo(605, 0);
    });

    it("refuses an alignment with a top offset at once", async () => {
      const started = Date.now();
      await expect(tab.locator("#nope").scrollIntoView({block: "center", topOffset: 3})).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
      await expect(tab.locator("#target").scrollIntoView({block: "middle" as "center"})).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
      expect(Date.now() - started).toBeLessThan(1_000);
    });

    it("writes one axis with scrollTo and leaves the other alone, instantly", async () => {
      const scroller = tab.locator(".scroller");
      await scroller.scrollTo({left: 30});
      await scroller.scrollTo({top: 400});
      expect(await scroller.scrollOffset(now)).toMatchObject({top: 400, left: 30});
      await scroller.scrollTo({top: "max"});
      const offset = await scroller.scrollOffset(now);
      expect(offset.top).toBeCloseTo(offset.maxTop, 0);
      expect(offset.left).toBe(30);
      await tab.locator(".gallery").scrollTo({left: "max"});
      const gallery = await tab.locator(".gallery").scrollOffset(now);
      expect(gallery.maxLeft).toBeGreaterThan(0);
      expect(gallery.left).toBeCloseTo(gallery.maxLeft, 0);
      await scroller.scrollTo({left: 0, top: 0});
      expect(await scroller.scrollOffset(now)).toMatchObject({top: 0, left: 0});
    });

    it("moves by an offset with scrollBy, negative included, and treats html as the page", async () => {
      const scroller = tab.locator(".scroller");
      await scroller.scrollBy({top: 200});
      await scroller.scrollBy({left: 40, top: -150});
      expect(await scroller.scrollOffset(now)).toMatchObject({top: 50, left: 40});
      await tab.locator("html").scrollTo({top: 400});
      await tab.locator("html").scrollBy({top: -100});
      expect(await tab.evaluate("window.scrollY")).toBeCloseTo(300, 0);
    });

    it("fires the page's scroll event without waiting for it", async () => {
      expect(await tab.evaluate(`(() => { _biloba.scrollByP("s.scroller", 0, 120); return [window.scrolled.scroller === true, document.querySelector(".scroller").scrollTop] })()`)).toEqual([false, 120]);
      await tab.expectEvaluation("window.scrolled.scroller === true", true);
      await tab.locator("html").scrollTo({top: 100});
      await tab.expectEvaluation("window.scrolled.document === true", true);
    });

    it("fails fast on a missing element with immediate, and refuses an empty or non-finite position", async () => {
      await expect(tab.locator("#nope").scrollTo({top: 1, immediate: true})).rejects.toMatchObject({code: "TIMEOUT"});
      await expect(tab.locator(".scroller").scrollTo({})).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
      await expect(tab.locator(".scroller").scrollTo({top: Number.NaN})).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
      await expect(tab.locator("#nope").scrollBy({top: 1, immediate: true})).rejects.toMatchObject({code: "TIMEOUT"});
    });
  });

  describe("a select's chosen option by label", () => {
    // fixtures/select_labels.html, the page dom_test.go reads labels from
    let tab: Session;
    const fast = {timeoutMs: 100, intervalMs: 5};

    beforeAll(async () => { tab = await browser.openSession(); });
    afterAll(async () => { await tab.close(); });
    beforeEach(async () => { await tab.navigate(`${baseUrl}/select_labels.html`); });

    it("reads and asserts the label of a single select, apart from its value", async () => {
      expect(await tab.locator("#model").selectedLabel()).toBe("Sonnet 4.6");
      expect(await tab.locator("#model").value()).toBe("claude-sonnet-4-6");
      await tab.locator("#model").expectSelectedLabel("Sonnet 4.6");
      await tab.locator("#model").expectSelectedLabel(contains("Son"));
      await expect(tab.locator("#model").expectSelectedLabel("claude-sonnet-4-6", fast)).rejects.toMatchObject({code: "TIMEOUT"});
      await tab.locator("#model").selectOption(optionLabel("Opus"));
      expect(await tab.locator("#model").selectedLabel()).toBe("Opus");
    });

    it("selects an option whose value has a quote in it, and one with no value attribute", async () => {
      await tab.locator("#quoted").selectOption('say "hi"');
      expect(await tab.locator("#quoted").value()).toBe('say "hi"');
      await tab.locator("#quoted").selectOption("it's");
      expect(await tab.locator("#quoted").value()).toBe("it's");
      expect(await tab.locator("#bare").value()).toBe("Haiku");
      await tab.locator("#bare").selectOption("Sonnet");
      expect(await tab.locator("#bare").value()).toBe("Sonnet");
      await expect(tab.locator("#quoted").selectOption('say "bye"', {timeoutMs: 60, intervalMs: 5})).rejects.toMatchObject({code: "TIMEOUT"});
    });

    it("reads an array held by a custom element's value as the page produced it, apart from a multiple select's", async () => {
      expect(await tab.locator("#custom-value").value()).toEqual([1, 2]);
      expect(await tab.locator("#team").value()).toEqual(["riker", "geordi"]);
    });

    it("reads the labels of a multiple select in document order", async () => {
      expect(await tab.locator("#team").selectedLabel()).toEqual(["Commander Riker", "Lt. Cmdr. La Forge"]);
      await tab.locator("#team").expectSelectedLabel(["Commander Riker", "Lt. Cmdr. La Forge"]);
      await tab.locator("#team").setValue(["data", optionLabel("Captain Picard")]);
      expect(await tab.locator("#team").selectedLabel()).toEqual(["Captain Picard", "Data"]);
    });

    it("reads and selects by an option's label attribute, not by the text it replaces", async () => {
      expect(await tab.locator("#labelled").selectedLabel()).toBe("Sonnet 4.6");
      expect(await tab.locator("#labelled-team").selectedLabel()).toEqual(["Alpha", "Gamma"]);
      await tab.locator("#labelled").selectOption(optionLabel("Haiku 4.5"));
      expect(await tab.locator("#labelled").value()).toBe("fast");
      await expect(tab.locator("#labelled").selectOption(optionLabel("Internal smart text"), {mode: "immediate"})).rejects.toMatchObject({daemonDetail: expect.stringContaining(`does not have option with label "Internal smart text"`)});
    });

    it("selects the option a label names among options that share a value, even an empty one", async () => {
      const selectedIndex = (selector: string) => tab.evaluate<number>(`document.querySelector(${JSON.stringify(selector)}).selectedIndex`);
      await tab.locator("#dup-values").selectOption(optionLabel("Second X"));
      expect(await tab.locator("#dup-values").selectedLabel()).toBe("Second X");
      expect(await selectedIndex("#dup-values")).toBe(1);
      await tab.locator("#dup-empty").selectOption(optionLabel("Nothing at all"));
      expect(await tab.locator("#dup-empty").selectedLabel()).toBe("Nothing at all");
      expect(await selectedIndex("#dup-empty")).toBe(1);
      await tab.locator("#dup-team").setValue([optionLabel("Second X"), optionLabel("Why")]);
      expect(await tab.locator("#dup-team").selectedLabel()).toEqual(["Second X", "Why"]);
    });

    it("answers an empty label for a select with nothing selected", async () => {
      expect(await tab.locator("#none-selected").selectedLabel()).toBe("");
      expect(await tab.locator("#empty-team").selectedLabel()).toEqual([]);
    });

    it("snapshots the labels of every match", async () => {
      expect(await tab.locator(".pick").currentSelectedLabels()).toEqual(["One", ["Three", "Four"]]);
      expect(await tab.locator("#non-existing").currentSelectedLabels()).toEqual([]);
    });

    it("polls until the select appears, and a select that never does times out", async () => {
      await tab.evaluate(`setTimeout(() => { document.querySelector("#team").id = "delayed-team"; }, 150)`);
      expect(await tab.locator("#delayed-team").selectedLabel({timeoutMs: 5000})).toEqual(["Commander Riker", "Lt. Cmdr. La Forge"]);
      await tab.evaluate(`document.querySelector("#delayed-team").id = "team"; setTimeout(() => { document.querySelector("#team").id = "delayed-again"; }, 150)`);
      await tab.locator("#delayed-again").expectSelectedLabel(["Commander Riker", "Lt. Cmdr. La Forge"], {timeoutMs: 5000});

      const error = await tab.locator("#non-existing").selectedLabel(fast).then(() => undefined, (rejected: unknown) => rejected);
      expect(error).toMatchObject({code: "TIMEOUT"});
      expect((error as BilobaError).trajectory.length).toBeGreaterThan(1);
    });

    it("tries a missing select once, and fails at once, when the read is immediate", async () => {
      const started = Date.now();
      const error = await tab.locator("#non-existing").selectedLabel({immediate: true, timeoutMs: 5000}).then(() => undefined, (rejected: unknown) => rejected);
      expect(error).toMatchObject({code: "TIMEOUT"});
      expect((error as BilobaError).trajectory).toHaveLength(1);
      expect(Date.now() - started).toBeLessThan(2000);
      await expect(tab.locator("#non-existing").expectSelectedLabel("Opus", {immediate: true})).rejects.toMatchObject({code: "TIMEOUT"});
    });

    it("does not pass a negated assertion against a select that is not there", async () => {
      await expect(tab.locator("#non-existing").expectSelectedLabel(not(equalTo("Haiku")), fast)).rejects.toMatchObject({code: "TIMEOUT"});
      await expect(tab.locator("#non-existing").expectSelectedLabel(not(equalTo("Haiku")), {immediate: true})).rejects.toMatchObject({code: "TIMEOUT"});
      // the same assertion means something once the element exists
      await tab.locator("#model").expectSelectedLabel(not(equalTo("Haiku")));
    });

    it("fails a snapshot over a mix of selects and other elements, naming the element", async () => {
      const error = await tab.locator("#model, #text-input").currentSelectedLabels().then(() => undefined, (rejected: unknown) => rejected);
      expect(error).toMatchObject({code: "TIMEOUT"});
      expect((error as BilobaError).trajectory).toHaveLength(1);
      expect((error as BilobaError).trajectory[0]?.retryReason).toContain('a value label is only defined for <select> elements, but this is an <input type="text">');
      // the selects alone are fine
      expect(await tab.locator("#model, #team").currentSelectedLabels()).toEqual(["Sonnet 4.6", ["Commander Riker", "Lt. Cmdr. La Forge"]]);
    });

    it("fails, naming the element, when the target is not a select", async () => {
      // the page's complaint is the retry reason of each attempt, not part of the timeout's message
      const retryReason = async (attempt: Promise<unknown>) => {
        const error = await attempt.then(() => undefined, (rejected: unknown) => rejected);
        expect(error).toMatchObject({code: "TIMEOUT"});
        return (error as {trajectory: {retryReason?: string}[]}).trajectory[0]?.retryReason;
      };
      expect(await retryReason(tab.locator("#text-input").selectedLabel(fast))).toContain('a value label is only defined for <select> elements, but this is an <input type="text">');
      expect(await retryReason(tab.locator("#not-a-select").expectSelectedLabel("hi", fast))).toContain("but this is a <div>");
      expect(await retryReason(tab.locator("#text-input").selectedLabel({mode: "immediate"}))).toContain("a value label is only defined for <select> elements");
    });
  });

  describe("screencasts", () => {
    let tab: Session;
    beforeAll(async () => { tab = await browser.openSession(); });
    afterAll(async () => { await tab.close(); });

    it("records an animating page's frames, timestamped by Chrome, in order, and stops once", async () => {
      await tab.navigate(`${baseUrl}/screencast.html`);
      const before = Date.now();
      const recording = await tab.startScreencast({format: "jpeg", quality: 92});
      await new Promise((resolve) => setTimeout(resolve, 500));
      const frames = await recording.stop();
      const after = Date.now();
      expect(frames.length).toBeGreaterThanOrEqual(2);
      const size = await tab.windowSize();
      frames.forEach((frame, index) => {
        expect([...frame.data.subarray(0, 2)]).toEqual([0xff, 0xd8]);
        expect([frame.deviceWidth, frame.deviceHeight, frame.pageScaleFactor, frame.scrollOffsetY]).toEqual([size.width, size.height, 1, 0]);
        // From Chrome 156 a frame is stamped with when Chrome expects to display it, about one frame
        // after it was drawn, so the last frame's timestamp can be later than stop() resolving.
        expect(frame.timestamp).toBeLessThanOrEqual(after + 50);
        // The first frame is the one already on screen, so it can predate startScreencast.
        if (index > 0) {
          expect(frame.timestamp).toBeGreaterThanOrEqual(before - 1);
          expect(frame.timestamp).toBeGreaterThanOrEqual(frames[index - 1]!.timestamp);
        }
      });
      expect(await recording.stop()).toBe(frames);
    });

    it("shrinks PNG frames to fit maxWidth and maxHeight", async () => {
      await tab.navigate(`${baseUrl}/screencast.html`);
      const recording = await tab.startScreencast({format: "png", maxWidth: 300, maxHeight: 150});
      await new Promise((resolve) => setTimeout(resolve, 300));
      const frames = await recording.stop();
      const last = frames[frames.length - 1]!;
      expect([...last.data.subarray(1, 4)]).toEqual([0x50, 0x4e, 0x47]);
      const size = pngSize(last.data);
      expect(size.width <= 300 && size.height <= 150 && (size.width === 300 || size.height === 150)).toBe(true);
    });

    it("records one screencast per tab at a time, refuses frame handles, and is discarded by prepare()", async () => {
      await tab.navigate(`${baseUrl}/screencast.html`);
      const running = await tab.startScreencast();
      await expect(tab.startScreencast()).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("already recording a screencast")});
      const other = await tab.newTab();
      await other.navigate(`${baseUrl}/screencast.html`);
      const otherRecording = await other.startScreencast();
      await new Promise((resolve) => setTimeout(resolve, 300));
      expect((await otherRecording.stop()).length).toBeGreaterThan(0);
      expect((await running.stop()).length).toBeGreaterThan(0);

      await tab.evaluate(`url => { const frame = document.createElement("iframe"); frame.src = url; document.body.append(frame) }`, [`${childBaseUrl}/pointer.html`]);
      const frame = await tab.waitForFrame({has: "#pad"}, {timeoutMs: 5_000});
      await expect(frame.startScreencast()).rejects.toMatchObject({code: "INVALID_ARGUMENT"});

      const forgotten = await tab.startScreencast();
      await tab.prepare();
      await expect(forgotten.stop()).rejects.toMatchObject({code: "TARGET_NOT_FOUND", message: expect.stringContaining("discards its recordings when it is prepared or closed")});
      await (await tab.startScreencast()).stop();
    });
  });

  describe("the page clock", () => {
    const t0 = new Date(Date.UTC(2024, 1, 2, 8));
    const at = (ms: number) => t0.getTime() + ms;
    const pausedNote = "This tab's page clock is paused at 2024-02-02T08:00:00.000Z; timers and animation frames won't run until you call runFor, fastForward, or resume.";
    const text = async (on: Session, selector: string) => await on.locator(selector).innerText();
    const onRealTime = async (on: Session) => {
      expect(await on.evaluate("typeof window._bilobaClock")).toBe("undefined");
      expect(Math.abs(await on.evaluate<number>("Date.now()") - Date.now())).toBeLessThan(5_000);
    };
    let tab: Session;

    beforeAll(async () => { tab = await browser.openSession(); });
    beforeEach(async () => { await tab.prepare(); });
    afterAll(async () => { await tab.close(); });

    const pausedPage = async () => {
      const clock = await tab.installClock(t0);
      await clock.pauseAt(t0);
      await tab.navigate(`${baseUrl}/clock.html`);
      return clock;
    };

    it("starts the page where it was paused and runs its timers and animation frames only when told to", async () => {
      const clock = await pausedPage();
      expect(await text(tab, "#now")).toBe("2024-02-02T08:00:00.000Z");
      await new Promise((resolve) => setTimeout(resolve, 200));
      expect([await text(tab, "#countdown"), await text(tab, "#frames")]).toEqual(["10", "0"]);

      await clock.runFor(300);
      expect([await text(tab, "#chain"), await text(tab, "#frames"), await text(tab, "#later")]).toEqual(["one two three", "18", ""]);
      await clock.runFor(4_700);
      expect([await text(tab, "#countdown"), await text(tab, "#later")]).toEqual(["5", "later"]);
      expect(await tab.evaluate("Date.now()")).toBe(at(5_000));
    });

    it("fires each due timer once with fastForward, pins Date with setFixedTime, and moves it with setSystemTime", async () => {
      const clock = await pausedPage();
      await clock.fastForward(3_600_000);
      expect([await text(tab, "#countdown"), await text(tab, "#ago")]).toEqual(["9", "60 minutes ago"]);
      expect(await tab.evaluate("Date.now()")).toBe(at(3_600_000));

      const fixed = Date.UTC(2030, 0, 1);
      await clock.setFixedTime(new Date(fixed));
      await clock.runFor(1_000);
      expect(await text(tab, "#countdown")).toBe("8");
      expect(await tab.evaluate("[Date.now(), new Date().getTime()]")).toEqual([fixed, fixed]);

      await clock.setSystemTime(at(-3_600_000));
      expect(await tab.evaluate("Date.now()")).toBe(at(-3_600_000));
      await clock.runFor(999);
      expect(await text(tab, "#countdown")).toBe("8");
      await clock.runFor(1);
      expect(await text(tab, "#countdown")).toBe("7");
    });

    it("hands back the installed clock from session.clock(), and lets time flow again with resume", async () => {
      await pausedPage();
      await tab.clock().runFor(1_000);
      expect(await text(tab, "#countdown")).toBe("9");
      await tab.clock().resume();
      await tab.locator("#countdown").expectText("8", {timeoutMs: 3_000});
      await expect.poll(async () => Number(await text(tab, "#frames"))).toBeGreaterThan(5);
    });

    it("bounds runFor by real time and says how far it got", async () => {
      const clock = await pausedPage();
      await tab.evaluate("setInterval(() => {}, 1)");
      await expect(clock.runFor(3_600_000, {timeoutMs: 50})).rejects.toMatchObject({code: "TIMEOUT", message: expect.stringMatching(/runFor\(3600000\) did not finish within 50ms[\s\S]*fastForward skips ahead/)});
    });

    it("says the clock is paused when a poll times out, and not for an immediate read or once time flows", async () => {
      const clock = await pausedPage();
      const assertion = await tab.locator("#countdown").expectText("9", {timeoutMs: 100}).catch((reason: unknown) => reason);
      expectTimedOutAssertion(assertion, {locator: `locator("#countdown")`, expected: "9"});
      expect(assertion.message).toContain(pausedNote);
      const action = await tab.locator("#not-there").click({timeoutMs: 100}).catch((reason: unknown) => reason);
      expectTimedOutAction(action, {locator: `locator("#not-there")`, operation: "click"});
      expect(action.message).toContain(pausedNote);

      await expect(tab.locator("#countdown").expectText("9", {immediate: true})).rejects.toSatisfy((error: Error) => !error.message.includes("page clock"));
      await clock.resume();
      await expect(tab.locator("#not-there").click({timeoutMs: 100})).rejects.toSatisfy((error: Error) => error.message.includes("timed out") && !error.message.includes("page clock"));
    });

    it("covers the tab's same-process frames, which refuse to control it", async () => {
      const clock = await tab.installClock(t0);
      await clock.pauseAt(t0);
      await tab.navigate(baseUrl);
      await tab.evaluate(`url => { const frame = document.createElement("iframe"); frame.src = url; document.body.append(frame) }`, [`${childBaseUrl}/clock.html`]);
      const frame = await tab.waitForFrame({has: "#countdown"}, {timeoutMs: 5_000});
      expect(await text(frame, "#now")).toBe("2024-02-02T08:00:00.000Z");
      await clock.runFor(5_000);
      expect([await text(frame, "#countdown"), await text(frame, "#later")]).toEqual(["5", "later"]);

      const failure = await frame.locator("#countdown").expectText("4", {timeoutMs: 100}).catch((reason: unknown) => reason);
      expect((failure as Error).message).toContain("This tab's page clock is paused at 2024-02-02T08:00:05.000Z");
      await expect(frame.installClock(t0)).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
      await expect(frame.clock().runFor(1_000)).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    });

    it("is per tab", async () => {
      const other = await tab.newTab();
      try {
        await (await other.installClock(t0)).pauseAt(t0);
        await other.navigate(`${baseUrl}/clock.html`);
        expect(await text(other, "#now")).toBe("2024-02-02T08:00:00.000Z");
        await tab.navigate(`${baseUrl}/clock.html`);
        await onRealTime(tab);
      } finally {
        await other.close();
      }
    });

    it("refuses a second install and calls without one, and prepare() removes it", async () => {
      await expect(tab.clock().runFor(1)).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("this tab has no page clock")});
      await pausedPage();
      await expect(tab.installClock(t0)).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("already installed")});
      expect(await tab.evaluate("Date.now()")).toBe(t0.getTime());

      await tab.prepare();
      await tab.navigate(`${baseUrl}/clock.html`);
      await onRealTime(tab);
      await expect(tab.clock().resume()).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
      await tab.installClock(t0);
    });
  });

  afterAll(async () => {
    await browser?.close();
    await sharedBrowser?.stop();
    if (server) {
      await new Promise<void>((resolve, reject) => server.close((error) => error ? reject(error) : resolve()));
    }
    if (childServer) {
      await new Promise<void>((resolve, reject) => childServer.close((error) => error ? reject(error) : resolve()));
    }
    if (artifactDir) await rm(artifactDir, {recursive: true, force: true});
  });

  it("reaches the same shared observable outcome through the TypeScript API", async () => {
    await session.prepare();
    await session.navigate(baseUrl);
    await session.getByRole("heading", {name: "Biloba parity"}).level(1).expectVisible();
    await session.locator("#delayed").expectText("ready", {timeoutMs: 5_000});
    // The fixture's own 80ms timer can fire before a loaded machine finishes the navigation, so to
    // see the wait retry, put the text back and change it again from a timer started here.
    await session.evaluate(`document.querySelector('#delayed').textContent = 'loading';
      setTimeout(() => document.querySelector('#delayed').textContent = 'ready', 250)`);
    const delayed = await session.locator("#delayed").expectText("ready", {timeoutMs: 5_000, intervalMs: 5});
    expect(delayed.attemptCount).toBeGreaterThan(1);

    await session.getByLabel("Name", {exact: true}).setValue("Ada");
    await session.getByLabel("Name", {exact: true}).expectValue("Ada");
    await session.getByRole("button", {name: "Increment"}).click();
    await session.xpath(xpath("button").withText("Increment")).expectVisible();
    await session.locator(".row")
      .filter({hasText: "Ada"})
      .within("#results")
      .nth(1)
      .expectText("Ada second");
    await session.getByTestId("sent").or(session.getByTestId("delivered")).last().expectText("Delivered");
    await session.getByRole("button", {name: "Increment"}).expectEnabled();
    await session.getByRole("button", {name: "Increment"}).expectClickable();
    await session.getByTestId("missing").expectNotExists();
    await session.locator(".row").expectCount(numeric(">=", 3));
    const stable = await session.locator("#delayed").expectProperty(
      "textContent",
      allOf(contains("ready"), not(empty())),
      {mode: "consistently", timeoutMs: 30, intervalMs: 5},
    );
    expect(stable.attemptCount).toBeGreaterThan(1);
    expect(await session.locator(".row").count()).toBe(3);
    expect(await session.locator("#delayed").text()).toBe("ready");
    expect(await session.getByTestId("name").value()).toBe("Ada");
    expect(await session.url()).toBe(baseUrl + "/");

    const actual = await session.evaluate(`({
      count: document.querySelector('#count').innerText,
      delayed: document.querySelector('#delayed').innerText,
      echo: document.querySelector('#echo').innerText,
      heading: document.querySelector('h1').innerText,
      value: document.querySelector('[data-testid="name"]').value,
    })`);
    const expected = JSON.parse(await readFile(expectedPath, "utf8")) as unknown;
    expect(actual).toEqual(expected);

    const realisticName = session.getByTestId("name").realistic();
    await realisticName.setValue("Grace");
    await realisticName.type(" Hopper");
    await session.getByRole("button", {name: "Increment"}).realistic().click();
    await session.sendKeys(Keys.Escape);
    await session.expectEvaluation(
      `document.querySelector('[data-testid="name"]').value + '|' + document.querySelector('#count').textContent + '|' + document.querySelector('#last-key').textContent`,
      "Grace Hopper|2|Escape",
    );

    // An args array - empty or not - means "call this function"; no args array means "read this
    // expression".  The daemon is told which, so neither reading depends on the argument count.
    expect(await session.evaluate<number>("() => 41 + 1", [])).toBe(42);
    expect(await session.evaluate<number>("(a, b) => a + b", [40, 2])).toBe(42);

    expect(await session.evaluateAsync<string>(`Promise.resolve("settled")`)).toBe("settled");
    await session.setWindowSize(375, 812);
    expect(await session.evaluate(`[window.innerWidth, window.innerHeight]`)).toEqual([375, 812]);
    const uploadPath = join(artifactDir, "avatar.txt");
    await writeFile(uploadPath, "avatar");
    await session.getByTestId("upload").setUploadFiles([uploadPath]);
    expect(await session.evaluate(`document.querySelector('[data-testid="upload"]').files[0].name`)).toBe("avatar.txt");
    await session.evaluateAsync(`fetch("/observed", {method:"POST"}).then(response => response.text())`);
    await session.expectRequest(endsWith("/observed"), {method: "POST"});
    const hold = await session.holdResponse(endsWith("/held"));
    await session.getByTestId("held-request").click();
    expect((await hold.await()).status).toBe(200);
    await hold.release();
    await session.setWindowSize(1920, 1080);
  });

  // Chrome answers Fetch.enable before the renderer has the intercepting loader factory, and a busy
  // page runs a keydown ahead of that update - so an input-started fetch right after the session's
  // first registration used to escape.  prepare() turns interception off, so every round registers
  // the first handler again.
  it("narrows a role locator by attribute presence and value, and negates both", async () => {
    await session.prepare();
    await session.navigate(`${baseUrl}/locator-attributes.html`);

    const ids = async (locator: ReturnType<Session["getByRole"]>) => await locator.currentProperty<string>("id");
    const links = session.getByRole("link");
    expect(await ids(links.filter({hasAttribute: {name: "target", value: "_blank"}}))).toEqual(["external"]);
    expect(await ids(links.filter({hasAttribute: {name: "target", value: ""}}))).toEqual(["empty-target"]);
    expect(await ids(links.filter({hasAttribute: "target"}))).toEqual(["external", "internal", "empty-target"]);
    expect(await ids(links.filter({notHasAttribute: "target"}))).toEqual(["plain"]);
    expect(await ids(links.filter({notHasAttribute: {name: "target", value: "_blank"}}))).toEqual(["internal", "empty-target", "plain"]);
    expect(await ids(links.filter({hasAttribute: {name: "target", value: "_top"}}))).toEqual([]);
    await links.filter({hasAttribute: {name: "rel", value: "noopener"}}).expectText("External");
  });

  it("narrows a locator to its visible or hidden elements, and composes with first and nth", async () => {
    await session.prepare();
    await session.navigate(`${baseUrl}/locator-visibility.html`);

    const ids = async (locator: ReturnType<Session["locator"]>) => await locator.currentProperty<string>("id");
    const saves = session.locator(".save");
    expect(await ids(saves)).toEqual(["mobile-save", "desktop-save", "nested-save"]);
    expect(await ids(saves.filter({visible: true}))).toEqual(["desktop-save"]);
    expect(await ids(saves.filter({visible: false}))).toEqual(["mobile-save", "nested-save"]);
    expect(await ids(session.getByText("Save").filter({visible: true}))).toEqual(["desktop-save"]);
    expect(await ids(saves.filter({visible: false}).nth(1))).toEqual(["nested-save"]);
    expect(await ids(saves.filter({visible: true}).first())).toEqual(["desktop-save"]);
    expect(await saves.filter({visible: true}).nth(1).exists()).toBe(false);
    await saves.filter({visible: true}).click();
    await session.locator("#desktop-save").expectAttribute("data-clicked", "yes");
    expect(() => saves.filter({visible: "yes" as unknown as boolean})).toThrow(/takes true or false/);
    // the offset test: no size but still in the layout is visible, and so is an element that is not painted
    await session.locator("#zero-size").expectVisible();
    await session.locator("#see-through").expectVisible();
    expect(await ids(session.locator(".odd").filter({visible: true}))).toEqual(["zero-size", "see-through"]);
    expect(await session.locator(".odd").filter({visible: false}).exists()).toBe(false);
  });

  it("rejects an attribute filter with no name, instead of matching everything", async () => {
    await session.prepare();
    await session.navigate(`${baseUrl}/locator-attributes.html`);
    const links = session.getByRole("link");
    for (const filter of [{hasAttribute: ""}, {hasAttribute: {name: "", value: "x"}}, {notHasAttribute: ""}] as const) {
      await expect(links.filter(filter).currentProperty("id")).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("requires an attribute name")});
    }
    // an explicit empty value is a value, and presence is not
    expect(await links.filter({hasAttribute: {name: "target", value: ""}}).currentProperty<string>("id")).toEqual(["empty-target"]);
  });

  it("reads computed style on pseudo-elements and refuses to act on one", async () => {
    await session.prepare();
    await session.navigate(`${baseUrl}/pseudo_elements.html`);
    const card = session.locator("#card");
    expect(await card.pseudoElement("::before").computedStyle("color")).toBe("rgb(255, 0, 0)");
    expect(await card.pseudoElement("::after").computedStyle("content")).toBe('"A"');
    expect(await card.pseudoElement("::before").computedStyleNumber("padding-left")).toBe(3);
    await card.pseudoElement("::before").expectComputedStyle("content", '"B"');
    await card.pseudoElement("::before").expectComputedStyleNumber("width", 12);
    await card.pseudoElement("::before").expectComputedColor("color", "#ff0000");
    expect(await card.pseudoElement("::before").pseudoElement("::after").computedStyle("content")).toBe('"A"');
    expect(await session.locator(".tile").nth(1).pseudoElement("::before").computedStyle("content")).toBe("none");
    expect(await session.locator("#item").pseudoElement("::marker").computedStyle("color")).toBe("rgb(0, 128, 0)");
    expect(await session.locator("#name").pseudoElement("::placeholder").computedStyle("color")).toBe("rgb(0, 0, 255)");
    expect(await card.pseudoElement("::selection").computedStyle("background-color")).toBe("rgb(255, 255, 0)");
    await session.evaluate("document.getElementById('dlg').showModal()");
    expect(await session.locator("#dlg").pseudoElement("::backdrop").computedStyle("background-color")).toBe("rgb(0, 0, 100)");
    expect(await session.locator("#para").pseudoElement("::highlight(search)").computedStyle("background-color")).toBe("rgb(255, 165, 0)");

    await card.pseudoElement("::after").expectSameComputedStyleAs("#card", "color");
    await card.expectSameComputedStyleAs(card.pseudoElement("::after"), "color");
    await card.pseudoElement("::after").expectSameComputedStyleAs(card.pseudoElement("::before"), {here: "padding-left", there: "padding-right"});
    await expect(card.pseudoElement("::before").expectSameComputedStyleAs("#card", "color", {timeoutMs: 200})).rejects.toMatchObject({
      code: "TIMEOUT",
      trajectory: expect.arrayContaining([expect.objectContaining({retryReason: expect.stringContaining('color: "rgb(255, 0, 0)" vs "rgb(10, 20, 30)"')})]),
    });

    const started = Date.now();
    for (const refused of [
      () => card.pseudoElement("::before").click({timeoutMs: 10_000}),
      () => card.pseudoElement("::before").boundingBox({timeoutMs: 10_000}),
      () => card.pseudoElement("::before").expectText("B", {timeoutMs: 10_000}),
      () => card.pseudoElement("::before").expectExists({timeoutMs: 10_000}),
      () => session.locator("div").within(card.pseudoElement("::before")).textContent({timeoutMs: 10_000}),
      () => card.expectAbove(card.pseudoElement("::before"), {timeoutMs: 10_000}),
    ]) {
      await expect(refused()).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("::before is a pseudo-element, which only the computed-style methods can read")});
    }
    expect(Date.now() - started).toBeLessThan(5_000);

    for (const name of ["before", ":before", ""]) {
      await expect(card.pseudoElement(name).computedStyle("color", {timeoutMs: 10_000})).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining(`PseudoElement requires a name starting with "::", got "${name}"`)});
    }
  });

  it("refuses a selector that can never work at once, whether or not the selectors before it match", async () => {
    await session.prepare();
    await session.navigate(`${baseUrl}/pseudo_elements.html`);
    const upload = join(artifactDir, "pseudo-upload.txt");
    await writeFile(upload, "pseudo");
    const pseudo = session.locator("#card").pseudoElement("::before");
    const started = Date.now();
    for (const refused of [
      () => session.boundingBoxes(["#nope", pseudo], {timeoutMs: 10_000}),
      () => session.locator("#nope").expectAbove(pseudo, {timeoutMs: 10_000}),
      () => session.locator("#nope").dragTo(pseudo, {timeoutMs: 10_000}),
      () => session.locator("#nope").realistic().dragTo(pseudo, {timeoutMs: 10_000}),
      () => session.locator("#nope").scrollIntoView({within: pseudo, timeoutMs: 10_000}),
      () => session.locator("p").within("#nope").filter({has: pseudo}).textContent({timeoutMs: 10_000}),
      () => pseudo.setUploadFiles([upload], {timeoutMs: 10_000}),
      () => session.locator("#name").within(session.locator("body").pseudoElement("::before")).setUploadFiles([upload], {timeoutMs: 10_000}),
      () => pseudo.captureScreenshot(),
      () => session.captureScreenshot({mask: [pseudo]}),
      () => pseudo.expectScreenshot("visual/pseudo-subject", {timeoutMs: 10_000}),
      () => session.expectScreenshot("visual/pseudo-mask", {mask: [pseudo], timeoutMs: 10_000}),
      () => session.waitForFrame({has: pseudo}, {timeoutMs: 10_000}),
      () => session.waitForTab({has: pseudo}, {timeoutMs: 10_000}),
      () => session.findTab({has: pseudo}),
      () => session.locator("#missing").captureScreenshot({mask: ["#card", pseudo]}),
      () => session.locator("#missing").expectScreenshot("visual/missing-pseudo-mask", {mask: [pseudo], timeoutMs: 10_000}),
    ]) {
      await expect(refused()).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("::before is a pseudo-element, which only the computed-style methods can read")});
    }
    for (const refused of [
      () => session.boundingBoxes(["#nope", "#card["], {timeoutMs: 10_000}),
      () => session.locator("#nope").expectAbove(session.locator("#card[").filter({visible: true}), {timeoutMs: 10_000}),
    ]) {
      await expect(refused()).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("is not a valid selector")});
    }
    // an empty container is refused too, not dropped as though none had been given
    await expect(session.locator("#card").scrollIntoView({within: "", timeoutMs: 10_000})).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("locator value is required")});
    expect(Date.now() - started).toBeLessThan(5_000);
  });

  it("pierces >>> before it applies a refinement, through a shadow root and a same-origin iframe", async () => {
    await session.prepare();
    await session.navigate(`${baseUrl}/shadow.html`);
    for (const host of ["my-widget", "#inner"]) {
      const tags = session.locator(`${host} >>> .tag`);
      await tags.expectCount(2);
      await tags.filter({visible: true}).expectCount(1);
      expect(await tags.filter({visible: true}).textContent()).toBe("P");
      await tags.filter({hasAttribute: {name: "data-kind", value: "q"}}).expectCount(1);
      expect(await tags.first().pseudoElement("::before").computedStyle("content")).toBe('"T"');
      expect(await tags.filter({visible: true}).pseudoElement("::before").computedStyle("content")).toBe('"T"');
    }
  });

  it("combines and scopes locators across the boundary >>> crosses, through a shadow root and a same-origin iframe", async () => {
    await session.prepare();
    await session.navigate(`${baseUrl}/shadow.html`);
    for (const [host, textScope] of [["my-widget", "my-widget"], ["#inner", "#inner >>> body"]] as const) {
      const tags = session.locator(`${host} >>> .tag`);
      await tags.expectCount(2);
      // and/or combine what each operand found, wherever it lives, in document order
      expect(await tags.or("#hello").currentInnerTexts()).toEqual(["Shadow Testpage", "P", "Q"]);
      await tags.and(`${host} >>> [data-kind=q]`).expectCount(1);
      await tags.and("#hello").expectCount(0);
      // a scope holds what is inside its shadow root or its iframe
      await tags.within(host).expectCount(2);
      await tags.notWithin(host).expectCount(0);
      await tags.notWithin("#hello").expectCount(2);
      await session.locator(host).filter({has: tags.filter({visible: true})}).expectCount(1);
      await session.locator(host).filter({notHas: tags}).expectCount(0);
      // and a semantic locator searches inside a scope across the boundary
      await session.getByText("P").within(textScope).expectCount(1);
      expect(await session.getByText("P").within(textScope).getAttribute("data-kind")).toBe("p");
    }
  });

  it("refuses a locator from another session in expectSameComputedStyleAs, even with identical selectors", async () => {
    await session.prepare();
    await session.navigate(`${baseUrl}/pseudo_elements.html`);
    const other = await browser.openSession();
    await other.navigate(`${baseUrl}/pseudo_elements.html`);
    for (const foreign of [other.locator("#card"), other.locator("#card").pseudoElement("::before")]) {
      await expect(session.locator("#card").expectSameComputedStyleAs(foreign, "color")).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("different session")});
    }
  });

  it("intercepts a request that keyboard input starts straight after the first registration", async () => {
    for (let round = 0; round < 25; round++) {
      await session.prepare();
      await session.navigate(baseUrl);
      await session.evaluate(`(() => {
        const until = performance.now() + 2000
        let pressed = false
        window.addEventListener("keydown", () => { pressed = true; fetch("/network-json?pressed", {method: "POST"}) })
        const busy = () => {
          const t = performance.now(); while (performance.now() - t < 14) {}
          if (!pressed && performance.now() < until) requestAnimationFrame(busy)
        }
        busy()
      })()`);
      const hold = await session.holdResponse(endsWith("/network-json?pressed"));
      await session.sendKeys("a");
      await hold.await({timeoutMs: 1_000});
      await hold.release();
    }
  });

  it("reads the response body before starting the callback timeout", async () => {
    await session.prepare();
    await session.navigate(baseUrl);
    const route = await session.routeResponse(endsWith("/slow-callback"), (response) => ({
      status: 202,
      body: new TextEncoder().encode(new TextDecoder().decode(response.body).toUpperCase()),
    }), {timeoutMs: 200});
    try {
      expect(await session.evaluateAsync(`fetch("/slow-callback").then(async response => [response.status, await response.text()])`)).toEqual([202, "SLOW BODY"]);
      expect((await route.stats()).lastError).toBeFalsy();
    } finally {
      await route.remove();
    }
  });

  it("continues redirects whose response body Chrome refuses to transfer", async () => {
    await session.prepare();
    await session.navigate(baseUrl);
    let invoked = 0;
    const route = await session.routeResponse(endsWith("/redirect-response"), () => {
      invoked++;
      return {status: 204};
    });
    try {
      expect(await session.evaluateAsync(`fetch("/redirect-response").then(response => response.text())`)).toBe("redirect final");
      expect(invoked).toBe(0);
      expect((await route.stats()).lastError).toContain("response body");
    } finally {
      await route.remove();
    }
  });

  it("bridges dialog, download, and network lifecycles through the real daemon", async () => {
    await session.prepare();
    await session.navigate(baseUrl);

    const dialogs = await session.handleDialogs("prompt", {message: contains("name"), accept: true, promptText: "Ada"});
    expect(await session.evaluate(`window.prompt("name", "default")`)).toBe("Ada");
    expect((await session.dialogs({type: "prompt"})).at(-1)).toMatchObject({accepted: true, promptText: "Ada", autoHandled: false});
    await dialogs.remove();
    expect(await session.evaluate(`window.confirm("default handling")`)).toBe(false);
    expect((await session.dialogs({type: "confirm"})).at(-1)).toMatchObject({accepted: false, autoHandled: true});

    await session.evaluate(`{ const a = document.createElement("a"); a.href = "/download"; a.download = "eventful.bin"; a.click(); }`);
    const download = await session.expectDownload({filename: "eventful.bin", state: "complete", content: new Uint8Array([0xff, 0x00, 0x41])}, {timeoutMs: 2_000});
    expect(await download.content({maxBytes: 16})).toEqual(new Uint8Array([0xff, 0x00, 0x41]));

    await session.evaluate(`{ const a = document.createElement("a"); a.href = "/slow-download"; a.download = "slow.bin"; a.click(); }`);
    const slowDownload = await session.expectDownload({filename: "slow.bin", state: "active"}, {timeoutMs: 2_000});
    await slowDownload.cancel();
    expect((await session.downloads({filename: "slow.bin"})).at(-1)?.state).toBe("cancelled");
    const stub = await session.stubRequest(endsWith("/stub"), {status: 201, headers: [{name: "x-stub", value: "yes"}], body: new TextEncoder().encode("stubbed")});
    const stubbedResponse = await session.evaluateAsync(`fetch("/stub").then(async response => [response.status, response.headers.get("x-stub"), await response.text()])`).catch((error: unknown) => { throw new Error("stubRequest live fetch failed", {cause: error}); });
    expect(stubbedResponse).toEqual([201, "yes", "stubbed"]);
    expect(await stub.count()).toBe(1);
    await stub.remove();

    const abort = await session.abortRequest(endsWith("/abort-me"));
    const abortedRequest = await session.evaluateAsync(`fetch("/abort-me")`).catch((error: unknown) => error);
    expect(abortedRequest, "abortRequest must fail the matching fetch").toBeInstanceOf(BilobaError);
    expect(await abort.count()).toBe(1);
    await abort.remove();

    const requestModifier = await session.modifyRequest(endsWith("/rewrite-me"), {
      url: `${baseUrl}/echo-request`,
      method: "POST",
      headers: [{name: "x-modified", value: "yes"}],
      body: new TextEncoder().encode("rewritten"),
    });
    const rewrittenRequest = await session.evaluateAsync(`fetch("/rewrite-me").then(response => response.json())`).catch((error: unknown) => { throw new Error("modifyRequest live fetch failed", {cause: error}); });
    expect(rewrittenRequest).toEqual({method: "POST", header: "yes", body: "rewritten"});
    await requestModifier.remove();

    const winner = await session.abortRequest(endsWith("/shadow"));
    const shadowed = await session.abortRequest(endsWith("/shadow"));
    expect(await session.evaluateAsync(`fetch("/shadow")`).catch((error: unknown) => error)).toBeInstanceOf(BilobaError);
    const shadow = (await session.networkShadowDiagnostics()).at(-1);
    expect(shadow?.winner.id).toBe(winner.id);
    expect(shadow?.shadowed.map(({id}) => id)).toContain(shadowed.id);
    await winner.remove();
    await shadowed.remove();

    const transform = await session.routeResponse(endsWith("/callback"), async (response) => ({status: 202, headers: [{name: "x-original-duplicates", value: String(response.headers.filter(({name}) => name.toLowerCase() === "x-duplicate").length)}], body: new TextEncoder().encode(new TextDecoder().decode(response.body).toUpperCase())}));
    expect(await session.evaluateAsync(`fetch("/callback").then(async response => [response.status, response.headers.get("x-original-duplicates"), await response.text()])`)).toEqual([202, "2", "CALLBACK"]);
    await transform.remove();

    // A callback replaces the response, as ResponseModification.Using does: an unset status means
    // 200, and an unset body means none.  Patching instead handed the page a 204 that still carried
    // the original body - something a response is never allowed to be.
    const statusOnly = await session.routeResponse(endsWith("/callback"), () => ({status: 204}));
    expect(await session.evaluateAsync(`fetch("/callback").then(async response => [response.status, await response.text()])`)).toEqual([204, ""]);
    await statusOnly.remove();
    const bodyOnly = await session.routeResponse(endsWith("/callback"), () => ({body: new TextEncoder().encode("replaced")}));
    expect(await session.evaluateAsync(`fetch("/callback").then(async response => [response.status, await response.text()])`)).toEqual([200, "replaced"]);
    await bodyOnly.remove();
    // An explicitly empty replacement body has to reach Chrome as an empty body.  Fetch.fulfillRequest
    // reads an absent body as "reuse the original response body", and at the response stage that body
    // has already been taken as a stream - so the request was never resolved and the page hung.
    const emptyBody = await session.routeResponse(endsWith("/callback"), () => ({status: 204, body: new Uint8Array()}));
    expect(await session.evaluateAsync(`fetch("/callback").then(async response => [response.status, await response.text()])`)).toEqual([204, ""]);
    await emptyBody.remove();
    // The same holds when the real response is the empty one: a transform that keeps its body, or a
    // hold that releases it, still has to send that empty body explicitly (onsi/biloba#45).
    const emptyOriginal = await session.routeResponse(endsWith("/empty"), (response) => ({status: response.status, headers: [{name: "x-touched", value: "1"}], body: response.body}));
    expect(await session.evaluateAsync(`fetch("/empty", {method: "POST"}).then(async response => [response.status, response.headers.get("x-touched"), await response.text()])`)).toEqual([202, "1", ""]);
    await emptyOriginal.remove();
    const emptyHold = await session.holdResponse(endsWith("/empty"));
    await session.evaluate(`{ window.__emptyHeld = fetch("/empty", {method: "POST"}).then(async response => [response.status, await response.text()]); }`);
    expect(new TextDecoder().decode((await emptyHold.await({timeoutMs: 2_000})).body)).toBe("");
    await emptyHold.release();
    expect(await session.evaluateAsync(`window.__emptyHeld`)).toEqual([202, ""]);

    const failingTransform = await session.routeResponse(endsWith("/callback"), () => { throw new Error("route failed"); });
    expect(await session.evaluateAsync(`fetch("/callback").then(response => response.text())`)).toBe("callback");
    expect((await failingTransform.stats()).lastError).toContain("route failed");
    await failingTransform.remove();
    const timedTransform = await session.routeResponse(endsWith("/callback"), async () => { await new Promise((resolve) => setTimeout(resolve, 100)); return {status: 204}; }, {timeoutMs: 20});
    expect(await session.evaluateAsync(`fetch("/callback").then(response => response.text())`)).toBe("callback");
    expect((await timedTransform.stats()).lastError).toBeTruthy();
    await timedTransform.remove();

    const responseModifier = await session.modifyResponse(endsWith("/network-json"), {status: 203, body: new TextEncoder().encode("modified")});
    expect(await session.evaluateAsync(`fetch("/network-json").then(async response => [response.status, await response.text()])`)).toEqual([203, "modified"]);
    await responseModifier.remove();

    const hold = await session.holdResponse(contains("/callback?hold="), {limit: 2, maxBodyBytes: 1_024});
    await session.evaluate(`{ void fetch("/callback?hold=one"); void fetch("/callback?hold=two"); void fetch("/callback?hold=three"); }`);
    const firstHeld = await hold.await({timeoutMs: 2_000});
    expect(firstHeld).toMatchObject({status: 200});
    expect(firstHeld.url).toContain("hold=");
    expect(new TextDecoder().decode(firstHeld.body)).toBe("callback");
    expect(firstHeld.headers.filter(({name}) => name.toLowerCase() === "x-duplicate")).toHaveLength(2);
    await expect.poll(async () => (await hold.stats()).holding, {timeout: 2_000}).toBe(2);
    await hold.release(firstHeld);
    const secondHeld = await hold.await({timeoutMs: 2_000});
    expect(secondHeld.id).not.toBe(firstHeld.id);
    await hold.releaseNext();
    const holdStats = await hold.stats();
    expect(holdStats.count).toBe(3);
    expect(holdStats.held + holdStats.passedThrough).toBe(3);
    expect(holdStats.holding).toBe(holdStats.held - 2);
    await hold.releaseAll();

    await session.evaluateAsync(`fetch("/observed", {method:"POST"}).then(response => response.text())`);
    expect((await session.waitForRequest({url: endsWith("/observed"), method: "POST"}, {timeoutMs: 1_000})).method).toBe("POST");
    expect((await session.requests({url: endsWith("/observed")})).length).toBeGreaterThan(0);
    expect((await session.responses({url: endsWith("/observed")})).length).toBeGreaterThan(0);
    const observed = await session.requests({url: endsWith("/observed")});
    expect(observed[0]).toMatchObject({status: 200, failure: ""});
    await session.evaluateAsync(`Promise.all([fetch("/not-found").then(response => response.text()), fetch("http://127.0.0.1:1/unreachable").catch(() => null)])`);
    const failed = await session.waitForRequest({url: endsWith("/unreachable"), failed: true}, {timeoutMs: 1_000});
    expect(failed.url).toContain("/unreachable");
    expect(failed.failure).toMatch(/^net::ERR_/);
    expect(failed.status).toBe(0);
    expect((await session.requests({status: 404})).map(({url}) => new URL(url).pathname)).toContain("/not-found");
    expect((await session.responses({status: 404})).map(({url}) => new URL(url).pathname)).toContain("/not-found");
    expect((await session.responses({status: 404})).every(({status}) => status === 404)).toBe(true);
    expect(await session.requests({url: endsWith("/not-found"), failed: true})).toEqual([]);

    const idleHold = await session.holdResponse(contains("/network-json?idle"));
    await session.evaluate(`void fetch("/network-json?idle")`);
    await idleHold.await({timeoutMs: 2_000});
    const busy = await session.expectNetworkIdle({timeoutMs: 150}).catch((error: unknown) => error);
    expect(busy).toBeInstanceOf(BilobaError);
    expect((busy as BilobaError).code).toBe("TIMEOUT");
    expect((busy as BilobaError).message).toMatch(/1 in-flight request\(s\)\n {2}GET http:\/\/\S+\/network-json\?idle \(Fetch, in flight for \d+ms\)/);
    await idleHold.releaseAll();

    const idle = await session.expectNetworkIdle({timeoutMs: 1_000});
    expect(idle.attemptCount).toBeGreaterThan(0);
    // The trajectory is the poll's own attempts. Reporting it empty made this a typed result whose
    // diagnostic half was a fiction, so "the network never went idle" said nothing about what the
    // in-flight count had been doing.
    expect(idle.trajectory).toHaveLength(idle.attemptCount);
    expect(idle.trajectory[0]).toMatchObject({attempt: 1, elapsedMs: expect.any(Number)});

    await session.setOffline(true);
    expect(await session.networkState()).toMatchObject({offline: true});
    expect(await session.evaluate("navigator.onLine")).toBe(false);
    await session.resetNetworkState();
    expect(await session.evaluateAsync(`fetch("/network-json").then(response => response.text())`)).toBe("network");
    await session.setNetworkState({latencyMs: 20, downloadThroughput: 64_000, uploadThroughput: 32_000, connectionType: "wifi"});
    expect(await session.networkState()).toMatchObject({latencyMs: 20, downloadThroughput: 64_000, uploadThroughput: 32_000, connectionType: "wifi"});
    await session.resetNetworkState();
    await session.setCacheEnabled(false);
    await session.setCacheEnabled(true);
    let staleCallbackInvocations = 0;
    await session.routeResponse(endsWith("/callback"), () => { staleCallbackInvocations++; return {status: 204}; });
    await session.prepare();
    await session.navigate(baseUrl);
    expect(await session.evaluateAsync(`fetch("/callback").then(response => response.text())`)).toBe("callback");
    expect(staleCallbackInvocations).toBe(0);
  });

  it("pushes automatic dialog warnings to the warning sink and resets its cursor", async () => {
    const warnings: Array<{message: string}> = [];
    const warningBrowser = await connect({daemonExecutable: daemonExecutable!, chromeWsUrl: sharedBrowser.wsURL, artifactDir, warningSink: (warning) => warnings.push(warning)});
    try {
      const warningSession = await warningBrowser.openSession();
      await warningSession.navigate(baseUrl);
      await warningSession.getByRole("button", {name: "Increment"}).click();
      await warningSession.evaluate(`window.addEventListener("beforeunload", event => { event.preventDefault(); event.returnValue = "leave"; })`);
      await warningSession.navigate(`${baseUrl}/?after-beforeunload=1`);
      expect(warnings.map(({message}) => message)).toContainEqual(expect.stringContaining("beforeunload"));
      await warningSession.evaluateAsync(`new Promise(resolve => setTimeout(() => { window.confirm("timer warning"); resolve(true); }, 25))`);
      expect(warnings.map(({message}) => message)).toContainEqual(expect.stringContaining("timer warning"));
      await warningSession.prepare();
      await warningSession.navigate(baseUrl);
      await warningSession.evaluateAsync(`new Promise(resolve => setTimeout(() => { window.alert("after prepare"); resolve(true); }, 25))`);
      expect(warnings.map(({message}) => message)).toContainEqual(expect.stringContaining("after prepare"));
    } finally {
      await warningBrowser.close();
    }
  });

  it("cancels active downloads explicitly and during prepare before close", async () => {
    const downloadBrowser = await connect({daemonExecutable: daemonExecutable!, chromeWsUrl: sharedBrowser.wsURL, artifactDir});
    try {
      const closeSession = await downloadBrowser.openSession();
      await closeSession.navigate(baseUrl);
      await closeSession.evaluate(`{ const a = document.createElement("a"); a.href = "/slow-download"; a.download = "slow.bin"; a.click(); }`);
      const closeDownload = await closeSession.expectDownload({filename: "slow.bin", state: "active"}, {timeoutMs: 2_000});
      await expect(closeSession.close()).rejects.toBeInstanceOf(BilobaError);
      expect(await closeSession.url()).toContain(baseUrl);
      await closeDownload.cancel();
      await closeSession.close();

      const prepareSession = await downloadBrowser.openSession();
      await prepareSession.navigate(baseUrl);
      await prepareSession.evaluate(`{ const a = document.createElement("a"); a.href = "/slow-download"; a.download = "slow.bin"; a.click(); }`);
      await prepareSession.expectDownload({filename: "slow.bin", state: "active"}, {timeoutMs: 2_000});
      await prepareSession.prepare();
      expect(await prepareSession.downloads()).toEqual([]);
      await prepareSession.close();
    } finally {
      await downloadBrowser.close();
    }
  });

  it("keeps the typed DOM surface runner-neutral through the real daemon", async () => {
    await session.prepare();
    await session.navigate(baseUrl);

    await session.getByLabel("Name", {exact: true}).within("#profile").expectVisible();
    await session.getByPlaceholder("Full name").expectVisible();
    await session.getByAltText("Parity mark").expectVisible();
    await session.getByTitle("Biloba image").expectVisible();
    await session.getByTestId("custom-id", {attribute: "data-qa"}).expectText("custom selector");
    await session.xpath(xpath("div").withID("surface")).and(".primary").expectVisible();

    const surface = session.locator("#surface");
    expect(await surface.innerText()).toContain("DOM");
    expect(await surface.textContent()).toContain("surface");
    expect(await surface.normalizedText()).toBe("DOM surface");
    await surface.expectNormalizedText("DOM surface");
    // Go's HaveText normalizes innerText - the rendered text.  #rendered-text is the fixture that can
    // tell the two sources apart: normalizing textContent instead would return the display:none span
    // and would miss the text-transform.
    const rendered = session.locator("#rendered-text");
    expect(await rendered.normalizedText()).toBe("visible SHOUT");
    await rendered.expectNormalizedText("visible SHOUT");
    expect(await rendered.textContent()).toContain("SECRET");
    expect(await session.locator("#rendered-text").currentNormalizedTexts()).toEqual(["visible SHOUT"]);
    expect(await surface.innerHTML()).toContain("DOM");
    await surface.expectInnerText(contains("DOM"));
    await surface.expectTextContent(contains("surface"));
    await surface.expectInnerHTML(contains("DOM"));
    expect(await session.locator(".surface-item").currentInnerTexts()).toEqual(["first", "second"]);
    expect(await session.locator(".surface-item").currentTextContents()).toEqual(["first", "second"]);
    expect(await session.locator(".surface-item").currentNormalizedTexts()).toEqual(["first", "second"]);
    await session.locator(".surface-item").expectEachInnerText(/first|second/);
    await session.locator(".surface-item").expectEachTextContent(/first|second/);
    await session.locator(".surface-item").expectEachNormalizedText(/first|second/);
    expect(await surface.classes()).toEqual(["primary", "wide"]);
    expect(await session.locator(".surface-item").currentClasses()).toEqual([["surface-item"], ["surface-item"]]);
    await surface.expectClass("primary");
    await session.locator(".surface-item").expectEachClass("surface-item");
    await session.locator(".surface-item").expectDistinctAttributeCount("data-kind", 2);
    expect(await surface.attributes(["class", {name: "missing", allowMissing: true}])).toEqual({class: "primary wide", missing: null});
    await surface.expectAttributePresent("class");
    expect(await session.locator(".surface-item").currentAttributes(["data-kind"])).toEqual([{ "data-kind": "one" }, { "data-kind": "two" }]);
    await session.locator(".surface-item").expectEachAttribute("data-kind", /one|two/);
    expect(await surface.jsonAttribute("data-json")).toEqual({ready: true});
    await surface.expectJSONAttribute("data-json", {ready: true});
    expect(await surface.properties(["id", {name: "missing", allowMissing: true}])).toEqual({id: "surface", missing: null});
    await surface.expectPropertyPresent("id");
    expect(await session.locator(".surface-item").currentProperty("textContent")).toEqual(["first", "second"]);
    expect(await session.locator(".surface-item").currentProperties(["id"])).toEqual([{id: ""}, {id: ""}]);
    await session.locator(".surface-item").expectEachProperty("className", "surface-item");

    const name = session.getByTestId("name");
    await name.setValue("Ada");
    expect(await name.currentValues()).toEqual(["Ada"]);
    await name.focus();
    await name.expectFocused();
    await name.blur();
    await name.expectNotFocused();
    await name.type("a", {modifiers: ["Shift"]});
    expect(await name.value()).toBe("Adaa");
    await session.sendKeys("x", {modifiers: ["Control"]});
    expect(await session.locator("#key-modifiers").textContent()).toBe("x:false:true");
    // a key sent with Control, Alt, or Meta held is a shortcut: keydown fires, but no keypress and no text.
    // "q" is no editing shortcut on any platform (Ctrl+Z, say, would undo the last edit on Linux).
    expect(await session.locator("#last-keypress").textContent()).toBe("a");
    for (const modifier of ["Control", "Alt", "Meta"] as const) {
      await name.type("q", {modifiers: [modifier]});
    }
    expect(await name.value()).toBe("Adaa");
    expect(await session.locator("#last-keypress").textContent()).toBe("a");
    await session.locator("#accepted").setValue(true);
    await session.locator("#accepted").expectChecked();
    await session.locator("#choice").selectOption(optionLabel("Beta"));
    expect(await session.locator("#choice").value()).toBe("b");

    await surface.setProperty("dataset.state", "changed");
    await session.locator(".surface-item").setPropertyAll("dataset.changed", true);
    expect(await session.locator(".surface-item").currentProperty("dataset.changed")).toEqual(["true", "true"]);
    expect(await surface.getAttribute("data-state")).toBe("changed");
    expect(await surface.invokeMethod("getAttribute", ["data-state"])).toBe("changed");
    expect(await surface.invoke("(element, prefix) => prefix + element.id", ["id:"])).toBe("id:surface");
    expect(await session.locator(".surface-item").invokeMethodAll("getAttribute", ["data-kind"])).toEqual(["one", "two"]);
    expect(await session.locator(".surface-item").invokeAll("element => element.textContent.toUpperCase()")).toEqual(["FIRST", "SECOND"]);

    await session.locator("#pointer-target").click({position: {x: 3, y: 3}, modifiers: ["Shift"]});
    expect(await session.locator("#pointer-log").textContent()).toBe("click:0:true");
    await session.locator("#pointer-target").dblclick();
    expect(await session.locator("#pointer-log").textContent()).toBe("double");
    await session.locator("#pointer-target").rightClick();
    expect(await session.locator("#pointer-log").textContent()).toBe("right");
    await session.locator("#pointer-target").middleClick();
    expect(await session.locator("#pointer-log").textContent()).toBe("middle");
    await session.locator(".bulk").clickAll();
    expect(await session.locator("#bulk-count").textContent()).toBe("2");
    await session.locator("#pointer-target").tap();
    await session.locator("#pointer-target").realistic().tap();
    await session.locator("#hover-target").hover();
    await session.locator("#pointer-target").realistic().click();
    await session.locator("#hover-target").realistic().hover();
    await session.locator(".bulk").realistic().clickAll();
    expect(await session.locator("#bulk-count").textContent()).toBe("4");
    await session.locator("#drag-source").dragTo("#drag-target");
    await session.locator("#drag-source").realistic().dragTo("#drag-target");
    expect(await session.locator("#drag-count").textContent()).toBe("2");

    const scrollbox = session.locator("#scrollbox");
    await session.locator("#scroll-target").scrollIntoView({within: scrollbox, topOffset: 5});
    expect((await scrollbox.scrollOffset()).top).toBeGreaterThan(0);
    await scrollbox.scrollWheel(0, 10);
    await scrollbox.realistic().scrollWheel(0, -10);
    await session.locator("#selection").selectText({substring: "phrase", occurrence: 2});
    expect(await session.evaluate("window.getSelection().toString()")).toBe("phrase");
    await session.locator("#selection").selectRange(0, 6);
    expect(await session.evaluate("window.getSelection().toString()")).toBe("select");
    await session.clearSelection();
    expect(await session.evaluate("window.getSelection().toString()")).toBe("");

    const box = await session.locator("#geometry-a").boundingBox();
    expect(box.width).toBe(60);
    expect((await session.locator("#geometry-a").offsetWithin("#geometry")).top).toBe(10);
    expect((await session.locator("#geometry-a").relativeBoxes("#geometry-b")).other.top).toBeGreaterThan(box.top);
    expect((await session.locator("#geometry-a").gapBetween("#geometry-b")).top).toBe(-60);
    expect(await session.locator("#geometry-a").documentOrder("#geometry-b")).toBe("before");
    // Every one of these is fed the exact value its own read just returned.  The daemon answers in Go
    // types (a named string for document order, structs for the boxes) while the expectation arrives
    // as decoded JSON, so without rendering the observation into its JSON shape these assertions can
    // never pass - they can only time out, which is indistinguishable from a slow page.
    await session.locator("#geometry-a").expectDocumentOrder("#geometry-b", "before");
    await session.locator("#geometry-a").expectBefore("#geometry-b");
    await session.locator("#geometry-b").expectAfter("#geometry-a");
    await session.locator("#geometry-a").expectBoundingBox(equalTo(box));
    await session.locator("#geometry-a").expectScrollOffset(equalTo(await session.locator("#geometry-a").scrollOffset()));
    await session.locator("#geometry-a").expectOffsetWithin("#geometry", equalTo(await session.locator("#geometry-a").offsetWithin("#geometry")));
    await session.locator("#geometry-a").expectRelativeBoxes("#geometry-b", equalTo(await session.locator("#geometry-a").relativeBoxes("#geometry-b")));
    await session.locator("#geometry-a").expectGapBetween("#geometry-b", equalTo(await session.locator("#geometry-a").gapBetween("#geometry-b")));
    const boxes = await session.boundingBoxes(["#geometry-a", session.locator("#geometry-b"), "#geometry-c"]);
    expect(boxes.map((each) => each.top - box.top)).toEqual([0, 60, 120]);
    await session.expectBoundingBoxes(["#geometry-a", "#geometry-b", "#geometry-c"], equalTo(boxes));
    const expanded = await session.boundingBoxes(["#geometry", allMatches(session.locator("#geometry > div")), "#geometry-b"]);
    expect(expanded.slice(1)).toEqual([...boxes, boxes[1]]);
    await session.expectBoundingBoxes([allMatches("#geometry > div")], equalTo(boxes));
    await expect(session.boundingBoxes(["#geometry-a", allMatches(".geometry-nope")], {timeoutMs: 200})).rejects.toMatchObject({
      trajectory: expect.arrayContaining([expect.objectContaining({retryReason: expect.stringContaining('locator(".geometry-nope") (selector 2 of 2)')})]),
    });
    await expect(session.boundingBoxes(["#geometry-a", "#geometry-nope"], {timeoutMs: 200})).rejects.toMatchObject({
      code: "TIMEOUT",
      locator: 'locator("#geometry-a"), locator("#geometry-nope")',
      trajectory: expect.arrayContaining([expect.objectContaining({retryReason: expect.stringContaining('could not find DOM element matching selector: locator("#geometry-nope") (selector 2 of 2)')})]),
    });
    await session.locator("#geometry-a").expectGeometry("above", "#geometry-b");
    await session.locator("#geometry-a").expectInViewport({fully: true});
    expect(await surface.computedStyle("color")).toBe("rgb(10, 20, 30)");
    expect(await surface.computedStyleNumber("font-size")).toBe(16);
    await surface.expectComputedStyle("color", "rgb(10, 20, 30)");
    await surface.expectComputedStyleNumber("font-size", 16);
    await surface.expectComputedColor("color", "#0a141e");
    await surface.expectSameComputedStyleAs("#surface-twin", "font-size");
    await surface.expectSameComputedStyleAs(session.locator("#surface-odd"), ["color"]);
    await surface.expectSameComputedStyleAs("#surface-twin", ["font-size", {here: "color", there: "--tint"}]);
    await expect(surface.expectSameComputedStyleAs("#surface-twin", {here: "font-size", there: "--tint"}, {timeoutMs: 200})).rejects.toMatchObject({
      trajectory: expect.arrayContaining([expect.objectContaining({retryReason: expect.stringContaining('font-size / --tint: "16px" vs "rgb(10, 20, 30)"')})]),
    });
    await expect(surface.expectSameComputedStyleAs("#surface-odd", ["color", "font-size"], {timeoutMs: 200})).rejects.toMatchObject({
      code: "TIMEOUT",
      trajectory: expect.arrayContaining([expect.objectContaining({retryReason: expect.stringContaining('font-size: "16px" vs "12px"')})]),
    });
    await expect(surface.expectSameComputedStyleAs("#surface-nope", "color", {timeoutMs: 200})).rejects.toMatchObject({
      trajectory: expect.arrayContaining([expect.objectContaining({retryReason: expect.stringContaining('could not find DOM element matching other selector: locator("#surface-nope")')})]),
    });
    expect(await session.normalizeColor("#0a141e")).toBe("rgb(10, 20, 30)");
  });

  it("keeps lifecycle state and live handles coherent through the real daemon", async () => {
    await session.prepare();
    const startingSize = await session.windowSize();
    await session.navigate(baseUrl);
    const startingEmulation = await session.evaluate(`[Intl.NumberFormat().resolvedOptions().locale, Intl.DateTimeFormat().resolvedOptions().timeZone, matchMedia('(prefers-color-scheme: dark)').matches, innerWidth, innerHeight, devicePixelRatio, navigator.userAgent, navigator.maxTouchPoints, screen.orientation.angle]`);
    const startingPermission = await session.evaluateAsync<string>(`navigator.permissions.query({name: "geolocation"}).then(result => result.state)`);
    expect(await session.url()).toBe(baseUrl + "/");
    await session.expectUrl(endsWith("/"));
    expect(await session.title()).toBe("");
    await session.evaluate(`document.title = "Biloba lifecycle"`);
    await session.expectTitle(contains("Biloba"));

    await session.setCookies([{name: "lifecycle", value: "ready", domain: "127.0.0.1", path: "/"}]);
    expect(await session.expectCookie({name: "lifecycle", value: "ready"})).toMatchObject({name: "lifecycle", value: "ready"});
    await session.expectCookieCount(numeric(">=", 1));
    expect(await session.findCookie({name: "lifecycle"})).toBeDefined();
    await session.clearCookies();
    expect(await session.getCookies()).toEqual([]);
    await session.setCookies([{name: "lifecycle", value: "ready", domain: "127.0.0.1", path: "/"}]);
    await session.localStorage().set("count", 3);
    await session.sessionStorage().set("token", {ready: true});
    expect(await session.localStorage().get<number>("count")).toEqual({found: true, value: 3});
    expect(await session.localStorage().getAll()).toEqual({count: 3});
    await session.localStorage().remove("count");
    expect(await session.localStorage().get("count")).toEqual({found: false});
    await session.localStorage().set("count", 3);
    expect(await session.sessionStorage().expectItem("token", {ready: true})).toEqual({ready: true});
    await session.sessionStorage().clear();
    expect(await session.sessionStorage().get("token")).toEqual({found: false});
    await session.sessionStorage().set("token", {ready: true});
    await session.localStorage().expectLength(1);
    await session.addInitScript(`window.lifecycleInit = "installed"`);

    await session.evaluate(`setTimeout(() => { window.lifecycleReady = 42 }, 25)`);
    expect(await session.waitForDefined<number>("window.lifecycleReady", {timeoutMs: 1_000})).toBe(42);
    const cancelled = new AbortController();
    const pendingWait = session.waitForDefined("window.neverDefined", {timeoutMs: 1_000, signal: cancelled.signal});
    cancelled.abort();
    await expect(pendingWait).rejects.toMatchObject({code: "CANCELLED"});
    expect(await session.outline()).toContain("Biloba parity");
    expect(await session.accessibilityOutline()).toContain("Biloba parity");
    await session.evaluate(`console.error("lifecycle-console")`);
    expect((await session.expectConsoleMessage("lifecycle-console", {type: "error"})).text).toBe("lifecycle-console");

    await session.setGeolocation({latitude: 0, longitude: 0, accuracy: 1});
    await session.setPermissions(baseUrl, {geolocation: "granted"});
    const position = await session.evaluateAsync<{latitude: number; longitude: number}>(`new Promise((resolve, reject) => navigator.geolocation.getCurrentPosition(p => resolve({latitude:p.coords.latitude, longitude:p.coords.longitude}), reject))`);
    expect(position).toEqual({latitude: 0, longitude: 0});
    // Permission names are navigator.permissions.query's: Chrome rejects CDP's internal ones.
    await session.setPermissions(baseUrl, {camera: "granted", microphone: "denied", "clipboard-read": "granted"});
    expect(await session.evaluateAsync(`Promise.all(["camera", "microphone", "clipboard-read"].map(name => navigator.permissions.query({name}).then(result => result.state)))`)).toEqual(["granted", "denied", "granted"]);
    await session.setLocale("fr-FR");
    await session.setTimezone("Europe/Paris");
    await session.setMedia({colorScheme: "dark", reducedMotion: "reduce"});
    await session.setDeviceMetrics({width: 320, height: 640, deviceScaleFactor: 2, mobile: true, touch: true, landscape: true});
    await session.setUserAgent("BilobaPhone/1.0");
    expect(await session.evaluate(`[Intl.NumberFormat().resolvedOptions().locale, Intl.DateTimeFormat().resolvedOptions().timeZone, matchMedia('(prefers-color-scheme: dark)').matches]`)).toEqual(["fr-FR", "Europe/Paris", true]);
    expect(await session.evaluate(`[screen.width, screen.height, devicePixelRatio, innerWidth]`)).toEqual([320, 640, 2, 980]);
    expect(await session.evaluate(`[navigator.maxTouchPoints > 0, screen.orientation.type, screen.orientation.angle, navigator.userAgent]`)).toEqual([true, "landscape-primary", 90, "BilobaPhone/1.0"]);
    expect(await session.evaluateAsync<string>(`fetch("/user-agent").then(response => response.text())`)).toBe("BilobaPhone/1.0");
    await session.navigate(baseUrl);
    expect(await session.evaluate("window.lifecycleInit")).toBe("installed");

    await session.setWindowSize(640, 480);
    expect(await session.windowSize()).toEqual({width: 640, height: 480});
    const closedSibling = await session.newTab();
    await closedSibling.navigate(baseUrl);
    expect((await session.tabs()).map((tab) => tab.id)).toEqual(expect.arrayContaining([session.id, closedSibling.id]));
    await expect(closedSibling.prepare()).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    await closedSibling.close();
    await expect(closedSibling.title()).rejects.toMatchObject({code: "DRIVER_CLOSED"});
    expect(await session.title()).toBe("");
    const sibling = await session.newTab();
    await sibling.navigate(baseUrl);
    await session.evaluate(`(() => { window.open(${JSON.stringify(baseUrl + "/?popup=1")}, "_blank"); return true })()`);
    const popup = await session.waitForTab({url: contains("popup=1")}, {timeoutMs: 2_000});
    expect(popup.contextId).toBe(session.contextId);
    expect((await session.spawnedTabs()).map((tab) => tab.id)).toContain(popup.id);
    expect((await session.findTab({url: contains("popup=1")}))?.id).toBe(popup.id);

    const prepared = await session.prepare();
    expect(prepared.invalidatedSessionIds).toEqual(expect.arrayContaining([sibling.id, popup.id]));
    await expect(sibling.title()).rejects.toMatchObject({code: "DRIVER_CLOSED"});
    expect(await session.windowSize()).toEqual(startingSize);
    expect(await session.consoleMessages()).toEqual([]);
    await session.navigate(baseUrl);
    expect(await session.evaluate(`[Intl.NumberFormat().resolvedOptions().locale, Intl.DateTimeFormat().resolvedOptions().timeZone, matchMedia('(prefers-color-scheme: dark)').matches, innerWidth, innerHeight, devicePixelRatio, navigator.userAgent, navigator.maxTouchPoints, screen.orientation.angle]`)).toEqual(startingEmulation);
    expect(await session.evaluateAsync<string>(`navigator.permissions.query({name: "geolocation"}).then(result => result.state)`)).toBe(startingPermission);
    await session.setPermissions(baseUrl, {geolocation: "granted"});
    const resetGeolocation = await session.evaluateAsync<number>(`new Promise(resolve => navigator.geolocation.getCurrentPosition(() => resolve(0), error => resolve(error.code), {timeout: 100}))`);
    expect(resetGeolocation).not.toBe(0);
    await session.resetPermissions();
    expect(await session.evaluate("typeof window.lifecycleInit")).toBe("undefined");
    expect(await session.localStorage().get("count")).toEqual({found: false});
    expect(await session.getCookies()).toEqual([]);
  });

  it("treats a non-200 page as navigable when the caller asks for that status", async () => {
    // Pairs with "treats a non-200 page as navigable when the spec asks for that status" in
    // graft_parity_test.go.  Go has Navigate/NavigateWithStatus; if TypeScript has only the former,
    // an error page is testable from one API and unreachable from the other.
    await session.prepare();
    await session.navigateWithStatus(`${baseUrl}/not-found`, 404);
    await session.getByRole("heading", {name: "Biloba parity"}).expectVisible();

    const failure = await session.navigate(`${baseUrl}/not-found`).catch((error: unknown) => error);
    expect(failure).toBeInstanceOf(BilobaError);
    expect((failure as BilobaError).code, "a wrong status is not a driver fault and not a retryable one").toBe("NAVIGATION");
    expect((failure as BilobaError).message).toContain("expected HTTP status 200");
  });

  it("returns structured failure output from the real daemon", async () => {
    await session.prepare();
    await session.navigate(baseUrl);

    const failure = await session.locator("#never").expectText("ready", {timeoutMs: 40, intervalMs: 5})
      .catch((error: unknown) => error);

    // Same contract the stub daemon is held to in client.test.ts - if the stub ever drifts from
    // what a real bilobad does here, this line fails.
    expectTimedOutAssertion(failure, {locator: `locator("#never")`, expected: "ready"});
    expect(failure.trajectory.length).toBeGreaterThan(1);
    expect(failure.domOutline).toContain("Biloba parity");
    expect(failure.screenshotPath).toMatch(/biloba-failure-\d+\.png$/);
  });

  it("refuses to satisfy an assertion whose selector never matched", async () => {
    // biloba.js raises a missing element as an error rather than answering false, so that a negated
    // matcher cannot pass against a selector that matches nothing - a vacuous green test.  The same
    // rule is what makes a read poll: expectNot* here must time out, not return "no".
    await session.prepare();
    await session.navigate(baseUrl);
    const fast = {timeoutMs: 60, intervalMs: 5};

    await expect(session.locator("#never").expectNotVisible(fast)).rejects.toMatchObject({code: "TIMEOUT"});
    await expect(session.locator("#never").expectNotEnabled(fast)).rejects.toMatchObject({code: "TIMEOUT"});
    await expect(session.locator("#never").expectNotClickable(fast)).rejects.toMatchObject({code: "TIMEOUT"});
    await expect(session.locator("#never").expectNotChecked(fast)).rejects.toMatchObject({code: "TIMEOUT"});
    await expect(session.locator("#never").expectNotFocused(fast)).rejects.toMatchObject({code: "TIMEOUT"});
    await expect(session.locator("#never").expectText(empty(), fast)).rejects.toMatchObject({code: "TIMEOUT"});
    await expect(session.locator("#never").expectValue(empty(), fast)).rejects.toMatchObject({code: "TIMEOUT"});

    // An element that exists but cannot answer the question is the same footgun: coercing the absent
    // property to false would make expectNotChecked pass forever against something never checkable.
    await expect(session.locator("#profile label").expectNotChecked(fast)).rejects.toMatchObject({code: "TIMEOUT"});

    // #accepted is a real checkbox, so the negation is answerable and must resolve.
    await session.locator("#accepted").expectNotChecked(fast);
    // Snapshot reads still answer "nothing matched" rather than failing.
    await session.locator("#never").expectNotExists(fast);
    expect(await session.locator("#never").count()).toBe(0);
  });

  it("polls a value read until the element arrives, rather than answering null", async () => {
    await session.prepare();
    await session.navigate(baseUrl);
    await session.evaluate(`setTimeout(() => {
      const input = document.createElement("input"); input.id = "late-value"; input.value = "arrived";
      const div = document.createElement("div"); div.id = "late-text"; div.textContent = "late text";
      document.body.append(input, div);
    }, 250)`);

    expect(await session.locator("#late-value").value({timeoutMs: 5_000})).toBe("arrived");
    expect(await session.locator("#late-text").text({timeoutMs: 5_000})).toBe("late text");
  });

  it("rejects an action that exhausts its server-side poll", async () => {
    await session.prepare();
    await session.navigate(baseUrl);

    const failure = await session.locator("#never").click({timeoutMs: 40, intervalMs: 5})
      .catch((error: unknown) => error);

    expectTimedOutAction(failure, {locator: `locator("#never")`, operation: "click"});
    expect(failure.trajectory.length).toBeGreaterThan(1);
    expect(failure.domOutline).toContain("Biloba parity");
  });

  it("can try an action exactly once through the immediate alias", async () => {
    await session.prepare();
    await session.navigate(baseUrl);

    const failure = await session.locator("#never").click({immediate: true})
      .catch((error: unknown) => error);

    expect(failure).toBeInstanceOf(BilobaError);
    const error = failure as BilobaError;
    expect(error.code).toBe("TIMEOUT");
    expect(error.trajectory).toHaveLength(1);
  });

  it("runs independent worker daemons concurrently against the shared Chrome", async () => {
    const secondBrowser = await connect({daemonExecutable: daemonExecutable!, chromeWsUrl: sharedBrowser.wsURL});
    const secondSession = await secondBrowser.openSession();
    try {
      await Promise.all([session.prepare(), secondSession.prepare()]);
      await Promise.all([session.navigate(baseUrl), secondSession.navigate(baseUrl)]);
      const [firstDialogs, secondDialogs] = await Promise.all([
        session.handleDialogs("prompt", {accept: true, promptText: "first-worker"}),
        secondSession.handleDialogs("prompt", {accept: true, promptText: "second-worker"}),
      ]);
      const [firstValue, secondValue] = await Promise.all([
        session.evaluate<string>(`window.prompt("worker")`),
        secondSession.evaluate<string>(`window.prompt("worker")`),
      ]);
      expect([firstValue, secondValue]).toEqual(["first-worker", "second-worker"]);
      expect(await session.dialogs()).toHaveLength(1);
      expect(await secondSession.dialogs()).toHaveLength(1);

      await session.evaluate(`{ const a = document.createElement("a"); a.href = "/download"; a.download = "eventful.bin"; a.click(); }`);
      await session.expectDownload({filename: "eventful.bin", state: "complete"}, {timeoutMs: 2_000});
      expect(await secondSession.downloads()).toEqual([]);

      await session.prepare();
      expect(await secondSession.evaluate<string>(`window.prompt("still isolated")`)).toBe("second-worker");
      expect(await secondSession.dialogs()).toHaveLength(2);
      await secondDialogs.remove();
      await firstDialogs.remove().catch(() => undefined);
    } finally {
      await secondBrowser.close();
    }
  });
});

function pngSize(png: Uint8Array): {width: number; height: number} {
  const view = new DataView(png.buffer, png.byteOffset, png.byteLength);
  return {width: view.getUint32(16), height: view.getUint32(20)};
}
