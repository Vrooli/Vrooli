import { Blob as NodeBlob } from "node:buffer";
import { webcrypto } from "node:crypto";
import { describe, expect, it, vi } from "vitest";
import { installFramePhotoReceiver, sendFramePhotos } from "./frame-transfer.mjs";

class TestChannel extends EventTarget {
  readyState = "open";
  bufferedAmount = 0;
  bufferedAmountLowThreshold = 0;
  peer?: TestChannel;
  send(data: string | ArrayBuffer) {
    const event = new MessageEvent("message", { data });
    this.peer?.dispatchEvent(event);
  }
}

function linkedChannels() {
  const sender = new TestChannel();
  const receiver = new TestChannel();
  sender.peer = receiver;
  receiver.peer = sender;
  return { sender, receiver };
}

function fixtureFile(name = "sample.jpg") {
  const blob = new NodeBlob(["safe fixture photo bytes"], { type: "image/jpeg" });
  return { name, type: blob.type, size: blob.size, arrayBuffer: () => blob.arrayBuffer() };
}

describe("direct frame photo data channel", () => {
  it("sends fixture bytes directly, requires frame approval, and stores only after integrity check", async () => {
    vi.stubGlobal("crypto", webcrypto);
    vi.stubGlobal("Blob", NodeBlob);
    const { sender, receiver } = linkedChannels();
    const accepted: Array<{ name: string; blob: Blob }> = [];
    const receiverStatus = vi.fn();
    const endpoint = installFramePhotoReceiver(receiver, {
      approve: async () => true,
      onPhoto: async (photo) => { accepted.push(photo); },
      onStatus: receiverStatus,
    });

    await sendFramePhotos(sender, [fixtureFile()]);
    expect(accepted).toHaveLength(1);
    expect(accepted[0]?.name).toBe("sample.jpg");
    expect(await accepted[0]?.blob.text()).toBe("safe fixture photo bytes");
    expect(receiverStatus).toHaveBeenLastCalledWith(expect.objectContaining({ state: "accepted", name: "sample.jpg" }));
    endpoint.close();
  });

  it("does not persist a file when the frame owner declines", async () => {
    vi.stubGlobal("crypto", webcrypto);
    vi.stubGlobal("Blob", NodeBlob);
    const { sender, receiver } = linkedChannels();
    const save = vi.fn();
    const endpoint = installFramePhotoReceiver(receiver, { approve: async () => false, onPhoto: save });

    await expect(sendFramePhotos(sender, [fixtureFile()])).rejects.toThrow("photo_transfer_rejected:owner_declined");
    expect(save).not.toHaveBeenCalled();
    endpoint.close();
  });

  it("rejects altered, unsupported, and oversized photo payloads", async () => {
    vi.stubGlobal("crypto", webcrypto);
    vi.stubGlobal("Blob", NodeBlob);
    const { sender, receiver } = linkedChannels();
    const save = vi.fn();
    let resolveRejected!: () => void;
    const rejected = new Promise<void>((resolve) => { resolveRejected = resolve; });
    const status = vi.fn((value: { state?: string }) => { if (value.state === "rejected") resolveRejected(); });
    const endpoint = installFramePhotoReceiver(receiver, { approve: async () => true, onPhoto: save, onStatus: status });

    sender.send(JSON.stringify({ kind: "photo-start", id: "bad", name: "bad.jpg", type: "image/jpeg", size: 4, sha256: "0".repeat(64) }));
    sender.send(new TextEncoder().encode("good").buffer);
    sender.send(JSON.stringify({ kind: "photo-end", id: "bad" }));
    await rejected;
    expect(save).not.toHaveBeenCalled();
    expect(status).toHaveBeenLastCalledWith({ state: "rejected", id: "bad", reason: "integrity_mismatch" });

    await expect(sendFramePhotos(sender, [{ ...fixtureFile(), type: "image/svg+xml" }])).rejects.toThrow("photo_rejected:unsupported_type");
    await expect(sendFramePhotos(sender, [{ ...fixtureFile(), size: 65 * 1024 * 1024 }])).rejects.toThrow("photo_rejected:file_too_large");
    endpoint.close();
  });

  it("expires an incomplete transfer before the frame can write it", () => {
    const { sender, receiver } = linkedChannels();
    let clock = 1_000;
    const save = vi.fn();
    const status = vi.fn();
    const endpoint = installFramePhotoReceiver(receiver, { approve: async () => true, onPhoto: save, onStatus: status, now: () => clock });

    sender.send(JSON.stringify({ kind: "photo-start", id: "expires", name: "sample.jpg", type: "image/jpeg", size: 4, sha256: "0".repeat(64) }));
    clock += 5 * 60_000 + 1;
    sender.send(new TextEncoder().encode("late").buffer);
    expect(save).not.toHaveBeenCalled();
    expect(status).toHaveBeenLastCalledWith({ state: "rejected", id: "expires", reason: "session_expired" });
    endpoint.close();
  });
});
