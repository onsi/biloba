import {readFileSync} from "node:fs";
import {PassThrough} from "node:stream";
import {afterEach, beforeEach, describe, expect, it, vi} from "vitest";

import {
  allMatches,
  allOf,
  contains,
  empty,
  endsWith,
  BilobaError,
  Keys,
  not,
  numeric,
  type AssertionResult,
  type Browser,
  xpath,
  relativeXPath,
  xPredicate,
  type Cookie,
} from "../src/index.js";
import {connectWithTransport, decodeBinaryBody, encodeBinaryBody, launchFromWire, warnOnDaemonVersionMismatch} from "../src/internal/client.js";
import type {HandshakeResponse, OpenSessionResponse, OperationResult, Request, VisualResult as WireVisualResult} from "../src/generated/protocol.js";
import {encodeFrame, FrameDecoder} from "../src/internal/framing.js";
import {expectTimedOutAction, expectTimedOutAssertion} from "./support/assertions.js";
import {StdioTransport} from "../src/internal/stdio-transport.js";

// The stub daemon answers with the generated response types, not a free-form object.  A fake that
// can emit shapes the real daemon never emits is a fake that silently drifts: before this was
// typed, every operation here replied without timings/rpcRequestCount/rpcResponseCount, which
// resultToWire (protocol/server.go) always sets and the generated declarations mark required.
// These tests are about the client's translation layer - the wire shape they translate has to be
// one the daemon could actually produce.
type Respond = (result: OperationResult) => void;
type Implementation = (request: Record<string, unknown>, respond: Respond) => void;

// Fills in the fields resultToWire sets on every single response, so a test only has to state the
// part it actually cares about.
function operationResult(overrides: Partial<OperationResult> = {}): OperationResult {
  return {
    matched: true,
    attemptCount: 1,
    timings: {startedUnixMs: 1_700_000_000_000, elapsedMs: 0},
    rpcRequestCount: 1,
    rpcResponseCount: 1,
    ...overrides,
  };
}

