// provider-free-exception: The test uses a provider-free or feature-specific harness to isolate its boundary.
import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { VoiceComposerButton } from "./VoiceComposerButton";

vi.mock("./portalVoice", async importOriginal => {
  const actual = await importOriginal<typeof import("./portalVoice")>();
  return { ...actual, portalVoice: actual.createPortalVoiceServices("") };
});

describe("VoiceComposerButton", () => {
  it("keeps the text composer usable when Audio Tools is not configured", () => { // OPT-02
    render(<VoiceComposerButton onTranscript={vi.fn()} />);
    const button = screen.getByRole("button", { name: "chat.composer.voiceUnavailable" });
    expect(button).toBeDisabled();
  });

});
