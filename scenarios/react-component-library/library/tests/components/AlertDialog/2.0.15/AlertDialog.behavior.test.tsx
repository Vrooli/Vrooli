import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { AlertDialog } from "../../../../components/AlertDialog/versions/2.0.15/AlertDialog";

it("keeps the decision open until confirmation settles, then restores Escape", async () => {
  let finish!: () => void;
  const onCancel = vi.fn();
  const onConfirm = vi.fn(() => new Promise<void>(resolve => { finish = resolve; }));
  const props = { open: true, title: "Remove entry?", description: "Backups stay intact.", onCancel, onConfirm };
  const { rerender } = render(<AlertDialog {...props} status="error" />);
  const dialog = screen.getByRole("alertdialog");
  expect(dialog.getAttribute("aria-describedby")?.split(" ")).toHaveLength(1);
  fireEvent.click(screen.getByRole("button", { name: "Confirm" }));
  expect(dialog.getAttribute("aria-busy")).toBe("true");
  fireEvent.keyDown(dialog, { key: "Escape" });
  expect(onCancel).not.toHaveBeenCalled();
  finish();
  await waitFor(() => expect(dialog.hasAttribute("aria-busy")).toBe(false));
  rerender(<AlertDialog {...props} status="error" errorMessage="Still in use" />);
  const error = screen.getByRole("alert");
  expect(dialog.getAttribute("aria-describedby")?.split(" ")).toContain(error.id);
  fireEvent.keyDown(dialog, { key: "Escape" });
  expect(onCancel).toHaveBeenCalledTimes(1);
});
