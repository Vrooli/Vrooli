import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { UndoManagerProvider } from "@vrooli/react-component-library/UndoManager/1";
import { UndoBanner } from "@vrooli/react-component-library/UndoBanner/1.0.11";

const view = (status: "available" | "error", undo = vi.fn()) =>
  render(
    <UndoManagerProvider initialRecords={[{ title: "Archived", detail: "Restorable", status, undo }]}>
      <UndoBanner />
    </UndoManagerProvider>,
  );

describe("UndoBanner semantics", () => {
  it("names nothing on the positioning wrapper; each message is its own live region", () => {
    const { container } = view("available");
    const wrapper = container.querySelector("[data-rcl-undo-viewport]")!;
    expect(wrapper).not.toHaveAttribute("aria-label");
    expect(wrapper).not.toHaveAttribute("role");
    expect(screen.getByRole("status")).toHaveTextContent("Archived");
  });

  it("announces a failed undo assertively and offers retry", () => {
    view("error");
    expect(screen.getByRole("alert")).toHaveAttribute("aria-live", "assertive");
    expect(screen.getByRole("button", { name: "Retry undo" })).toBeTruthy();
  });

  it("runs the undo action from the button", async () => {
    const undo = vi.fn();
    view("available", undo);
    fireEvent.click(screen.getByRole("button", { name: "Undo" }));
    await waitFor(() => expect(undo).toHaveBeenCalledOnce());
    await waitFor(() => expect(document.querySelector("[data-rcl-undo-banner]")).toHaveAttribute("data-status", "success"));
  });
});
