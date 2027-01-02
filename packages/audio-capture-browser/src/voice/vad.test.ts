import { describe, expect, it } from "vitest";
import {
  createPassiveVadRefs,
  createVadRefs,
  createVadRefsFromCache,
  loadNoiseFloorCache,
  vadTick,
  VAD_PASSIVE_MIN_SPEECH_THRESHOLD,
} from "./vad";

function calibrate(vad: ReturnType<typeof createVadRefs>, rms: number): void {
  vad.state = "calibrating";
  vad.recordingStart = 0;
  for (let tick = 1; tick <= 8; tick++) {
    vadTick(vad, rms, tick * 66);
  }
}

describe("voice activity thresholds", () => {
  it("detects quiet dictation while retaining noise-relative sensitivity", () => {
    const quietRoom = createVadRefs();
    calibrate(quietRoom, 0.004);

    expect(quietRoom.speechThreshold).toBe(0.02);
    vadTick(quietRoom, 0.025, 600);
    expect(quietRoom.state).toBe("speechDetected");

    const noisierRoom = createVadRefs();
    calibrate(noisierRoom, 0.016);
    expect(noisierRoom.speechThreshold).toBeCloseTo(0.048);
    vadTick(noisierRoom, 0.025, 600);
    expect(noisierRoom.state).toBe("waitingForSpeech");
  });

  it("does not let a brief voice onset inflate the startup noise floor", () => {
    const vad = createVadRefs();
    vad.state = "calibrating";
    vad.recordingStart = 0;
    for (let tick = 1; tick <= 6; tick++) {
      vadTick(vad, 0.004, tick * 66);
    }
    vadTick(vad, 0.08, 462);
    vadTick(vad, 0.08, 528);

    expect(vad.noiseFloor).toBe(0.004);
    expect(vad.speechThreshold).toBe(0.02);
    vadTick(vad, 0.025, 600);
    expect(vad.state).toBe("speechDetected");
  });

  it("keeps passive wake listening at its conservative speech floor", () => {
    const passive = createPassiveVadRefs();
    calibrate(passive, 0.004);

    expect(passive.speechThreshold).toBe(VAD_PASSIVE_MIN_SPEECH_THRESHOLD);
    vadTick(passive, 0.025, 600);
    expect(passive.state).toBe("waitingForSpeech");
  });

  it("applies the new floor policy to cached room calibration", () => {
    const cached = createVadRefsFromCache({
      version: 1,
      noiseFloor: 0.004,
      timestamp: Date.now(),
    });

    expect(cached.speechThreshold).toBe(0.02);
    expect(cached.cachedFloorBaseline).toBe(0.004);
  });

  it("recalibrates a stale cached floor from warmup samples", () => {
    const shifted = createVadRefsFromCache({ version: 1, noiseFloor: 0.004, timestamp: Date.now() });
    shifted.recordingStart = 0;
    for (let tick = 1; tick <= 4; tick++) vadTick(shifted, 0.08, tick * 66);
    expect(shifted.noiseFloor).toBe(0.08);
    expect(shifted.speechThreshold).toBe(0.24);
    expect(shifted.cachedFloorBaseline).toBe(0);
    expect(shifted.state).toBe("waitingForSpeech");

    const transient = createVadRefsFromCache({ version: 1, noiseFloor: 0.004, timestamp: Date.now() });
    transient.recordingStart = 0;
    [0.004, 0.004, 0.004, 0.08].forEach((rms, index) => vadTick(transient, rms, (index + 1) * 66));
    expect(transient.noiseFloor).toBe(0.004);
    expect(transient.cachedFloorBaseline).toBe(0.004);
  });

  it("discards an older cached shape that cannot recover the unclamped floor", () => {
    localStorage.setItem("wc-noise-floor-cache", JSON.stringify({
      silenceThreshold: 0.02,
      speechThreshold: 0.06,
      timestamp: Date.now(),
    }));

    expect(loadNoiseFloorCache()).toBeNull();
  });
});
