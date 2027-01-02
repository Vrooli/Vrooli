import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { QuickCaptureInput } from "./quick-capture-input";

const create = vi.hoisted(() => vi.fn());
vi.mock("../../services/capture-service", () => ({ captureService: { create } }));
vi.mock("../../stores/capture-store", () => ({ useCaptureStore: () => vi.fn() }));
vi.mock("../composer/useComposerImageAttachments", () => ({
  useComposerImageAttachments: () => ({ attachments: [], getFiles: () => [], clearAll: vi.fn() }),
}));
vi.mock("../composer/MicButton", () => ({
  MicButton: ({ onTranscript, onTurnStart }: { onTurnStart: () => void; onTranscript: (text: string) => void }) =>
    <button onClick={() => { onTurnStart(); onTranscript("Last words."); }}>Dictate</button>,
}));

const key = "swarm-capture-draft";
beforeEach(() => {
  localStorage.clear();
  create.mockReset();
});

it("flushes a dictated capture when the panel closes before autosave", () => {
  const view = renderWithProviders(<QuickCaptureInput />);
  fireEvent.click(screen.getByText("Dictate"));
  view.unmount();
  expect(localStorage.getItem(key)).toBe("Last words.");
});

it("preserves the unsent text through pagehide", () => {
  renderWithProviders(<QuickCaptureInput />);
  fireEvent.click(screen.getByText("Dictate"));
  window.dispatchEvent(new Event("pagehide"));
  expect(localStorage.getItem(key)).toBe("Last words.");
});

it("does not erase a newer draft when the old submission settles", async () => {
  let finish!: () => void;
  create.mockImplementation(() => new Promise(resolve => { finish = () => resolve({ capture: {} }); }));
  const view = renderWithProviders(<QuickCaptureInput />);
  fireEvent.click(screen.getByText("Dictate"));
  fireEvent.keyDown(screen.getByRole("textbox"), { key: "Enter", ctrlKey: true });
  await waitFor(() => expect(create).toHaveBeenCalledOnce());
  view.unmount();
  localStorage.setItem(key, "Newer");
  await act(async () => finish());
  expect(localStorage.getItem(key)).toBe("Newer");
});
