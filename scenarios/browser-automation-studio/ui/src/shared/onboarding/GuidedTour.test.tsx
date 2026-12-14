import { fireEvent, render, screen, waitFor } from "@/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { GuidedTour } from "./GuidedTour";

describe("GuidedTour focus and step order", () => {
  beforeEach(() => {
    sessionStorage.clear();
    vi.stubGlobal("navigator", { ...navigator, webdriver: false, userAgent: "jsdom" });
  });

  it("advances the open dialog to the next authored step on ArrowRight", async () => {
    render(
      <GuidedTour
        isOpen
        onClose={vi.fn()}
        steps={[
          { id: "first", title: "First step", description: "First detail", icon: null },
          { id: "second", title: "Second step", description: "Second detail", icon: null },
        ]}
      />,
    );

    expect(screen.getByRole("dialog", { name: "Guided Tour" })).toHaveTextContent("First step");
    fireEvent.keyDown(document, { key: "ArrowRight" });
    await waitFor(() => expect(screen.getByRole("dialog", { name: "Guided Tour" })).toHaveTextContent("Second step"));
  });
});
