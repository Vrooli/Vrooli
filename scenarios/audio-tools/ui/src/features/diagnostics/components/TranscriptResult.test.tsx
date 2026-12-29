import { create } from "@bufbuild/protobuf";
import { WordTimestampSchema } from "@vrooli/proto-types/audio-tools/v1/stt/stt_pb";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, it, expect, vi } from "vitest";
import { strings } from "../../../consts/strings";
import { renderWithProviders } from "../../../test-utils";
import { TranscriptResult } from "./TranscriptResult";

describe("TranscriptResult", () => {
  it("keeps the full transcript and withholds captions for partial timings", () => {
    const text = "I have more";
    renderWithProviders(<TranscriptResult baseName="meeting" result={{
      text,
      trace: { providerTier: "local", providerId: "whisper", modelId: "small", latencyMs: 15 },
      durationSeconds: 40,
      wordTimingPartial: true,
      wordTimestamps: [
        create(WordTimestampSchema, { word: " have", startSeconds: 34, endSeconds: 34.2 }),
        create(WordTimestampSchema, { word: " more", startSeconds: 34.2, endSeconds: 34.5 }),
      ],
    }} />);

    expect(screen.getByText(text)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: strings.diagnostics.downloadTranscript })).toBeEnabled();
    expect(screen.queryByRole("button", { name: strings.diagnostics.downloadCaptions })).not.toBeInTheDocument();
    expect(screen.getByText(strings.diagnostics.captionTimingPartial)).toBeInTheDocument();
  });

  it("shows when speaker attribution is partial while keeping unknown words clear", () => {
    renderWithProviders(<TranscriptResult baseName="meeting" result={{
      text: "Hello there.",
      trace: { providerTier: "local", providerId: "whisper", modelId: "small", latencyMs: 15 },
      durationSeconds: 1,
      speakerAttributionAvailable: true,
      speakerAttributionPartial: true,
      wordTimestamps: [
        create(WordTimestampSchema, { word: "Hello", startSeconds: 0, endSeconds: .5, speakerId: "speaker_1" }),
        create(WordTimestampSchema, { word: " there.", startSeconds: .5, endSeconds: 1 }),
      ],
      diarizationTurns: [{ speakerId: "speaker_1", startSeconds: 0, endSeconds: .5 }],
    }} />);

    expect(screen.getByText((_, element) => element?.tagName === "P" && element.textContent === "Speaker 1: Hello\nSpeaker unclear: there.")).toBeInTheDocument();
    expect(screen.getByText(strings.diagnostics.recordingJobs.speakerAttributionPartial)).toBeInTheDocument();
  });

  it("shows speaker-labeled transcript lines and overlapping turn timings", () => {
    renderWithProviders(<TranscriptResult baseName="meeting" result={{
      text: "Hello there.",
      trace: { providerTier: "local", providerId: "whisper", modelId: "small", latencyMs: 15 },
      durationSeconds: 1,
      speakerAttributionAvailable: true,
      wordTimestamps: [
        create(WordTimestampSchema, { word: "Hello", startSeconds: 0, endSeconds: .6, speakerId: "speaker_1" }),
        create(WordTimestampSchema, { word: " there.", startSeconds: .4, endSeconds: .9, speakerId: "speaker_2" }),
      ],
      diarizationTurns: [
        { speakerId: "speaker_1", startSeconds: 0, endSeconds: .6 },
        { speakerId: "speaker_2", startSeconds: .4, endSeconds: .9 },
      ],
    }} />);

    expect(screen.getByText((_, element) => element?.tagName === "P" && element.textContent === "Speaker 1: Hello\nSpeaker 2: there.")).toBeInTheDocument();
    expect(screen.getByText(strings.diagnostics.recordingJobs.speakerTurns)).toBeInTheDocument();
    expect(screen.getAllByText(strings.diagnostics.recordingJobs.speakerTurn)).toHaveLength(2);
  });

  it("downloads the transcript and timed captions with distinct MIME types and filenames", async () => {
    const createObjectURL = vi.fn()
      .mockReturnValueOnce("blob:transcript").mockReturnValueOnce("blob:captions");
    const revokeObjectURL = vi.fn();
    vi.stubGlobal("URL", class extends URL {
      static createObjectURL = createObjectURL;
      static revokeObjectURL = revokeObjectURL;
    });
    const activated: string[] = [];
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      activated.push(this.download);
    });
    try {
      const user = userEvent.setup();
      renderWithProviders(<TranscriptResult baseName="recording" result={{
        text: "Hello world.",
        trace: { providerTier: "local", providerId: "whisper", modelId: "small", latencyMs: 15 },
        durationSeconds: 1,
        wordTimestamps: [
          create(WordTimestampSchema, { word: "Hello", startSeconds: 0, endSeconds: .45 }),
          create(WordTimestampSchema, { word: " world.", startSeconds: .45, endSeconds: 1 }),
        ],
      }} />);
      await user.click(screen.getByRole("button", { name: strings.diagnostics.downloadTranscript }));
      await user.click(screen.getByRole("button", { name: strings.diagnostics.downloadCaptions }));
      expect(activated).toEqual(["recording.txt", "recording.vtt"]);
      expect(createObjectURL.mock.calls.map(([blob]) => blob.type)).toEqual(["text/plain;charset=utf-8", "text/vtt;charset=utf-8"]);
      await waitFor(() => expect(revokeObjectURL.mock.calls).toEqual([["blob:transcript"], ["blob:captions"]]));
    } finally {
      click.mockRestore();
      vi.unstubAllGlobals();
    }
  });
});
