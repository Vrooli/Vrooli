import { describe, expect, it } from "vitest";

import { VOICE_CAPTURE_AUDIO_CONSTRAINTS } from "./audioConstraints";

describe("voice capture audio constraints", () => {
  it("requests browser echo cancellation, noise suppression, and gain control", () => {
    expect(VOICE_CAPTURE_AUDIO_CONSTRAINTS).toEqual({
      echoCancellation: true,
      noiseSuppression: true,
      autoGainControl: true,
    });
  });
});
