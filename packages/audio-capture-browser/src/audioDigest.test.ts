// @vitest-environment node
import { createHash } from "node:crypto";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { digestAudioBlobInWorker } from "./audioDigest";

class RecordingWorker {
  static latest: RecordingWorker | undefined;
  onmessage: ((event: MessageEvent) => void) | null = null;
  onerror: (() => void) | null = null;
  onmessageerror: (() => void) | null = null;
  postMessage = vi.fn();
  terminate = vi.fn();

  constructor() {
    RecordingWorker.latest = this;
  }
}

describe("recording digest worker client", () => {
  beforeEach(() => {
    RecordingWorker.latest = undefined;
    vi.stubGlobal("Worker", RecordingWorker);
  });
  afterEach(() => vi.unstubAllGlobals());

  it("sends the staged blob and releases the worker and abort listener on success", async () => {
    const file = new Blob(["recording"]);
    const controller = new AbortController();
    const result = digestAudioBlobInWorker(file, controller.signal);
    const worker = RecordingWorker.latest!;
    expect(worker.postMessage).toHaveBeenCalledWith(file);

    const digest = new ArrayBuffer(32);
    worker.onmessage!(new MessageEvent("message", { data: digest }));
    await expect(result).resolves.toBe(digest);
    controller.abort();
    expect(worker.terminate).toHaveBeenCalledTimes(1);
    expect(worker.onmessage).toBeNull();
  });

  it("preserves the abort reason and terminates only the in-flight worker", async () => {
    const file = new Blob(["recording"]);
    const controller = new AbortController();
    const reason = new Error("upload cancelled");
    const result = digestAudioBlobInWorker(file, controller.signal);
    const worker = RecordingWorker.latest!;
    controller.abort(reason);
    await expect(result).rejects.toBe(reason);
    await expect(digestAudioBlobInWorker(file, controller.signal)).rejects.toBe(reason);
    expect(RecordingWorker.latest).toBe(worker);
    expect(worker.terminate).toHaveBeenCalledTimes(1);
    expect(worker.onmessage).toBeNull();
  });

  it.each([
    ["invalid digest", (worker: RecordingWorker) => worker.onmessage!(new MessageEvent("message", { data: new ArrayBuffer(31) }))],
    ["worker error", (worker: RecordingWorker) => worker.onerror!()],
    ["malformed event", (worker: RecordingWorker) => worker.onmessageerror!()],
  ] as const)(
    "terminates and rejects on %s",
    async (_failure, fail) => {
      const result = digestAudioBlobInWorker(new Blob());
      const worker = RecordingWorker.latest!;
      fail(worker);
      await expect(result).rejects.toThrow("SHA-256");
      expect(worker.terminate).toHaveBeenCalledTimes(1);
    },
  );

  it("releases the worker if posting the file fails", async () => {
    const error = new DOMException("could not send recording", "DataCloneError");
    vi.stubGlobal("Worker", class extends RecordingWorker {
      constructor() {
        super();
        this.postMessage.mockImplementation(() => { throw error; });
      }
    });
    await expect(digestAudioBlobInWorker(new Blob())).rejects.toBe(error);
    expect(RecordingWorker.latest?.terminate).toHaveBeenCalledTimes(1);
  });

  it("keeps the exact digest in environments without Workers", async () => {
    vi.stubGlobal("Worker", undefined);
    const digest = await digestAudioBlobInWorker(new Blob(["recording"]));
    expect(Buffer.from(digest).toString("hex")).toBe(createHash("sha256").update("recording").digest("hex"));
  });
});

describe("recording digest worker entry", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("hashes the blob exactly and surfaces read failures", async () => {
    const scope = Object.assign(new EventTarget(), { postMessage: vi.fn() });
    vi.stubGlobal("self", scope);
    await import("./audioDigest.worker");
    scope.dispatchEvent(new MessageEvent("message", { data: new Blob(["recording"]) }));
    await vi.waitFor(() => expect(scope.postMessage).toHaveBeenCalledTimes(1));
    const [digest] = scope.postMessage.mock.calls[0];
    expect(Buffer.from(digest).toString("hex")).toBe(createHash("sha256").update("recording").digest("hex"));

    vi.resetModules();
    await import("./audioDigest.worker");
    const unreadable = new Blob(["recording"]);
    unreadable.slice = () => { throw new Error("file disappeared"); };
    scope.dispatchEvent(new MessageEvent("message", { data: unreadable }));
    await vi.waitFor(() => expect(scope.postMessage).toHaveBeenLastCalledWith(null));
    expect(scope.postMessage).toHaveBeenCalledTimes(2);
  });
});
