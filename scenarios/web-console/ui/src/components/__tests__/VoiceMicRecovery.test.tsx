import { renderWithProviders as render } from "../../test-utils";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { screen, fireEvent } from "@testing-library/react";
import VoiceMicButton from "../VoiceMicButton";
import type { VoiceRejection } from "../../audio-integration";
import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";

function retryable(overrides: Partial<Extract<VoiceRejection, { kind: "retryable" }>> = {}): VoiceRejection {
  const base: Extract<VoiceRejection, { kind: "retryable" }> = {
    kind: "retryable",
    cause: "speaker-rejected",
    id: "rej-1",
    blob: new Blob([new Uint8Array(100)], { type: "audio/webm" }),
    mimeType: "audio/webm",
    durationMs: 5_500,
    score: 0.42,
    threshold: 0.85,
    createdAt: Date.now(),
    status: "idle",
  };
  return { ...base, ...overrides };
}

function explanatory(): VoiceRejection {
  return {
    kind: "explanatory",
    id: "rej-2",
    reason: "This provider does not retain audio; please record again to retry.",
    score: 0.3,
    threshold: 0.85,
    createdAt: Date.now(),
  };
}

function renderRejection(
  rejection: VoiceRejection,
  handlers: { onRetry?: () => void; onDismiss?: () => void } = {},
) {
  const rendered = render(
    <VoiceMicButton supported isPreparing={false} isRecording={false} isTranscribing={false}
      error={null} onStart={vi.fn()} onStop={vi.fn()} testId="mic"
      recovery={{
        rejection, notice: null, staleMic: false,
        onRetry: handlers.onRetry ?? vi.fn(),
        onDismissRejection: handlers.onDismiss ?? vi.fn(),
        onCancel: vi.fn(), onRelease: vi.fn(), onDismissNotice: vi.fn(),
      }} />,
  );
  fireEvent.click(screen.getByTestId("mic"));
  return rendered;
}

const retry = () => screen.getByRole("button", { name: /voiceRejection\.(transcribeAnyway|retry|transcribing)|^Retry$/ });
const dismiss = () => screen.getByRole("button", { name: "banners.dismiss" });

describe("microphone rejection recovery", () => {
  it("shows Transcribe-anyway and Dismiss for retryable rejection", () => {
    renderRejection(retryable());
    expect(retry()).toHaveTextContent(strings.voiceRejection.transcribeAnyway);
    expect(dismiss()).toBeInTheDocument();
  });

  it("displays recovery details in the anchored microphone dialog", () => {
    renderRejection(retryable());
    expect(screen.getByRole("dialog")).toHaveAttribute("data-rcl-popover-content");
  });

  it("only shows Dismiss for explanatory rejection", () => {
    renderRejection(explanatory());
    expect(screen.queryByRole("button", { name: strings.voiceRejection.transcribeAnyway })).toBeNull();
    expect(dismiss()).toBeInTheDocument();
  });

  it("calls onRetry when Transcribe-anyway is clicked", () => {
    const onRetry = vi.fn();
    renderRejection(retryable(), { onRetry });
    fireEvent.click(retry());
    expect(onRetry).toHaveBeenCalledTimes(1);
  });

  it("calls onDismiss when Dismiss is clicked", () => {
    const onDismiss = vi.fn();
    renderRejection(retryable(), { onDismiss });
    fireEvent.click(dismiss());
    expect(onDismiss).toHaveBeenCalledTimes(1);
  });

  it("disables retry and dismiss while retrying", () => {
    renderRejection(retryable({ status: "retrying" }));
    expect(retry()).toBeDisabled();
    expect(retry()).toHaveTextContent(strings.voiceRejection.transcribing);
    // Dismissing mid-retry would drop the retained audio the retry is using.
    // The button stays in place and goes disabled, so the banner does not
    // change size while the reader is looking at it.
    expect(dismiss()).toBeDisabled();
  });

  it("shows Retry + error text on failed status", () => {
    renderRejection(retryable({ status: "failed", errorMessage: "Network error" }));
    expect(retry()).toHaveTextContent(strings.voiceRejection.retry);
    expect(screen.getByRole("dialog")).toHaveTextContent("Network error");
    expect(retry()).not.toBeDisabled();
  });

  it("shows the empty-transcript copy and a Retry action for cause=empty-transcript", () => {
    renderRejection(retryable({ cause: "empty-transcript", score: 0, threshold: 0 }));
    expect(screen.getByRole("dialog")).toHaveAccessibleName(strings.voiceRejection.emptyTitle);
    // Empty-transcript turns are framed as "Retry", never "Transcribe anyway".
    expect(retry()).toHaveTextContent(strings.voiceRejection.retry);
    expect(retry()).not.toHaveTextContent(strings.voiceRejection.transcribeAnyway);
    expect(dismiss()).toBeInTheDocument();
  });

  it("renders empty-transcript title/detail in en locale", async () => {
    await i18n.changeLanguage("en");
    renderRejection(retryable({ cause: "empty-transcript", durationMs: 8_200 }));
    expect(screen.getByText(/Couldn't transcribe your speech/)).toBeInTheDocument();
    expect(screen.getByText(/8\.2s kept/)).toBeInTheDocument();
  });

  // Real-translations test: cimode returns the key without interpolation, so
  // this test opts back to `en` to verify the score / threshold / duration
  // values actually thread through the interpolation tokens.
  describe("interpolation (en locale)", () => {
    beforeEach(async () => {
      await i18n.changeLanguage("en");
    });

    it("includes the score, threshold, and duration in the retryable variant", () => {
      renderRejection(retryable({ score: 0.42, threshold: 0.85, durationMs: 5_500 }));
      expect(screen.getByText(/0\.42/)).toBeInTheDocument();
      expect(screen.getByText(/0\.85/)).toBeInTheDocument();
      expect(screen.getByText(/5\.5s retained/)).toBeInTheDocument();
    });
  });
});
