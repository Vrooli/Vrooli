import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { AudioToolsProvider, createAudioToolsClient } from "../../audio-integration/client";
import { MicButton } from "./MicButton";

const capture = vi.hoisted(() => ({ state: "idle", rejectedAudio: null as Record<string, string> | null, dismiss: vi.fn(), options: undefined as Record<string, unknown> | undefined }));

vi.mock("../../audio-integration", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../audio-integration")>();
  return { ...actual, useVoiceCore: (options: Record<string, unknown>) => {
    capture.options = options;
    return {
      rejectedAudio: capture.rejectedAudio, dismissRejection: capture.dismiss,
      voiceState: capture.state, partialTranscript: "", isPreparing: false, isRecording: false, isListening: false,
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

it("keeps the manual insertion anchor through transcription and clears it on idle", () => {
  const end = vi.fn();
  const client = createAudioToolsClient({ transport: {} as never });
  const button = () => (
    <AudioToolsProvider client={client} featureStatus={{ "voice-input": "available" }}>
      <MicButton onTranscript={vi.fn()} onTurnEnd={end} />
    </AudioToolsProvider>
  );
  capture.state = "recording";
  try {
    const { rerender } = render(button());
    capture.state = "transcribing";
    rerender(button());
    expect(end).not.toHaveBeenCalled();
    capture.state = "idle";
    rerender(button());
    expect(end).toHaveBeenCalledOnce();
  } finally {
    capture.state = "idle";
  }
});

it("warns about interrupted dictation only for speaker exclusions", () => {
  const client = createAudioToolsClient({ transport: {} as never });
  const button = () => (
    <AudioToolsProvider client={client} featureStatus={{ "voice-input": "available" }}>
      <MicButton onTranscript={vi.fn()} />
    </AudioToolsProvider>
  );
  capture.rejectedAudio = { kind: "retryable", cause: "empty-transcript" };
  try {
    const view = render(button());
    expect(screen.queryByRole("alert")).toBeNull();
    for (const kind of ["retryable", "explanatory"]) {
      capture.rejectedAudio = kind === "retryable" ? { kind, cause: "speaker-rejected" } : { kind };
      view.rerender(button());
      expect(screen.getByRole("alert").textContent).toContain("Check your draft");
    }
    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(capture.dismiss).toHaveBeenCalledOnce();
  } finally {
    capture.rejectedAudio = null;
  }
});
