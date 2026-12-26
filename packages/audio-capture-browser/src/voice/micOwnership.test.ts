import { afterEach, describe, expect, it, vi } from "vitest";

import { acquireMicStream, releaseMicLease } from "./micOwnership";

function stream(): MediaStream {
  return { getTracks: () => [] } as unknown as MediaStream;
}

describe("acquireMicStream speech processor fallback", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("retries without only the unsupported processor", async () => {
    const getUserMedia = vi.fn()
      .mockRejectedValueOnce(Object.assign(new Error("unsupported"), {
        name: "OverconstrainedError",
        constraint: "noiseSuppression",
      }))
      .mockResolvedValueOnce(stream());
    vi.stubGlobal("navigator", { mediaDevices: { getUserMedia } });

    const lease = await acquireMicStream("voice-stream", {
      audio: { deviceId: { exact: "mic-1" }, echoCancellation: true, noiseSuppression: true, autoGainControl: true },
    });

    expect(getUserMedia).toHaveBeenCalledTimes(2);
    expect(getUserMedia.mock.calls[1][0]).toEqual({
      audio: { deviceId: { exact: "mic-1" }, echoCancellation: true, autoGainControl: true },
    });
    releaseMicLease(lease, "test-reset");
  });

  it("does not retry permission or device failures", async () => {
    const error = Object.assign(new Error("permission denied"), { name: "NotAllowedError" });
    const getUserMedia = vi.fn().mockRejectedValue(error);
    vi.stubGlobal("navigator", { mediaDevices: { getUserMedia } });

    await expect(acquireMicStream("voice-stream", {
      audio: { noiseSuppression: true },
    })).rejects.toBe(error);
    expect(getUserMedia).toHaveBeenCalledTimes(1);
  });
});
