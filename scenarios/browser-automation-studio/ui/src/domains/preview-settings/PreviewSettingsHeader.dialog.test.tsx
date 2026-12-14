import { fireEvent, render, screen } from "@/test-utils";
import { vi } from "vitest";
import { PreviewSettingsHeader } from "./PreviewSettingsHeader";

const store = vi.hoisted(() => ({
  deletePreset: vi.fn(),
  loadPreset: vi.fn(),
  preset: { id: "custom-1", name: "Custom preset" },
}));

vi.mock("@stores/settingsStore", () => ({
  BUILT_IN_PRESETS: [],
  useSettingsStore: () => ({
    userPresets: [store.preset],
    activePresetId: null,
    loadPreset: store.loadPreset,
    deletePreset: store.deletePreset,
    getAllPresets: () => [store.preset],
  }),
}));

it("deletes a preset only after confirming in the released alert dialog", () => {
  store.deletePreset.mockClear();
  render(
    <PreviewSettingsHeader
      onClose={vi.fn()}
      onRandomize={vi.fn()}
      onSavePreset={vi.fn()}
    />,
  );

  fireEvent.click(screen.getByRole("button", { name: /Presets/ }));
  fireEvent.click(screen.getByTitle("Delete preset"));
  expect(screen.getByRole("alertdialog", { name: "Delete Preset" })).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Delete" }));
  expect(store.deletePreset).toHaveBeenCalledWith("custom-1");
});
