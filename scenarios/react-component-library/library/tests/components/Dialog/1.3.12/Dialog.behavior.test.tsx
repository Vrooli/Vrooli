import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { renderWithProviders } from "../../../../../ui/src/test-utils";
import { Dialog } from "@vrooli/react-component-library/Dialog/1.3.12";

describe("Dialog", () => {
  it("renders its accessible surface and closes from each dismiss control", () => {
    const onClose = vi.fn();
    const { rerender } = renderWithProviders(
      <Dialog open={false} title="Details" closeLabel="Close details" onClose={onClose}>
        Hidden content
      </Dialog>,
    );
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();

    rerender(
      <Dialog
        open
        title="Details"
        description="A description"
        closeLabel="Close details"
        footer={<button type="button">Save</button>}
        className="custom-dialog"
        onClose={onClose}
      >
        Visible content
      </Dialog>,
    );

    const dialog = screen.getByRole("dialog", { name: "Details" });
    expect(dialog).toHaveAccessibleDescription("A description");
    expect(dialog).toHaveTextContent("Visible content");
    expect(dialog).toHaveClass("custom-dialog");
    expect(screen.getByRole("button", { name: "Save" })).toBeInTheDocument();
    const closeButtons = screen.getAllByRole("button", { name: "Close details" });
    expect(closeButtons).toHaveLength(2);

    fireEvent.keyDown(window, { key: "Enter" });
    expect(onClose).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("overlays.dialog.backdrop"));
    expect(onClose).toHaveBeenCalledTimes(1);
    fireEvent.click(closeButtons[0]!);
    fireEvent.keyDown(window, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(3);
    fireEvent.click(closeButtons[1]!);
    expect(onClose).toHaveBeenCalledTimes(4);

    rerender(
      <Dialog open title="Minimal" closeLabel="Close minimal" onClose={onClose}>
        Minimal content
      </Dialog>,
    );
    expect(screen.getByRole("dialog", { name: "Minimal" })).not.toHaveAttribute("aria-describedby");
    expect(document.querySelector("footer")).not.toBeInTheDocument();
  });
});
