import { fireEvent, render, screen, waitFor } from "@/test-utils";
import { describe, expect, it, vi } from "vitest";
import ScreenshotPreview from "./ScreenshotPreview";

describe("ScreenshotPreview dynamic geometry", () => {
  it("keeps viewport aspect ratio and selected-element bounds in CSS variables", async () => {
    const { container } = render(
      <ScreenshotPreview
        screenshot="data:image/png;base64,AA=="
        isOpen
        onToggle={vi.fn()}
        pickerActive={false}
        isSelecting={false}
        selectedBoundingBox={{ x: 25, y: 10, width: 50, height: 40 }}
        viewport={{ width: 1280, height: 720 }}
        onPickerClick={vi.fn()}
        canShowAiSuggestions={false}
        onToggleAiPanel={vi.fn()}
      />,
    );

    const preview = container.querySelector<HTMLDivElement>("[style*='--preview-aspect-ratio']");
    expect(preview?.style.getPropertyValue("--preview-aspect-ratio")).toBe("1280 / 720");

    const image = screen.getByAltText("Upstream preview");
    Object.defineProperties(image, {
      naturalWidth: { configurable: true, value: 100 },
      naturalHeight: { configurable: true, value: 100 },
    });
    fireEvent.load(image);

    await waitFor(() => {
      const bounds = container.querySelector<HTMLDivElement>("[style*='--element-left']");
      expect(bounds?.style.getPropertyValue("--element-left")).toBe("25%");
      expect(bounds?.style.getPropertyValue("--element-top")).toBe("10%");
      expect(bounds?.style.getPropertyValue("--element-width")).toBe("50%");
      expect(bounds?.style.getPropertyValue("--element-height")).toBe("40%");
    });
  });
});
