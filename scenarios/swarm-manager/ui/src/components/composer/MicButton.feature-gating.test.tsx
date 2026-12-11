import { describe, expect, it, vi } from "vitest";
import { render } from "@testing-library/react";
import { AudioToolsProvider, createAudioToolsClient } from "../../audio-integration/client";
import { MicButton } from "./MicButton";

const capture = vi.hoisted(() => ({ options: undefined as Record<string, unknown> | undefined }));

vi.mock("../../audio-integration", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../audio-integration")>();
  return { ...actual, useVoiceCore: (options: Record<string, unknown>) => {
    capture.options = options;
    return {
      partialTranscript: "", isPreparing: false, isRecording: false, isListening: false,
      isPassive: false, isTranscribing: false, error: "", backend: "whisper", audioLevel: 0,
      voiceActivity: undefined, startRecording: vi.fn(), stopRecording: vi.fn(),
      cancelTranscription: vi.fn(), exitPassiveMode: vi.fn(),
    };
  } };
});

vi.mock("./VoiceMicButton", () => ({ default: () => null }));

describe("MicButton feature-level capability gate", () => {
  async function probe(featureStatus: Record<string, string>, unavailableReason?: string) {
    capture.options = undefined;
    render(
      <AudioToolsProvider client={createAudioToolsClient({ transport: {} as never })} featureStatus={featureStatus} unavailableReason={unavailableReason}>
        <MicButton onTranscript={vi.fn()} />
      </AudioToolsProvider>,
    );
    const captured = capture.options as unknown as Record<string, unknown> | undefined;
    const check = captured?.capabilityCheck as (() => Promise<{ whisperHealthy: boolean; streamingAvailable?: boolean }>) | undefined;
    if (!check) throw new Error("MicButton did not provide a feature capability check");
    return { voiceEnabled: captured?.voiceEnabled, probe: await check() };
  }

  it("keeps voice available when an unrelated optional audio feature is unavailable", async () => {
    await expect(probe({ "voice-input": "available", "voice-streaming": "available", "voice-output": "unavailable" }, "optional_voice_output_unavailable"))
      .resolves.toEqual({ voiceEnabled: true, probe: { whisperHealthy: true, streamingAvailable: true, capabilityReason: undefined } });
  });

  it("keeps native streaming available when the batch route is unavailable", async () => {
    await expect(probe({ "voice-input": "unavailable", "voice-streaming": "available" }))
      .resolves.toEqual({ voiceEnabled: true, probe: { whisperHealthy: true, streamingAvailable: true, capabilityReason: undefined } });
  });

  it("keeps batch capture available when the stream route is unavailable", async () => {
    await expect(probe({ "voice-input": "available", "voice-streaming": "unavailable" }))
      .resolves.toEqual({ voiceEnabled: true, probe: { whisperHealthy: true, streamingAvailable: false, capabilityReason: undefined } });
  });

  it("reports voice-input unavailable independently of scenario endpoint availability", async () => {
    await expect(probe({ "voice-input": "unavailable", "voice-streaming": "unavailable" }))
      .resolves.toEqual({ voiceEnabled: false, probe: { whisperHealthy: false, streamingAvailable: false, capabilityReason: "voice_input_unavailable" } });
  });
});
