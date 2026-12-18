import { describe, expect, it, vi } from "vitest";
import { WhisperProvider } from "./WhisperProvider";

describe("WhisperProvider lifecycle", () => {
  it("starts empty, exposes no stream, and cleans up retained audio safely", () => {
    const provider = new WhisperProvider();
    expect(provider.getStream()).toBeNull();
    expect(provider.getLastTurnAudio()).toBeNull();
    provider.dropTail();
    provider.stop();
    provider.disposeLastTurn();
    provider.dispose();
    expect(provider.getLastTurnAudio()).toBeNull();
  });

  it("surfaces microphone acquisition failure without creating a recorder", async () => {
    const onError = vi.fn();
    const getUserMedia = vi.fn().mockRejectedValue(new DOMException("private browser detail", "NotAllowedError"));
    Object.defineProperty(navigator, "mediaDevices", {
      value: { getUserMedia },
      configurable: true,
    });
    const provider = new WhisperProvider();
    provider.onError = onError;

    await provider.start();

    expect(getUserMedia).toHaveBeenCalledWith({ audio: true });
    expect(onError).toHaveBeenCalledTimes(1);
    expect(onError).toHaveBeenCalledWith(expect.objectContaining({
      code: "microphone_permission_denied",
      category: "authorization",
      retry: false,
      message: expect.stringContaining("denied"),
    }));
    expect(JSON.stringify(onError.mock.calls[0]?.[0])).not.toContain("private browser detail");
    expect(provider.getStream()).toBeNull();
  });
});
