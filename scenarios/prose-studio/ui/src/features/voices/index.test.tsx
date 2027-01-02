import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import { setLocale } from "../../i18n";
import en from "../../i18n/locales/en.json";
import { studioApi } from "../../api/studio";
import { VoiceManager } from "./index";

const w = en.workspace;
const click = (name: string) =>
  fireEvent.click(screen.getByRole("button", { name }));
const input = (name: string, value: string) =>
  fireEvent.change(screen.getByLabelText(name), { target: { value } });
describe("Writing voices", () => {
  beforeEach(async () => {
    await setLocale("en");
    vi.spyOn(studioApi, "voices").mockResolvedValue([
      { key: "brief", version: 2 },
    ]);
  });
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });
  it("loads no samples until selected and saves the next version", async () => {
    const load = vi.spyOn(studioApi, "voice").mockResolvedValue({
      key: "brief",
      version: 2,
      exemplars: ["An older paragraph."],
    });
    const save = vi
      .spyOn(studioApi, "saveVoice")
      .mockResolvedValue({ key: "brief", version: 3 });
    renderWithProviders(<VoiceManager />);
    await screen.findByText(/brief · 2/);
    input(w.selectedVoice, "brief");
    expect(load).not.toHaveBeenCalled();
    click(w.inspectVoice);
    await screen.findByLabelText(w.voiceSample + " 1");
    input(w.voiceRules, "Lead with the decision.\nUse first person.");
    click(w.addSample);
    input(w.voiceSample + " 2", "Another paragraph.");
    click(w.saveVoice);
    await screen.findByText(/brief · 3/, { selector: "option" });
    expect(save).toHaveBeenCalledWith(
      expect.objectContaining({
        key: "brief",
        version: 3,
        directives: ["Lead with the decision.", "Use first person."],
        exemplars: ["An older paragraph.", "Another paragraph."],
      }),
    );
  });
  it("keeps existing styles intact and does not submit empty samples", async () => {
    const save = vi.spyOn(studioApi, "saveVoice");
    renderWithProviders(<VoiceManager />);
    await screen.findByText(/brief · 2/);
    click(w.newVoice);
    input(w.voiceKey, "brief");
    click(w.saveVoice);
    expect(screen.getByRole("alert")).toHaveTextContent(w.voiceConflict);
    input(w.voiceKey, "new");
    click(w.saveVoice);
    await waitFor(() =>
      expect(screen.getByRole("alert")).toHaveTextContent(w.voiceRequired),
    );
    expect(save).not.toHaveBeenCalled();
  });
});
