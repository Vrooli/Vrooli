import { afterEach, describe, expect, it, vi } from "vitest";
import { VOICE_CAPTURE_AUDIO_CONSTRAINTS } from "@vrooli/audio-capture-browser";
import { WhisperProvider } from "./WhisperProvider";

describe("WhisperProvider lifecycle", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("settles a zero-byte recording without leaving the microphone in use", async () => {
    const stop = vi.fn();
    vi.stubGlobal("navigator", { mediaDevices: { getUserMedia: async () => ({ getTracks: () => [{ stop }] }) } });
    vi.stubGlobal("MediaRecorder", class {
      static isTypeSupported() { return true; }
      state = "inactive";
      onstop?: () => void;
      start() { this.state = "recording"; }
      stop() { this.state = "inactive"; this.onstop?.(); }
    });
    const provider = new WhisperProvider();
    provider.onResult = vi.fn();
    await provider.start();
    provider.stop();
    expect(stop).toHaveBeenCalledOnce();
    expect(provider.getStream()).toBeNull();
    expect(provider.getLastTurnAudio()).toBeNull();
    expect(provider.onResult).toHaveBeenCalledOnce();
    expect(provider.onResult).toHaveBeenCalledWith("");
  });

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
    vi.stubGlobal("navigator", { mediaDevices: { getUserMedia } });
    const provider = new WhisperProvider();
    provider.onError = onError;

    await provider.start();

    expect(getUserMedia).toHaveBeenCalledWith({ audio: VOICE_CAPTURE_AUDIO_CONSTRAINTS });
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
