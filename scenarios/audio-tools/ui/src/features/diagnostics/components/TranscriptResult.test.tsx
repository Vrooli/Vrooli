import { create } from "@bufbuild/protobuf";
import { WordTimestampSchema } from "@vrooli/proto-types/audio-tools/v1/stt/stt_pb";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, it, expect, vi } from "vitest";
import { strings } from "../../../consts/strings";
import { renderWithProviders } from "../../../test-utils";
import { TranscriptResult } from "./TranscriptResult";

describe("TranscriptResult", () => {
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