describe("Biloba TypeScript client", () => {
  it("rejects malformed launch metadata before exposing a browser", () => {
    for (const launch of [
      {mode: "unknown", executablePath: "/opt/chrome", chromeArgs: [], width: 1024, height: 768, attached: false, autoInstalled: false},
      {mode: "headless", executablePath: "", chromeArgs: [], width: 1024, height: 768, attached: false, autoInstalled: false},
      {mode: "headless", executablePath: "/opt/chrome", chromeArgs: [42], width: 1024, height: 768, attached: false, autoInstalled: false},
      {mode: "headless", executablePath: "/opt/chrome", chromeArgs: [], width: 1.5, height: 768, attached: false, autoInstalled: false},
    ]) expect(() => launchFromWire(launch as never)).toThrow(expect.objectContaining({code: "DRIVER_ERROR"}));
  });
  it("strictly decodes daemon binary bodies at the inclusive sixteen MiB boundary", () => {
    const rawAtLimit = Buffer.alloc(16 * 1024 * 1024);
    const atLimit = rawAtLimit.toString("base64");
    expect(encodeBinaryBody(rawAtLimit)).toBe(atLimit);
    expect(decodeBinaryBody(atLimit)).toHaveLength(16 * 1024 * 1024);
    expect(() => decodeBinaryBody("%%%=")).toThrow(/malformed base64/);
    const rawOverLimit = Buffer.alloc(16 * 1024 * 1024 + 1);
    expect(() => encodeBinaryBody(rawOverLimit)).toThrow(/decoded limit/);
    const overLimit = rawOverLimit.toString("base64");
    expect(() => decodeBinaryBody(overLimit)).toThrow(/decoded limit/);
  });
  let transport: StdioTransport;
  let toClient: PassThrough;
  let browser: Browser | undefined;
  let assertImplementation: Implementation;
  let clickImplementation: Implementation;
  let screenshotImplementation: Implementation;
  let observeCancel: (() => void) | undefined;
  let warningHistory: unknown[];
  let closeSessionError: string | undefined;
  let daemonVersion: string | undefined;
  const requests: Array<{method: string; request: Record<string, unknown>}> = [];
  // The deadline each request carried, in step with requests.
  const deadlines: Array<number | undefined> = [];
  let openedSessions = 0;

  beforeEach(() => {
    requests.length = 0;
    deadlines.length = 0;
    openedSessions = 0;
    assertImplementation = (_request, respond) => {
      respond(operationResult({
        observedJson: JSON.stringify("Saved"),
        attemptCount: 2,
        trajectory: [
          {attempt: 1, elapsedMs: 0, observedJson: JSON.stringify("Saving")},
          {attempt: 2, elapsedMs: 10, observedJson: JSON.stringify("Saved")},
        ],
      }));
    };
    clickImplementation = (_request, respond) => respond(operationResult());
    screenshotImplementation = (_request, respond) => respond(operationResult({screenshot: {pngBase64: Buffer.from([0x89, 0x50, 0x4e, 0x47]).toString("base64"), width: 1, height: 1}}));
    observeCancel = undefined;
    warningHistory = [];
    closeSessionError = undefined;
    daemonVersion = undefined;
    const fromClient = new PassThrough();
    toClient = new PassThrough();
    transport = new StdioTransport(toClient, fromClient);
    const decoder = new FrameDecoder();
    fromClient.pipe(decoder);
    decoder.on("data", (request: Request) => handleRequest(request));
  });

  afterEach(async () => {
    await browser?.close();
    transport.close();
  });

  function handleRequest(envelope: Request): void {
    const request = envelope.params as Record<string, unknown>;
    const method = envelope.method[0]!.toUpperCase() + envelope.method.slice(1);
    requests.push({method, request});
    deadlines.push(envelope.timeoutMs);
    const reply = (result: unknown) => toClient.write(encodeFrame({id: envelope.id, result}));
    const respond: Respond = reply;
    switch (envelope.method) {
      case "handshake": reply({protocolVersion: "2", capabilities: ["assertions", "evaluate", "session.context_diagnostics"], launch: {mode: "headless-shell", executablePath: "/opt/chrome-headless-shell", chromeArgs: [], width: 1024, height: 768, attached: false, autoInstalled: false}, ...(daemonVersion !== undefined && {daemonVersion})} satisfies HandshakeResponse); break;
      case "openSession": reply({sessionId: `session-${++openedSessions}`, contextId: `context-${openedSessions}`, targetId: `target-${openedSessions}`, ownsContext: true} satisfies OpenSessionResponse); break;
      case "newTab": reply({sessionId: `session-${++openedSessions}`, contextId: "context-1", targetId: `target-${openedSessions}`, openerId: "target-1"} satisfies OpenSessionResponse); break;
      case "listTabs": reply({handles: [{sessionId: "session-2", contextId: "context-1", targetId: "target-2", openerId: "target-1"}]}); break;
      case "listFrames": reply({handles: [{sessionId: "frame-1", contextId: "context-1", targetId: "frame-target", frameId: "frame-id", frame: true, url: "https://frame.test/"}]}); break;
      case "waitForTab": reply({sessionId: "session-2", contextId: "context-1", targetId: "target-2", openerId: "target-1"}); break;
      case "waitForFrame": reply({sessionId: "frame-1", contextId: "context-1", targetId: "frame-target", frameId: "frame-id", frame: true, url: "https://frame.test/"}); break;
      case "evaluate": respond(operationResult({observedJson: JSON.stringify({ready: true})})); break;
      case "getCookies": reply({cookies: [{name: "auth", value: "abc", path: "/", session: true}]}); break;
      case "lifecycle": {
        const operation = request.operation as {kind?: string};
        const values: Record<string, unknown> = {
          STORAGE_GET: {found: true, value: 3}, STORAGE_GET_ALL: {count: 3}, STORAGE_LENGTH: 1,
          WAIT_FOR_DEFINED: 42, URL: "https://app.test/ready", TITLE: "Ready", WINDOW_SIZE: {width: 800, height: 600},
          OUTLINE: "<body>Ready</body>", ACCESSIBILITY_OUTLINE: "document\n  button \"Save\"",
          CONSOLE_MESSAGES: [{type: "log", source: "", text: "ready", args: ["ready"], timestamp: "2026-01-01T00:00:00Z"}],
          PAGE_ERRORS: [{message: "Uncaught Error: boom", url: "https://app.test/app.js", line: 4, column: 7, stack: [], timestamp: "2026-01-01T00:00:00Z"}],
          COOKIE_QUERY: {name: "auth", value: "abc", path: "/", session: true},
        };
        respond(operationResult({observedJson: JSON.stringify(values[operation.kind ?? ""])}));
        break;
      }
      case "eventful": {
        const operation = request.operation as {kind?: string; action?: string};
        const values: Record<string, unknown> = {
          REGISTER_DIALOG_HANDLER: {id: "dialog-1"}, DIALOGS: [{type: "alert", message: "hi", defaultPrompt: "", accepted: false, promptText: "", autoHandled: true}], WARNINGS: warningHistory,
          DOWNLOADS: [{id: "download-1", url: "/file", filename: "file.txt", state: "complete", receivedBytes: 3, totalBytes: 3, startedAt: 1}], WAIT_FOR_DOWNLOAD: {id: "download-1", url: "/file", filename: "file.txt", state: "complete", receivedBytes: 3, totalBytes: 3, startedAt: 1}, DOWNLOAD_CONTENT: {bodyBase64: Buffer.from("abc").toString("base64")},
          REQUESTS: [{url: "/api", method: "POST", headers: [], resourceType: "Fetch", status: 404, failure: ""}, {url: "/down", method: "GET", headers: [], resourceType: "Fetch", status: 0, failure: "net::ERR_CONNECTION_REFUSED"}], WAIT_FOR_REQUEST: {url: "/api", method: "POST", headers: [], resourceType: "Fetch"}, RESPONSES: [{url: "/api", status: 201, headers: [], resourceType: "Fetch"}],
          REGISTER_NETWORK_HANDLER: {id: "network-1"}, NETWORK_HANDLER_STATS: {id: "network-1", callsite: "test", count: 1, shadowed: 0, lastError: ""}, NETWORK_SHADOWS: [],
          HOLD_RESPONSE: {id: "hold-2"}, AWAIT_RESPONSE_HOLD: {id: "response-1", url: "/api", status: 200, headers: [], bodyBase64: Buffer.from("held").toString("base64")}, RESPONSE_HOLD_STATS: {count: 1, held: 1, passedThrough: 0, holding: 1, lastError: ""}, NETWORK_STATE: {offline: false, latencyMs: 0, downloadThroughput: 0, uploadThroughput: 0, connectionType: "wifi"},
        };
        if (operation.kind === "START_SCREENCAST") { reply({id: "recording-1"}); break; }
        if (operation.kind === "STOP_SCREENCAST" || operation.kind === "SCREENCAST_FRAMES") {
          // Three frames, one per chunk, the way the daemon splits a recording too big for one response.
          const offset = (request.operation as {offset?: number}).offset ?? 0;
          reply({count: 3, offset, frames: [{dataBase64: Buffer.from([offset]).toString("base64"), timestampMs: 1_000.5 + offset, deviceWidth: 800, deviceHeight: 600, pageScaleFactor: 1, scrollOffsetX: 0, scrollOffsetY: offset, offsetTop: 0}]});
          break;
        }
        reply(values[operation.kind ?? ""] ?? {});
        break;
      }
      case "callbackResult": break;
      case "holdResponse": respond(operationResult({observedJson: JSON.stringify({holdId: "hold-1"})})); break;
      case "awaitResponseHold": respond(operationResult({observedJson: JSON.stringify({url: "/saved", status: 200})})); break;
      case "assert": assertImplementation(request, respond); break;
      case "dom": assertImplementation(request, respond); break;
      case "click": clickImplementation(request, respond); break;
      case "screenshot": screenshotImplementation(request, respond); break;
      case "captureContextDiagnostics": reply({purpose: "on-demand", tabs: [{sessionId: "session-1", targetId: "target-1", title: "Ready", screenshotBase64: Buffer.from([0x89, 0x50, 0x4e, 0x47]).toString("base64"), domOutline: "body", errors: []}]}); break;
      case "subscribeEvents": reply({subscriptionId: "subscription-1"}); break;
      case "unsubscribeEvents": reply({}); break;
      case "cancel": observeCancel?.(); break;
      case "closeSession": closeSessionError === undefined ? reply({}) : toClient.write(encodeFrame({id: envelope.id, error: {code: "INVALID_ARGUMENT", message: closeSessionError}})); break;
      case "prepareSession": warningHistory = []; reply({}); break;
      default: respond(operationResult());
    }
  }

  async function connectClient(options: Parameters<typeof connectWithTransport>[1] = {}): Promise<Browser> {
    return await connectWithTransport(transport, options);
  }

  it("captures page and locator screenshots as typed bytes or daemon paths", async () => {
    browser = await connectClient();
    const session = await browser.openSession();
    expect(await session.captureScreenshot()).toEqual(new Uint8Array([0x89, 0x50, 0x4e, 0x47]));
    screenshotImplementation = (_request, respond) => respond(operationResult({screenshot: {artifactPath: "/tmp/capture-card.png", width: 10, height: 20}}));
    expect(await session.getByTestId("card").captureScreenshot({output: "path", name: "checkout/card", mask: [".clock"]})).toBe("/tmp/capture-card.png");
    expect(requests.filter(({method}) => method === "Screenshot").map(({request}) => request.operation)).toEqual([
      {kind: "CAPTURE", target: {kind: "PAGE"}, output: "BYTES"},
      {kind: "CAPTURE", target: {kind: "ELEMENT", locator: {kind: "TEST_ID", value: "card", match: "EXACT", first: false}}, output: "PATH", name: "checkout/card", masks: [{kind: "CSS", value: ".clock", match: "EXACT", first: false}]},
    ]);
  });

  it("sends allowZeroSize on the locator and the allMatches options as slot lists", async () => {
    browser = await connectClient();
    const session = await browser.openSession();
    assertImplementation = (_request, respond) => respond(operationResult({observedJson: "[]"}));
    await session.boundingBoxes([session.locator("#grip").allowZeroSize(), allMatches(".card", {allowNone: true}), allMatches(".frame", {skipZeroSize: true, allowNone: true}), allMatches(".tab")]);
    const [operation] = requests.filter(({method}) => method === "Dom").map(({request}) => request.operation);
    expect(operation).toMatchObject({
      kind: "BOUNDING_BOXES", locator: {kind: "CSS", value: "#grip", allowZeroSize: true},
      allMatches: [1, 2, 3], allMatchesAllowNone: [1, 2], allMatchesSkipZeroSize: [2],
    });
    expect((operation as {targets: unknown[]}).targets[0]).not.toHaveProperty("allowZeroSize");
  });

  it("sends capture options only when asked, and refuses animated and a locator clip", async () => {
    browser = await connectClient();
    const session = await browser.openSession();
    await session.captureScreenshot({frozen: true, hideCaret: true, clip: {x: 1, y: 2, width: 30, height: 40}});
    await session.locator("#card").captureScreenshot({viewport: true, frozen: false});
    expect(requests.filter(({method}) => method === "Screenshot").map(({request}) => request.operation)).toEqual([
      {kind: "CAPTURE", target: {kind: "PAGE"}, output: "BYTES", frozen: true, hideCaret: true, clip: {x: 1, y: 2, width: 30, height: 40}},
      {kind: "CAPTURE", target: {kind: "ELEMENT", locator: {kind: "CSS", value: "#card", match: "EXACT", first: false}}, output: "BYTES", viewport: true},
    ]);
    await expect(session.captureScreenshot({animated: true} as never)).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("frozen: true")});
    await expect(session.locator("#card").captureScreenshot({clip: {x: 0, y: 0, width: 1, height: 1}} as never)).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("page captures")});
    expect(requests.filter(({method}) => method === "Screenshot")).toHaveLength(2);
  });

  it("returns request outcomes and sends the status and failed filters", async () => {
    browser = await connectClient();
    const session = await browser.openSession();
    const observed = await session.requests({status: 404, failed: false});
    expect(observed.map(({url, status, failure}) => ({url, status, failure}))).toEqual([
      {url: "/api", status: 404, failure: ""},
      {url: "/down", status: 0, failure: "net::ERR_CONNECTION_REFUSED"},
    ]);
    await session.requests({failed: true});
    const sent = requests.filter(({method}) => method === "Eventful").map(({request}) => request.operation);
    expect(sent.at(-2)).toEqual({kind: "REQUESTS", status: {kind: "EQUAL", expectedJson: "404"}});
    expect(sent.at(-1)).toEqual({kind: "REQUESTS", failed: true});
  });

  it("reads, expects, and streams page errors", async () => {
    browser = await connectClient();
    const session = await browser.openSession();
    expect(await session.pageErrors()).toEqual([{message: "Uncaught Error: boom", url: "https://app.test/app.js", line: 4, column: 7, stack: [], timestamp: "2026-01-01T00:00:00Z"}]);
    expect(requests.at(-1)).toMatchObject({method: "Lifecycle", request: {operation: {kind: "PAGE_ERRORS"}}});
    const seen: unknown[] = [];
    const remove = session.onPageError((pageError) => seen.push(pageError));
    await expect.poll(() => requests.some(({method}) => method === "SubscribeEvents")).toBe(true);
    expect(requests.find(({method}) => method === "SubscribeEvents")!.request).toEqual({sessionId: session.id, types: ["pageError"]});
    toClient.write(encodeFrame({event: "pageError", params: {subscriptionId: "subscription-1", sessionId: session.id, generation: 0, sequence: 1, payload: {message: "Uncaught Error: live", url: "", line: 0, column: 0, stack: [], timestamp: ""}}}));
    await expect.poll(() => seen.length).toBe(1);
    expect(seen[0]).toMatchObject({message: "Uncaught Error: live"});
    remove();
  });

  it("returns launch metadata and bounded all-tab diagnostics", async () => {
    browser = await connectClient();
    expect(browser.launch).toEqual({mode: "headless-shell", executablePath: "/opt/chrome-headless-shell", chromeArgs: [], windowSize: {width: 1024, height: 768}, attached: false, autoInstalled: false});
    const session = await browser.openSession();
    const diagnostics = await session.captureDiagnostics({includeScreenshotBytes: true});
    expect(diagnostics.tabs[0]).toMatchObject({sessionId: "session-1", targetId: "target-1", title: "Ready", screenshot: new Uint8Array([0x89, 0x50, 0x4e, 0x47]), domOutline: "body"});
    expect(requests.at(-1)).toEqual({method: "CaptureContextDiagnostics", request: {sessionId: "session-1", purpose: "on-demand", screenshots: true, outlines: true, includeScreenshotBytes: true}});
  });

  describe("daemon/client version mismatch warning", () => {
    // The package's own version, read the same way clientPackageVersion() reads it (a relative
    // package.json), so "matches this package" and "differs from this package" are not hard-coded
    // guesses that would silently stop meaning anything the day the version is bumped.
    const clientVersion = (JSON.parse(readFileSync(new URL("../package.json", import.meta.url), "utf8")) as {version: string}).version;

    it("warns exactly once when the daemon reports a different release version", async () => {
      const warning = vi.spyOn(process, "emitWarning").mockImplementation(() => undefined);
      daemonVersion = "0.0.1";
      browser = await connectClient();
      expect(warning).toHaveBeenCalledTimes(1);
      expect(warning).toHaveBeenCalledWith(
        expect.stringContaining("0.0.1"),
        expect.objectContaining({code: "BILOBA_VERSION_MISMATCH"}),
      );
      warning.mockRestore();
    });

    it("does not warn when the daemon reports the same release version as this package", async () => {
      const warning = vi.spyOn(process, "emitWarning").mockImplementation(() => undefined);
      daemonVersion = clientVersion;
      browser = await connectClient();
      expect(warning).not.toHaveBeenCalled();
      warning.mockRestore();
    });

    it("does not warn when the daemon omits its version (an older bilobad)", async () => {
      const warning = vi.spyOn(process, "emitWarning").mockImplementation(() => undefined);
      daemonVersion = undefined;
      browser = await connectClient();
      expect(warning).not.toHaveBeenCalled();
      warning.mockRestore();
    });
  });

  describe("warnOnDaemonVersionMismatch", () => {
    let warning: ReturnType<typeof vi.spyOn>;
    beforeEach(() => { warning = vi.spyOn(process, "emitWarning").mockImplementation(() => undefined); });
    afterEach(() => { warning.mockRestore(); });

    it("warns on two different plain release versions", () => {
      warnOnDaemonVersionMismatch("1.2.3", "1.2.4");
      expect(warning).toHaveBeenCalledTimes(1);
    });

    it("does not warn on matching versions", () => {
      warnOnDaemonVersionMismatch("1.2.3", "1.2.3");
      expect(warning).not.toHaveBeenCalled();
    });

    it("does not warn when either side is not a plain X.Y.Z version", () => {
      warnOnDaemonVersionMismatch("dev", "1.2.3");
      warnOnDaemonVersionMismatch("1.2.3", "dev");
      warnOnDaemonVersionMismatch("1.2.3-beta.1", "1.2.4");
      warnOnDaemonVersionMismatch("1.2.3", "0.0.0-private");
      expect(warning).not.toHaveBeenCalled();
    });

    it("does not warn when the daemon did not report a version", () => {
      warnOnDaemonVersionMismatch(undefined, "1.2.3");
      expect(warning).not.toHaveBeenCalled();
    });
  });

  it("delivers live console messages and unsubscribes the last listener", async () => {
    browser = await connectClient();
    const session = await browser.openSession();
    const seen: unknown[] = [];
    const remove = session.onConsoleMessage((message) => seen.push(message));
    await expect.poll(() => requests.some(({method}) => method === "SubscribeEvents")).toBe(true);
    toClient.write(encodeFrame({event: "console", params: {subscriptionId: "subscription-1", sessionId: session.id, generation: 1, sequence: 1, payload: {type: "error", text: "boom", args: ["boom"], timestamp: "2026-01-01T00:00:00Z", stack: []}}}));
    await expect.poll(() => seen.length).toBe(1);
    await session.prepare();
    toClient.write(encodeFrame({event: "console", params: {subscriptionId: "subscription-1", sessionId: session.id, generation: 1, sequence: 2, payload: {type: "error", text: "stale", args: [], timestamp: "", stack: []}}}));
    toClient.write(encodeFrame({event: "console", params: {subscriptionId: "subscription-1", sessionId: session.id, generation: 2, sequence: 3, payload: {type: "log", text: "fresh", args: [], timestamp: "", stack: []}}}));
    await expect.poll(() => seen.length).toBe(2);
    expect(seen.at(-1)).toMatchObject({text: "fresh"});
    remove();
    await expect.poll(() => requests.some(({method}) => method === "UnsubscribeEvents")).toBe(true);
    expect(requests.find(({method}) => method === "SubscribeEvents")!.request).toEqual({sessionId: session.id, types: ["console"]});
  });

  it("routes debug loss as a typed event instead of a debug entry cast", async () => {
    const debug: unknown[] = [];
    browser = await connectClient({debugLog: (event) => debug.push(event)});
    await expect.poll(() => requests.some(({method}) => method === "SubscribeEvents")).toBe(true);
    toClient.write(encodeFrame({event: "eventsDropped", params: {subscriptionId: "subscription-1", sequence: 0, payload: {code: "EVENTS_DROPPED", message: "7 live events were dropped", details: {count: 7}}}}));
    await expect.poll(() => debug.length).toBe(1);
    expect(debug).toEqual([{code: "EVENTS_DROPPED", message: "7 live events were dropped", details: {count: 7}}]);
  });

  it("serializes a rapid last-remove and first-readd without duplicate delivery", async () => {
    browser = await connectClient();
    const session = await browser.openSession();
    const first = session.onConsoleMessage(() => undefined);
    await expect.poll(() => requests.filter(({method}) => method === "SubscribeEvents").length).toBe(1);
    first();
    const seen: unknown[] = [];
    const second = session.onConsoleMessage((message) => seen.push(message));
    await expect.poll(() => requests.filter(({method}) => method === "UnsubscribeEvents").length).toBe(1);
    await expect.poll(() => requests.filter(({method}) => method === "SubscribeEvents").length).toBe(2);
    toClient.write(encodeFrame({event: "console", params: {subscriptionId: "subscription-1", sessionId: session.id, generation: 0, sequence: 1, payload: {type: "log", text: "once", args: [], timestamp: "", stack: []}}}));
    await expect.poll(() => seen.length).toBe(1);
    second();
  });

  it("returns visual results and preserves them on timeout errors", async () => {
    browser = await connectClient();
    const session = await browser.openSession();
    const visual: WireVisualResult = {match: true, updated: false, warnings: [], schemes: [{status: "matched", match: true, baselinePath: "/tmp/card.png"}], attemptCount: 1, elapsedMs: 12};
    screenshotImplementation = (_request, respond) => respond(operationResult({visual}));
    await expect(session.expectScreenshot("card", {colorSchemes: ["light", "dark"], pixelTolerance: 0.01})).resolves.toEqual(visual);
    screenshotImplementation = (_request, respond) => respond(operationResult({matched: false, visual: {...visual, match: false, schemes: [{status: "mismatched", match: false, baselinePath: "/tmp/card.png", actualPath: "/tmp/card.actual.png"}]}}));
    await expect(session.expectScreenshot("card")).rejects.toMatchObject({code: "TIMEOUT", visual: {match: false}, artifactPaths: ["/tmp/card.png", "/tmp/card.actual.png"]});
  });

  it("rejects malformed and conflicting screenshot response shapes", async () => {
    browser = await connectClient();
    const session = await browser.openSession();
    screenshotImplementation = (_request, respond) => respond(operationResult({screenshot: {pngBase64: "%%%=", width: 1, height: 1}}));
    await expect(session.captureScreenshot()).rejects.toMatchObject({code: "DRIVER_ERROR"});
    screenshotImplementation = (_request, respond) => respond(operationResult({screenshot: {pngBase64: "iVBORw==", artifactPath: "/tmp/both.png", width: 1, height: 1}}));
    await expect(session.captureScreenshot()).rejects.toThrow(/conflicting output fields/);
    screenshotImplementation = (_request, respond) => respond(operationResult({screenshot: {pngBase64: "iVBORw==", width: 1, height: 1}, visual: {match: true, updated: false, warnings: [], schemes: [], attemptCount: 1, elapsedMs: 1}}));
    await expect(session.captureScreenshot()).rejects.toThrow(/invalid result shape/);
  });

  it("enforces the connect-level screenshot bound before sending and emits capture warnings", async () => {
    const warnings: unknown[] = [];
    browser = await connectClient({maxScreenshotBytes: 4, onScreenshotWarning: (warning) => warnings.push(warning)});
    const session = await browser.openSession();
    await expect(session.captureScreenshot({maxBytes: 5})).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    expect(requests.filter(({method}) => method === "Screenshot")).toHaveLength(0);
    screenshotImplementation = (_request, respond) => respond(operationResult({screenshot: {pngBase64: "iVBORw==", width: 1, height: 1, warnings: ["element was clipped"]}}));
    await expect(session.captureScreenshot()).resolves.toHaveLength(4);
    expect(warnings).toEqual([{sessionId: "session-1", operation: "captureScreenshot", message: "element was clipped"}]);
  });

  it("rejects a mask locator owned by another session before sending", async () => {
    browser = await connectClient();
    const first = await browser.openSession();
    const second = await browser.openSession();
    await expect(first.captureScreenshot({mask: [second.locator(".foreign")]})).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    expect(requests.filter(({method}) => method === "Screenshot")).toHaveLength(0);
  });

  it("rejects a same-style locator owned by another session before sending", async () => {
    browser = await connectClient();
    const first = await browser.openSession();
    const second = await browser.openSession();
    // the same selector in two sessions would silently be read in the first one's document
    for (const other of [second.locator("#twin"), second.locator("#twin").pseudoElement("::before")]) {
      await expect(first.locator("#twin").expectSameComputedStyleAs(other, "color")).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("different session")});
    }
    expect(requests.filter(({method}) => method === "Dom")).toHaveLength(0);
  });

  it("rejects a secondary locator owned by another session before sending", async () => {
    browser = await connectClient();
    const first = await browser.openSession();
    const second = await browser.openSession();
    const foreign = second.locator("#twin");
    const here = first.locator("#here");
    const rejected: Array<[string, () => Promise<unknown>]> = [
      ["expectGeometry", () => here.expectGeometry("above" as never, foreign)],
      ["expectOffsetWithin", () => here.expectOffsetWithin(foreign, {} as never)],
      ["expectRelativeBoxes", () => here.expectRelativeBoxes(foreign, {} as never)],
      ["expectGapBetween", () => here.expectGapBetween(foreign, {} as never)],
      ["expectDocumentOrder", () => here.expectDocumentOrder(foreign, "before" as never)],
      ["offsetWithin", () => here.offsetWithin(foreign)],
      ["relativeBoxes", () => here.relativeBoxes(foreign)],
      ["gapBetween", () => here.gapBetween(foreign)],
      ["documentOrder", () => here.documentOrder(foreign)],
      ["dragTo", () => here.dragTo(foreign)],
      ["scrollIntoView within", () => here.scrollIntoView({within: foreign})],
    ];
    for (const [name, call] of rejected) {
      await expect(call(), name).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("different session")});
    }
    const composed: Array<[string, () => unknown]> = [
      ["and", () => here.and(foreign)],
      ["or", () => here.or(foreign)],
      ["within", () => here.within(foreign)],
      ["notWithin", () => here.notWithin(foreign)],
      ["filter has", () => here.filter({has: foreign})],
      ["filter notHas", () => here.filter({notHas: foreign})],
    ];
    for (const [name, call] of composed) {
      expect(call, name).toThrow(expect.objectContaining({code: "INVALID_ARGUMENT"}));
    }
    expect(requests.filter(({method}) => method === "Dom" || method === "DragTo")).toHaveLength(0);
  });

  it("rejects a tab or frame query whose has locator belongs to another session before sending", async () => {
    browser = await connectClient();
    const first = await browser.openSession();
    const second = await browser.openSession();
    const foreign = second.locator("#twin");
    await expect(first.waitForTab({has: foreign})).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("different session")});
    await expect(first.waitForFrame({has: foreign})).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("different session")});
    await expect(first.findTab({has: foreign})).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("different session")});
    expect(requests.filter(({method}) => method === "waitForTab" || method === "waitForFrame")).toHaveLength(0);
  });

  it("keeps a session usable when close is rejected by active eventful work", async () => {
    browser = await connectClient();
    const session = await browser.openSession();
    closeSessionError = "active download must be cancelled first";

    await expect(session.close()).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    expect(await session.evaluate<{ready: boolean}>("window.appState")).toEqual({ready: true});

    closeSessionError = undefined;
    await session.close();
  });

  it("negotiates the protocol and sends idiomatic session operations over gRPC", async () => {
    browser = await connectClient();
    expect(browser.protocolVersion).toBe("2");
    expect(browser.capabilities).toEqual(new Set(["assertions", "evaluate", "session.context_diagnostics"]));

    const session = await browser.openSession();
    const cookies: Cookie[] = [{name: "auth", value: "abc", domain: "localhost", httpOnly: true}];
    await session.prepare();
    await session.setCookies(cookies);
    await session.navigate("http://localhost/bookings");
    await session.getByRole("button", {name: "Save", exact: true}).first().click();
    await session.getByTestId("name").setValue("Ada");
    expect(await session.evaluate<{ready: boolean}>("window.appState")).toEqual({ready: true});
    expect(await session.evaluateAsync<{ready: boolean}>("Promise.resolve(window.appState)")).toEqual({ready: true});
    await session.setWindowSize(375, 812);
    await session.getByTestId("upload").setUploadFiles(["/tmp/avatar.txt"]);
    await session.getByTestId("card").dragTo(session.getByTestId("column"));
    await session.expectRequest(contains("/saved"), {method: "POST"});
    const hold = await session.holdResponse(endsWith("/saved"));
    await hold.await();
    await hold.release();
    await session.close();

    expect(requests).toMatchObject([
      {method: "Handshake", request: {protocolVersion: "2"}},
      {method: "OpenSession"},
      {method: "PrepareSession", request: {sessionId: "session-1"}},
      {method: "SetCookies", request: {sessionId: "session-1", cookies}},
      {method: "Navigate", request: {sessionId: "session-1", url: "http://localhost/bookings"}},
      {
        method: "Click",
        request: {
          sessionId: "session-1",
          locator: {
            kind: "ROLE",
            role: "button",
            name: "Save",
            match: "EXACT",
            first: true,
          },
        },
      },
      {
        method: "SetValue",
        request: {
          sessionId: "session-1",
          locator: {kind: "TEST_ID", value: "name", match: "EXACT", first: false},
          valueJson: JSON.stringify("Ada"),
        },
      },
      {
        method: "Evaluate",
        request: {sessionId: "session-1", expression: "window.appState", argumentsJson: "[]", invoke: false},
      },
      {
        method: "Evaluate",
        request: {
          sessionId: "session-1",
          expression: "Promise.resolve(window.appState)",
          argumentsJson: "[]",
          invoke: false,
          awaitPromise: true,
        },
      },
      {method: "SetWindowSize", request: {sessionId: "session-1", width: 375, height: 812}},
      {
        method: "SetUpload",
        request: {
          sessionId: "session-1",
          locator: {kind: "TEST_ID", value: "upload", match: "EXACT", first: false},
          paths: ["/tmp/avatar.txt"],
        },
      },
      {
        method: "DragTo",
        request: {
          sessionId: "session-1",
          source: {kind: "TEST_ID", value: "card", match: "EXACT", first: false},
          target: {kind: "TEST_ID", value: "column", match: "EXACT", first: false},
        },
      },
      {
        method: "Assert",
        request: {
          sessionId: "session-1",
          assertion: {
            kind: "REQUEST",
            method: "POST",
            expectation: {kind: "CONTAINS", expectedJson: `"/saved"`},
          },
        },
      },
      {method: "Eventful", request: {sessionId: "session-1", operation: {kind: "HOLD_RESPONSE", url: {kind: "SUFFIX", expectedJson: `"/saved"`}}}},
      {method: "Eventful", request: {sessionId: "session-1", operation: {kind: "AWAIT_RESPONSE_HOLD", id: "hold-2"}}},
      {method: "Eventful", request: {sessionId: "session-1", operation: {kind: "RELEASE_RESPONSE_HOLD", id: "hold-2"}}},
      {method: "CloseSession", request: {sessionId: "session-1"}},
    ]);
  });

  it("exposes typed eventful session controls", async () => {
    browser = await connectClient();
    const session = await browser.openSession();
    expect(typeof (session as unknown as {dialogs?: unknown}).dialogs).toBe("function");
    expect((await session.dialogs())[0]?.message).toBe("hi");
    const handler = await session.handleDialogs("confirm", {message: contains("leave"), accept: true});
    await handler.remove();
    const download = await session.expectDownload({content: new Uint8Array([0xff, 0x00])}, {timeoutMs: 50});
    expect(new TextDecoder().decode(await download.content({maxBytes: 20}))).toBe("abc");
    await download.cancel();
    expect((await session.waitForRequest({url: contains("/api")}, {timeoutMs: 50})).method).toBe("POST");
    const route = await session.modifyResponse(contains("/api"), {status: 202, body: new TextEncoder().encode("changed")});
    expect((await route.stats()).count).toBe(1);
    await route.remove();
    const hold = await session.holdResponse(contains("/api"), {limit: 2, maxBodyBytes: 1024});
    const held = await hold.await();
    expect(new TextDecoder().decode(held.body)).toBe("held");
    await hold.releaseResponse(held.id);
    await hold.releaseNext();
    expect((await hold.stats()).holding).toBe(1);
    await hold.release();
    await session.setNetworkState({offline: false, connectionType: "wifi"});
    expect((await session.networkState()).connectionType).toBe("wifi");
    await session.setCacheEnabled(false);

    expect(requests.filter(({method}) => method === "Eventful").map(({request}) => (request.operation as {kind: string}).kind)).toContain("REGISTER_NETWORK_HANDLER");
  });

  it("round trips response callbacks over typed event frames", async () => {
    browser = await connectClient();
    const session = await browser.openSession();
    const handler = await session.routeResponse(contains("/api"), async (response) => ({status: response.status + 1, body: response.body}));
    const registration = requests.find(({method, request}) => method === "Eventful" && (request.operation as {action?: string}).action === "callback");
    const callbackId = (registration?.request.operation as {callbackId?: string}).callbackId;
    expect(callbackId).toBeTruthy();
    toClient.write(encodeFrame({event: "responseIntercepted", invocationId: "invocation-1", callbackId, payload: {url: "/api", status: 200, headers: [], bodyBase64: Buffer.from("ok").toString("base64")}}));
    await expect.poll(() => requests.find(({method}) => method === "CallbackResult")?.request).toMatchObject({invocationId: "invocation-1", result: {status: 201, bodyBase64: Buffer.from("ok").toString("base64")}});
    await handler.remove();
    expect(transport.registeredCallbackCount()).toBe(0);
  });

  it("unregisters response callbacks on prepare before a late invocation can run", async () => {
    browser = await connectClient();
    const session = await browser.openSession();
    let invoked = 0;
    await session.routeResponse(contains("/late"), () => { invoked++; return {status: 204}; });
    const registration = requests.find(({method, request}) => method === "Eventful" && (request.operation as {action?: string}).action === "callback");
    const callbackId = (registration?.request.operation as {callbackId?: string}).callbackId;
    expect(transport.registeredCallbackCount()).toBe(1);
    await session.prepare();
    expect(transport.registeredCallbackCount()).toBe(0);
    toClient.write(encodeFrame({event: "responseIntercepted", invocationId: "late-1", callbackId, payload: {url: "/late", status: 200, headers: [], bodyBase64: ""}}));
    await expect.poll(() => requests.find(({method, request}) => method === "CallbackResult" && request.invocationId === "late-1")?.request.error).toContain("no longer registered");
    expect(invoked).toBe(0);
  });

  it("drains autonomous warnings at the next client boundary and resets the cursor on prepare", async () => {
    const observed: unknown[] = [];
    browser = await connectWithTransport(transport, {warningSink: (warning) => observed.push(warning)});
    const session = await browser.openSession();
    warningHistory = [{code: "dialog_auto_handled", message: "first", dialog: {type: "alert", message: "first", defaultPrompt: "", accepted: false, promptText: "", autoHandled: true}}];
    await session.url();
    expect(observed).toHaveLength(1);
    await session.prepare();
    warningHistory = [{code: "dialog_auto_handled", message: "after prepare", dialog: {type: "alert", message: "after prepare", defaultPrompt: "", accepted: false, promptText: "", autoHandled: true}}];
    await session.url();
    expect(observed).toHaveLength(2);
  });

  it("returns typed lifecycle snapshots with context identity", async () => {
    browser = await connectClient();
    const session = await browser.openSession();
    expect(session).toMatchObject({contextId: "context-1", targetId: "target-1", ownsContext: true, isFrame: false});
    expect(await session.getCookies()).toEqual([{name: "auth", value: "abc", path: "/", session: true}]);
  });

  it("drives a pointer through POINTER_* DOM operations, polling only moveToElement", async () => {
    browser = await connectClient();
    const session = await browser.openSession();
    const mouse = session.pointer();
    const pen = session.pointer({type: "pen"});
    expect([mouse.type, pen.type]).toEqual(["mouse", "pen"]);
    await pen.moveTo(10, 20);
    await pen.down();
    await pen.moveToElement(session.getByTestId("track"), {position: {x: 0, y: 10}, timeoutMs: 500});
    await pen.up();
    await mouse.moveToElement("#pad", {immediate: true});
    expect(requests.filter(({method}) => method === "Dom").map(({request}) => [request.operation, request.poll])).toEqual([
      [{kind: "POINTER_MOVE", point: {x: 10, y: 20}, pointerId: 2, pointerType: "pen"}, {}],
      [{kind: "POINTER_DOWN", pointerId: 2, pointerType: "pen"}, {}],
      [{kind: "POINTER_MOVE_TO_ELEMENT", locator: {kind: "TEST_ID", value: "track", match: "EXACT", first: false}, pointerId: 2, pointerType: "pen", offset: {x: 0, y: 10}}, {timeoutMs: 500}],
      [{kind: "POINTER_UP", pointerId: 2, pointerType: "pen"}, {}],
      [{kind: "POINTER_MOVE_TO_ELEMENT", locator: {kind: "CSS", value: "#pad", match: "EXACT", first: false}, pointerId: 1, pointerType: "mouse"}, {mode: "IMMEDIATE"}],
    ]);

    expect(() => session.pointer({type: "touch" as never})).toThrow(/pointer type must be "mouse" or "pen"/);
    await expect(mouse.moveTo(1, 2, {timeoutMs: 5} as never)).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    await expect(mouse.moveToElement("#pad", {mode: "consistently"})).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    const other = await browser.openSession();
    await expect(mouse.moveToElement(other.locator("#pad"))).rejects.toMatchObject({code: "INVALID_ARGUMENT", message: expect.stringContaining("different session")});
  });

  it("collects a screencast's frames chunk by chunk, once", async () => {
    browser = await connectClient();
    const session = await browser.openSession();
    const recording = await session.startScreencast({format: "png", maxWidth: 400, everyNthFrame: 2});
    const frames = await recording.stop();
    expect(frames).toEqual([0, 1, 2].map((index) => ({data: new Uint8Array([index]), timestamp: 1_000.5 + index, deviceWidth: 800, deviceHeight: 600, pageScaleFactor: 1, scrollOffsetX: 0, scrollOffsetY: index, offsetTop: 0})));
    expect(await recording.stop()).toBe(frames);
    expect(requests.filter(({method}) => method === "Eventful").map(({request}) => request.operation)).toEqual([
      {kind: "START_SCREENCAST", screencast: {format: "png", maxWidth: 400, everyNthFrame: 2}},
      {kind: "STOP_SCREENCAST", id: "recording-1"},
      {kind: "SCREENCAST_FRAMES", id: "recording-1", offset: 1},
      {kind: "SCREENCAST_FRAMES", id: "recording-1", offset: 2},
    ]);

    await expect(session.startScreencast({format: "webp" as never})).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    await expect(session.startScreencast({quality: 101})).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    await expect(session.startScreencast({maxHeight: -1})).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    await expect(session.startScreencast({timeoutMs: 5} as never)).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
  });

  it("drives the page clock through typed lifecycle operations, giving runFor a deadline past its budget", async () => {
    browser = await connectClient();
    const session = await browser.openSession();
    const t0 = new Date(Date.UTC(2024, 1, 2, 8));
    const clock = await session.installClock(t0);
    await clock.pauseAt(t0.getTime());
    await clock.runFor(1_500);
    await clock.runFor(60_000, {timeoutMs: 30_000});
    await clock.fastForward(3_600_000);
    await clock.setFixedTime(new Date(0));
    await clock.setSystemTime(t0);
    await session.clock().resume();
    const lifecycle = requests.map((entry, index) => ({...entry, deadline: deadlines[index]})).filter(({method}) => method === "Lifecycle");
    expect(lifecycle.map(({request}) => request.operation)).toEqual([
      {kind: "INSTALL_CLOCK", clock: {timeMs: t0.getTime()}},
      {kind: "PAUSE_CLOCK_AT", clock: {timeMs: t0.getTime()}},
      {kind: "RUN_CLOCK_FOR", clock: {durationMs: 1_500, timeoutMs: 10_000}},
      {kind: "RUN_CLOCK_FOR", clock: {durationMs: 60_000, timeoutMs: 30_000}},
      {kind: "FAST_FORWARD_CLOCK", clock: {durationMs: 3_600_000}},
      {kind: "SET_CLOCK_FIXED_TIME", clock: {timeMs: 0}},
      {kind: "SET_CLOCK_SYSTEM_TIME", clock: {timeMs: t0.getTime()}},
      {kind: "RESUME_CLOCK"},
    ]);
    expect(lifecycle[2]!.deadline).toBeGreaterThan(10_000);
    expect(lifecycle[3]!.deadline).toBeGreaterThan(30_000);

    await expect(session.installClock(new Date(Number.NaN))).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    await expect(clock.fastForward(-1)).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    await expect(clock.runFor(Number.POSITIVE_INFINITY)).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    await expect(clock.runFor(10, {timeoutMs: 0})).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    await expect(clock.resume({timeoutMs: 5} as never)).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    await expect(clock.runFor(10, {intervalMs: 5} as never)).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
  });

  it("says the page clock is paused when a poll times out under it", async () => {
    const pausedClock = {locator: `locator("#countdown")`, daemonDetail: "timed out", pausedClockAt: "2024-02-02T08:00:00.000Z"};
    const note = "This tab's page clock is paused at 2024-02-02T08:00:00.000Z; timers and animation frames won't run until you call runFor, fastForward, or resume.";
    assertImplementation = (_request, respond) => respond(operationResult({matched: false, observedJson: JSON.stringify("10"), trajectory: [{attempt: 1, elapsedMs: 0, observedJson: JSON.stringify("10")}], diagnostics: {...pausedClock, expected: "9"}}));
    clickImplementation = (_request, respond) => respond(operationResult({matched: false, attemptCount: 1, trajectory: [{attempt: 1, elapsedMs: 0}], diagnostics: {...pausedClock, expected: "operation to succeed"}}));
    browser = await connectClient();
    const session = await browser.openSession();

    const assertion = await session.locator("#countdown").expectText("9", {timeoutMs: 50}).catch((reason: unknown) => reason);
    expectTimedOutAssertion(assertion, {locator: `locator("#countdown")`, expected: "9"});
    expect(assertion.message).toContain(note);
    const action = await session.locator("#countdown").click({timeoutMs: 50}).catch((reason: unknown) => reason);
    expectTimedOutAction(action, {locator: `locator("#countdown")`, operation: "click"});
    expect(action.message).toContain(note);

    assertImplementation = (_request, respond) => respond(operationResult({matched: false, observedJson: JSON.stringify("10"), trajectory: [{attempt: 1, elapsedMs: 0}], diagnostics: {locator: `locator("#countdown")`, expected: "9"}}));
    const unpaused = await session.locator("#countdown").expectText("9", {timeoutMs: 50}).catch((reason: unknown) => reason);
    expect((unpaused as Error).message).not.toContain("page clock");
  });

  it("serializes live handles, storage, page state, and emulation through typed lifecycle operations", async () => {
    browser = await connectClient();
    const session = await browser.openSession();
    const tabs = await session.spawnedTabs();
    expect(tabs[0]).toMatchObject({contextId: session.contextId, openerId: session.targetId});
    expect((await session.frames())[0]).toMatchObject({isFrame: true, frameId: "frame-id", frameUrl: "https://frame.test/"});
    expect((await session.localStorage().get<number>("count"))).toEqual({found: true, value: 3});
    expect(await session.waitForDefined<number>("window.ready", {timeoutMs: 50})).toBe(42);
    expect(await session.url()).toBe("https://app.test/ready");
    expect(await session.title()).toBe("Ready");
    expect(await session.windowSize()).toEqual({width: 800, height: 600});
    expect(await session.outline()).toContain("Ready");
    expect(await session.accessibilityOutline()).toContain("button");
    expect(await session.consoleMessages()).toHaveLength(1);
    await session.setGeolocation({latitude: 0, longitude: 0});
    await session.setPermissions("https://app.test", {"clipboard-read": "granted", geolocation: "denied"});
    await session.setMedia({colorScheme: "dark", reducedMotion: "reduce"});
    await session.setDeviceMetrics({width: 390, height: 844, mobile: true, touch: true, landscape: true});
    await session.setUserAgent("BilobaPhone/1.0");
    await session.clearUserAgent();

    expect(requests).toEqual(expect.arrayContaining([
      expect.objectContaining({method: "ListTabs", request: expect.objectContaining({spawnedOnly: true})}),
      expect.objectContaining({method: "Lifecycle", request: expect.objectContaining({operation: {kind: "STORAGE_GET", area: "localStorage", key: "count"}})}),
      expect.objectContaining({method: "Lifecycle", request: expect.objectContaining({operation: {kind: "WAIT_FOR_DEFINED", expression: "window.ready"}, poll: {timeoutMs: 50}})}),
      expect.objectContaining({method: "Lifecycle", request: expect.objectContaining({operation: {kind: "SET_GEOLOCATION", geolocation: {latitude: 0, longitude: 0}}})}),
      expect.objectContaining({method: "Lifecycle", request: expect.objectContaining({operation: {kind: "SET_PERMISSIONS", origin: "https://app.test", permissions: {"clipboard-read": "granted", geolocation: "denied"}}})}),
      expect.objectContaining({method: "Lifecycle", request: expect.objectContaining({operation: {kind: "SET_DEVICE_METRICS", device: {width: 390, height: 844, deviceScaleFactor: 1, mobile: true, touch: true, landscape: true}}})}),
      expect.objectContaining({method: "Lifecycle", request: expect.objectContaining({operation: {kind: "SET_USER_AGENT", userAgent: "BilobaPhone/1.0"}})}),
      expect.objectContaining({method: "Lifecycle", request: expect.objectContaining({operation: {kind: "CLEAR_USER_AGENT"}})}),
    ]));
  });

  it("expresses every pilot locator and assertion as one RPC", async () => {
    browser = await connectClient();
    const session = await browser.openSession();

    const results: AssertionResult[] = [
      await session.locator("main").expectVisible(),
      await session.getByText("Saved", {exact: false}).expectText("Saved", {exact: true, timeoutMs: 50}),
      await session.locator("article").expectCount(3),
      await session.getByTestId("save").expectAttribute("aria-busy", "false"),
      await session.locator("input").expectValue("Ada"),
      await session.expectUrl("/bookings", {pathname: true}),
      await session.expectEvaluation("window.ready", true),
    ];

    expect(results.every((result) => result.attemptCount === 2)).toBe(true);
    expect(results.every((result) => result.rpcRequestCount === 1 && result.rpcResponseCount === 1)).toBe(true);
    expect(requests.filter(({method}) => method === "Assert")).toHaveLength(7);
    expect(requests.at(-1)).toMatchObject({
      method: "Assert",
      request: {
        sessionId: "session-1",
        assertion: {
          kind: "EVALUATE",
          expression: "window.ready",
          expectation: {kind: "EQUAL", expectedJson: "true"},
        },
      },
    });
  });

  it("reads and asserts a select's chosen option label as VALUE_LABEL operations", async () => {
    browser = await connectClient();
    const session = await browser.openSession();

    await session.locator("#model").expectSelectedLabel("Sonnet");
    expect(requests.at(-1)).toMatchObject({
      method: "Assert",
      request: {assertion: {kind: "VALUE_LABEL", locator: {kind: "CSS", value: "#model"}, expectation: {kind: "EQUAL", expectedJson: "\"Sonnet\""}}},
    });

    await session.locator("#model").selectedLabel();
    expect(requests.at(-1)).toMatchObject({
      method: "Assert",
      request: {assertion: {kind: "VALUE_LABEL", locator: {kind: "CSS", value: "#model"}, expectation: {kind: "ANYTHING"}}},
    });

    await session.locator("select").currentSelectedLabels().catch(() => undefined);
    expect(requests.at(-1)).toMatchObject({
      method: "Dom",
      request: {operation: {kind: "VALUE_LABELS", locator: {kind: "CSS", value: "select"}}},
    });
  });

  it("sends an empty scrollIntoView container on, so the daemon refuses it, rather than dropping it", async () => {
    browser = await connectClient();
    const session = await browser.openSession();

    await session.locator("#item").scrollIntoView({within: ""});
    expect(requests.at(-1)).toMatchObject({
      method: "Dom",
      request: {operation: {kind: "SCROLL_INTO_VIEW", locator: {kind: "CSS", value: "#item"}, container: {kind: "CSS", value: ""}}},
    });
    await session.locator("#item").scrollIntoView();
    expect(requests.at(-1)?.request.operation).not.toHaveProperty("container");
  });

  it("serializes a typed DOM read as one server-owned operation", async () => {
    browser = await connectClient();
    const session = await browser.openSession();

    const observed = await session.locator("#status").textContent({timeoutMs: 50});
    expect(observed).toBe("Saved");
    expect(requests.at(-1)).toMatchObject({
      method: "Dom",
      request: {
        sessionId: "session-1",
        operation: {kind: "TEXT", textMode: "TEXT_CONTENT", locator: {kind: "CSS", value: "#status"}},
        poll: {timeoutMs: 50},
      },
    });
  });

  it("keeps polling and all-current DOM operation categories distinct", async () => {
    browser = await connectClient();
    const session = await browser.openSession();
    const rows = session.locator(".row");

    await rows.expectEachClass("ready", {timeoutMs: 50});
    await rows.setPropertyAll("dataset.ready", true);
    await rows.invokeMethodAll("getAttribute", ["data-ready"]);

    expect(requests.filter(({method}) => method === "Dom").map(({request}) => request)).toMatchObject([
      {operation: {kind: "CLASSES_FOR_EACH", every: true}, poll: {timeoutMs: 50}},
      {operation: {kind: "SET_PROPERTY", all: true}, poll: {mode: "IMMEDIATE"}},
      {operation: {kind: "INVOKE_METHOD_FOR_EACH"}, poll: {mode: "IMMEDIATE"}},
    ]);
    await expect(rows.clickAll({timeoutMs: 10} as never)).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    await expect(rows.setProperty("dataset.ready", true, {all: true} as never)).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    await expect(session.sendKeys("x", {timeoutMs: 10} as never)).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    await expect(session.getCookies({intervalMs: 10} as never)).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    await expect(session.navigate("http://localhost", {intervalMs: 10} as never)).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
    await expect(session.holdResponse("/held", {timeoutMs: 10} as never)).rejects.toMatchObject({code: "INVALID_ARGUMENT"});
  });

  it("serializes composed locators as a typed tree", async () => {
    browser = await connectClient();
    const session = await browser.openSession();

    await session.locator(".row")
      .filter({hasText: "Ada"})
      .within(session.getByTestId("results"))
      .nth(1)
      .click();
    await session.getByTestId("sent").or(session.getByTestId("delivered")).last().expectVisible();

    expect(requests.at(-2)).toMatchObject({
      method: "Click",
      request: {
        locator: {
          kind: "CSS",
          value: ".row",
          filters: [{kind: "CONTAINS_TEXT", value: "Ada", match: "CONTAINS"}],
          within: {kind: "TEST_ID", value: "results"},
          nth: 1,
          nthSet: true,
        },
      },
    });
    expect(requests.at(-1)).toMatchObject({
      method: "Assert",
      request: {
        assertion: {
          locator: {
            kind: "OR",
            operands: [
              {kind: "TEST_ID", value: "sent"},
              {kind: "TEST_ID", value: "delivered"},
            ],
            nth: -1,
            nthSet: true,
          },
        },
      },
    });
  });

  it("serializes every semantic locator and role refinement", async () => {
    browser = await connectClient();
    const session = await browser.openSession();

    await session.getByLabel("Email", {exact: true}).expectExists();
    await session.getByPlaceholder("Search", {exact: false}).expectExists();
    await session.getByAltText("Portrait", {exact: true}).expectExists();
    await session.getByTitle("Open settings", {exact: false}).expectExists();
    await session.getByRole("heading").level(2).expectExists();
    await session.getByRole("checkbox").checked().disabled().expectExists();

    expect(requests.filter(({method}) => method === "Assert").slice(-6)).toMatchObject([
      {request: {assertion: {locator: {kind: "LABEL", value: "Email", match: "EXACT"}}}},
      {request: {assertion: {locator: {kind: "PLACEHOLDER", value: "Search", match: "CONTAINS"}}}},
      {request: {assertion: {locator: {kind: "ALT_TEXT", value: "Portrait", match: "EXACT"}}}},
      {request: {assertion: {locator: {kind: "TITLE", value: "Open settings", match: "CONTAINS"}}}},
      {request: {assertion: {locator: {kind: "ROLE", role: "heading", level: 2, levelSet: true}}}},
      {request: {assertion: {locator: {kind: "ROLE", role: "checkbox", states: ["checked", "disabled"]}}}},
    ]);
  });

  it("serializes attribute filters, telling an empty value from none", async () => {
    browser = await connectClient();
    const session = await browser.openSession();

    await session.getByRole("link").filter({
      hasAttribute: "target",
      notHasAttribute: {name: "rel", value: ""},
    }).expectExists();
    await session.getByRole("link").filter({hasAttribute: {name: "target", value: "_blank"}}).expectExists();

    const [presence, empty] = requests.filter(({method}) => method === "Assert").slice(-2);
    expect(presence).toMatchObject({request: {assertion: {locator: {filters: [
      {kind: "HAS_ATTRIBUTE", name: "target"},
      {kind: "HAS_ATTRIBUTE", name: "rel", value: "", valueSet: true, negate: true},
    ]}}}});
    const {filters} = (presence!.request as {assertion: {locator: {filters: object[]}}}).assertion.locator;
    expect(filters[0]).not.toHaveProperty("valueSet");
    expect(empty).toMatchObject({request: {assertion: {locator: {filters: [{kind: "HAS_ATTRIBUTE", name: "target", value: "_blank", valueSet: true}]}}}});
  });

  it("serializes raw and composed XPath locators", async () => {
    browser = await connectClient();
    const session = await browser.openSession();

    await session.xpath(`//button[text()="Save"]`).click();
    await session.locator("article").filter({
      has: session.xpath(xpath("h2").withText("Ada")),
    }).expectVisible();

    expect(requests.at(-2)).toMatchObject({
      method: "Click",
      request: {locator: {kind: "XPATH", value: `//button[text()="Save"]`}},
    });
    expect(requests.at(-1)).toMatchObject({
      method: "Assert",
      request: {
        assertion: {
          locator: {
            kind: "CSS",
            value: "article",
            filters: [{kind: "CONTAINS", selector: {kind: "XPATH", value: `//h2[text()="Ada"]`}}],
          },
        },
      },
    });
  });

  it("builds the XPath DSL without involving the daemon", () => {
    const habitat = xpath("div")
      .withAttr("name", "habitat")
      .not(xPredicate().withClass("hidden"))
      .descendant("li")
      .withTextContains(`Engli"sh`)
      .last();

    expect(habitat.toString()).toBe(
      `//div[@name="habitat"][not(contains(concat(' ',normalize-space(@class),' ')," hidden "))]` +
      `//li[contains(text(), concat("Engli",'"',"sh"))][last()]`,
    );
    expect(xpath().withID("save").toString()).toBe(`//*[@id="save"]`);
    expect(xpath("(//ul)[3]").toString()).toBe("(//ul)[3]");
    expect(relativeXPath("li").withText("Ada").toString()).toBe(`./li[text()="Ada"]`);
    expect(xpath("ul").withChildMatching(relativeXPath("li").withText("Ada")).toString())
      .toBe(`//ul[./li[text()="Ada"]]`);
    expect(xpath("div").or(
      xPredicate().withClass("warning"),
      xPredicate().withClass("error"),
    ).toString()).toContain(" or ");
  });

  it("serializes typed matchers, negation, polling modes, and immediate getters", async () => {
    browser = await connectClient();
    const session = await browser.openSession();
    const status = session.getByTestId("status");

    await status.expectProperty(
      "textContent",
      allOf(contains("ready"), not(empty())),
      {mode: "consistently", timeoutMs: 50},
    );
    await session.locator(".row").expectCount(numeric(">=", 3), {mode: "immediate"});
    await session.getByTestId("missing").expectNotExists();
    expect(await status.text()).toBe("Saved");

    expect(requests.at(-4)).toMatchObject({
      method: "Assert",
      request: {
        assertion: {
          kind: "PROPERTY",
          property: "textContent",
          expectation: {
            kind: "ALL",
            children: [
              {kind: "CONTAINS", expectedJson: `"ready"`},
              {kind: "NOT", children: [{kind: "EMPTY"}]},
            ],
          },
        },
        poll: {mode: "CONSISTENTLY", timeoutMs: 50},
      },
    });
    expect(requests.at(-3)).toMatchObject({
      request: {
        assertion: {kind: "COUNT", expectation: {kind: "NUMBER", operator: ">=", expectedJson: "3"}},
        poll: {mode: "IMMEDIATE"},
      },
    });
    expect(requests.at(-2)).toMatchObject({
      request: {
        assertion: {
          kind: "EXISTS",
          expectation: {kind: "NOT", children: [{kind: "EQUAL", expectedJson: "true"}]},
        },
      },
    });
    // text() polls, like Go's GetInnerText - an element that has not rendered yet is something to
    // wait for, not an answer of null.  count() above is the snapshot bucket and stays IMMEDIATE.
    expect(requests.at(-1)).toMatchObject({
      request: {assertion: {kind: "TEXT", expectation: {kind: "ANYTHING"}}},
    });
    expect((requests.at(-1) as {request: {poll?: {mode?: string}}}).request.poll?.mode).toBeUndefined();
  });

  it("accepts immediate as an action-friendly alias for immediate mode", async () => {
    browser = await connectClient();
    const session = await browser.openSession();

    await session.locator("#save").click({immediate: true});
    await session.getByTestId("name").setValue("Ada", {immediate: true});

    expect(requests.filter(({method}) => method === "Click" || method === "SetValue")).toMatchObject([
      {method: "Click", request: {poll: {mode: "IMMEDIATE"}}},
      {method: "SetValue", request: {poll: {mode: "IMMEDIATE"}}},
    ]);
  });

  it("rejects contradictory immediate action modes before sending a request", async () => {
    browser = await connectClient();
    const session = await browser.openSession();

    const error = await session.locator("#save").click({immediate: true, mode: "consistently"})
      .catch((reason: unknown) => reason);

    expect(error).toMatchObject({code: "INVALID_ARGUMENT"});
    expect(requests.filter(({method}) => method === "Click")).toHaveLength(0);
  });

  it("serializes realistic pointer and keyboard actions", async () => {
    browser = await connectClient();
    const session = await browser.openSession();
    const input = session.getByTestId("name").realistic();

    await input.click();
    await input.setValue("Ada");
    await input.type(` Lovelace${Keys.Enter}`);
    await session.sendKeys(Keys.Escape);

    expect(requests.slice(-4)).toMatchObject([
      {method: "Click", request: {realistic: true}},
      {method: "SetValue", request: {realistic: true, valueJson: `"Ada"`}},
      {method: "Type", request: {realistic: true, keys: " Lovelace\r"}},
      {method: "SendKeys", request: {keys: "\x1b"}},
    ]);
  });

  it("hands out an independent session per openSession call", async () => {
    browser = await connectClient();

    const first = await browser.openSession();
    const second = await browser.openSession();

    expect(first).not.toBe(second);
    expect(first.id).not.toBe(second.id);
    expect(requests.filter(({method}) => method === "OpenSession")).toHaveLength(2);

    await first.close();
    expect(requests.at(-1)).toMatchObject({method: "CloseSession", request: {sessionId: first.id}});

    // Closing one session leaves its sibling usable - a spec that opens two to prove browser-context
    // isolation must not silently be talking to one.
    await second.navigate("http://localhost/other");
    expect(requests.at(-1)).toMatchObject({method: "Navigate", request: {sessionId: second.id}});

    await browser.close();
    browser = undefined;
    expect(requests.filter(({method}) => method === "CloseSession")).toHaveLength(2);
  });

  it("opens a sibling tab and controls its document lifecycle", async () => {
    browser = await connectClient();
    const parent = await browser.openSession();
    const sibling = await parent.newTab();
    await sibling.addInitScript("window.__ready = true");
    await sibling.activate();
    await sibling.close();

    expect(requests).toContainEqual({method: "NewTab", request: {sessionId: "session-1"}});
    expect(requests).toContainEqual({
      method: "AddInitScript",
      request: {sessionId: "session-2", script: "window.__ready = true"},
    });
    expect(requests).toContainEqual({method: "Activate", request: {sessionId: "session-2"}});
  });

  it("says whether an evaluation is a function call rather than leaving the daemon to guess", async () => {
    browser = await connectClient();
    const session = await browser.openSession();

    // No args array at all: read the expression.
    await session.evaluate("window.appState");
    expect(requests.at(-1)).toMatchObject({method: "Evaluate", request: {invoke: false}});

    // An empty args array is still a call - the daemon's pre-invoke inference read this one back as
    // the function's source instead of running it.
    await session.evaluate("() => 41 + 1", []);
    expect(requests.at(-1)).toMatchObject({
      method: "Evaluate",
      request: {expression: "() => 41 + 1", argumentsJson: "[]", invoke: true},
    });

    await session.evaluate("(a) => a + 1", [41]);
    expect(requests.at(-1)).toMatchObject({method: "Evaluate", request: {argumentsJson: "[41]", invoke: true}});
  });

  it("accepts cookie expiry timestamps returned by the SIV sign-in helper", async () => {
    browser = await connectClient();
    const session = await browser.openSession();

    await session.setCookies([{name: "session", value: "abc", expires: 1_800_000_000}]);

    expect(requests.at(-1)).toMatchObject({
      method: "SetCookies",
      request: {
        cookies: [{name: "session", value: "abc", expiresUnix: 1_800_000_000}],
      },
    });
  });

  it("turns a structured assertion mismatch into a BilobaError at the TypeScript callsite", async () => {
    assertImplementation = (_request, respond) => {
      respond(operationResult({
        matched: false,
        observedJson: JSON.stringify("Saving"),
        trajectory: [{attempt: 1, elapsedMs: 0, observedJson: JSON.stringify("Saving"), retryReason: "text mismatch"}],
        diagnostics: {
          locator: "getByText(Saved)",
          expected: "Saved",
          domOutline: "body\n  button Saving",
          screenshotPath: "/tmp/failure.png",
          context: {purpose: "failure", tabs: [{sessionId: "session-1", targetId: "target-1", title: "Checkout", screenshotPath: "/tmp/failure.png", errors: []}]},
          daemonDetail: "timed out after 50ms",
        },
      }));
    };
    browser = await connectClient();
    const session = await browser.openSession();

    const invokeFromTest = () => session.getByText("Saved").expectText("Saved", {timeoutMs: 50});
    const error = await invokeFromTest().catch((reason: unknown) => reason);

    // the contract every timed-out assertion owes, stub or real daemon
    expectTimedOutAssertion(error, {locator: "getByText(Saved)", expected: "Saved"});
    expect(error.message).toContain("last observed: \"Saving\"");
    expect(error.message).toContain("attempts: 1");
    expect(error).toMatchObject({
      code: "TIMEOUT",
      locator: "getByText(Saved)",
      expected: "Saved",
      observed: "Saving",
      domOutline: "body\n  button Saving",
      screenshotPath: "/tmp/failure.png",
      daemonDetail: "timed out after 50ms",
      rpcRequestCount: 1,
      rpcResponseCount: 1,
      diagnostics: {purpose: "failure", tabs: [{targetId: "target-1", title: "Checkout"}]},
    });
    expect((error as Error).stack).toContain("invokeFromTest");
    expect((error as BilobaError).trajectory).toEqual([
      {attempt: 1, elapsedMs: 0, observed: "Saving", retryReason: "text mismatch"},
    ]);
  });

  it("rejects a timed-out action instead of silently accepting a successful RPC envelope", async () => {
    clickImplementation = (_request, respond) => respond(operationResult({
      matched: false,
      attemptCount: 3,
      // The daemon builds this from engine.Poll's attempts, which always records at least one, so
      // a timed-out operation without a trajectory is a shape it cannot produce.  The stub used to
      // claim exactly that; the shared contract in support/assertions.ts caught it.
      trajectory: [
        {attempt: 1, elapsedMs: 0},
        {attempt: 2, elapsedMs: 7},
        {attempt: 3, elapsedMs: 14},
      ],
      diagnostics: {
        locator: `locator("#missing")`,
        expected: "operation to succeed",
        daemonDetail: "poll: context deadline exceeded",
      },
    }));
    browser = await connectClient();
    const session = await browser.openSession();

    const invokeFromTest = () => session.locator("#missing").click({timeoutMs: 20});
    const error = await invokeFromTest().catch((reason: unknown) => reason);

    expectTimedOutAction(error, {locator: `locator("#missing")`, operation: "click"});
    expect(error.stack).toContain("invokeFromTest");
  });

  it("cancels the in-flight assertion when its AbortSignal aborts", async () => {
    let observeStart!: () => void;
    let observeCancellation!: () => void;
    const started = new Promise<void>((resolve) => {
      observeStart = resolve;
    });
    const cancelled = new Promise<void>((resolve) => {
      observeCancellation = resolve;
    });
    assertImplementation = () => {
      observeStart();
    };
    observeCancel = observeCancellation;
    browser = await connectClient();
    const session = await browser.openSession();
    const controller = new AbortController();

    const assertion = session.locator("main").expectVisible({signal: controller.signal});
    await started;
    controller.abort("worker stopped");

    await expect(assertion).rejects.toMatchObject({code: "CANCELLED"});
    await cancelled;
  });

  it("uses the assertion timeout as the request deadline and keeps the test callsite", async () => {
    assertImplementation = () => {};
    browser = await connectClient();
    const session = await browser.openSession();

    const invokeTimedAssertion = () => session.locator("main").expectVisible({timeoutMs: 20});
    const error = await invokeTimedAssertion().catch((reason: unknown) => reason);

    expect(error).toMatchObject({code: "TIMEOUT"});
    expect((error as Error).stack).toContain("invokeTimedAssertion");
  });
});

describe("published entry point", () => {
  it("exposes only the public API, keeping internal seams out of dist/index.js", async () => {
    // tsconfig.build.json's stripInternal deletes an `@internal` export from the .d.ts but not from
    // the emitted JS, so anything exported here ships as an untyped escape hatch.  Internal modules
    // are unreachable through the package's "exports" map, which is where seams belong.
    const api: Record<string, unknown> = await import("../src/index.js");
    expect(Object.keys(api).sort()).toEqual([
      "BilobaError",
      "Keys",
      "allMatches",
      "allOf",
      "anyOf",
      "anything",
      "connect",
      "contains",
      "empty",
      "endsWith",
      "equalTo",
      "matches",
      "not",
      "numeric",
      "optionLabel",
      "relativeXPath",
      "startDaemon",
      "startSharedBrowser",
      "startsWith",
      "xPredicate",
      "xpath",
    ]);
  });
});
