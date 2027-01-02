import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { renderWithProviders } from "../test-utils";
import { ModalLoading } from "./ModalLoading";

describe("ModalLoading", () => {
  it("presents a non-dismissible loading status as a modal dialog", () => {
    renderWithProviders(<ModalLoading label="Loading source distributions…" />);

    const dialog = screen.getByRole("dialog", {
      name: "Loading source distributions…",
    });
    expect(dialog).toHaveAttribute("aria-modal", "true");
    expect(screen.getByRole("status")).toHaveTextContent(
      "Loading source distributions…",
    );

    fireEvent.keyDown(document, { key: "Escape" });
    fireEvent.click(screen.getByTestId("overlays.dialog.backdrop"));
    expect(screen.getByRole("dialog", {
      name: "Loading source distributions…",
    })).toBeInTheDocument();
  });
});
