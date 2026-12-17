import { describe, expect, it, vi } from "vitest";
import { packetReader } from "./frames";

function packet(avc = false, length = 3, width = 800, height = 450) {
  const offset = avc ? 21 : 12;
  const bytes = new Uint8Array(offset + 3);
  const view = new DataView(bytes.buffer);
  view.setUint32(0, length);
  if (avc) {
    view.setUint8(4, 1);
    view.setBigUint64(5, 183721n);
  }
  view.setUint32(offset - 8, width);
  view.setUint32(offset - 4, height);
  bytes.set([1, 2, 3], offset);
  return bytes;
}

describe("display packet reader", () => {
  it.each([false, true])("decodes every split in a frame with AVC %s", (avc) => {
    const bytes = packet(avc);
    for (let at = 0; at <= bytes.length; at++) {
      const receive = vi.fn();
      const read = packetReader(avc, receive);
      read(bytes.slice(0, at));
      read(bytes.slice(at));
      expect(receive).toHaveBeenCalledOnce();
      expect(receive).toHaveBeenCalledWith({
        size: { width: 800, height: 450 },
        key: avc,
        timestamp: avc ? 183721 : 0,
        body: new Uint8Array([1, 2, 3]),
      });
    }
  });
  it("consumes several frames and a heartbeat without fabricating a frame", () => {
    const receive = vi.fn();
    packetReader(false, receive)(new Uint8Array([...packet(), ...new Uint8Array(12), ...packet()]));
    expect(receive).toHaveBeenCalledTimes(3);
    expect(receive.mock.calls[1]).toEqual([]);
  });
  it("rejects oversized records, unsafe timestamps or impossible geometry before decoding", () => {
    const unsafe = packet(true);
    new DataView(unsafe.buffer).setBigUint64(5, BigInt(Number.MAX_SAFE_INTEGER) + 1n);
    expect(() => packetReader(true, vi.fn())(unsafe)).toThrow();
    for (const bytes of [
      packet(false, 8 * 1024 * 1024 + 1),
      packet(false, 3, 0),
      packet(false, 3, 15000, 15000),
    ]) {
      expect(() => packetReader(false, vi.fn())(bytes)).toThrow();
    }
  });
});
