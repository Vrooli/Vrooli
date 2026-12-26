import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { ConfirmationProvider } from "../asking/Confirmation";
import { RotationControl } from "./RotationControl";
const rotate = vi.hoisted(() => vi.fn());
vi.mock("../../lib/passwordManagerApi", () => ({ rotatePassword: rotate }));
const item = {
  id: "item",
  vault_id: "personal",
  name: "Mail",
  type: "login",
  revision: 3,
  trashed: false,
  tags: [],
  favorite: false,
  created_at: "",
  updated_at: "",
};
const start = { status: "idle", available: true, revision: 3 };
beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  rotate.mockResolvedValueOnce(start);
});
afterEach(() => {
  cleanup();
  rotate.mockReset();
});

// [REQ:SEC-MAINT-001]
it("requires fresh proof for each step and commits only after independent verification", async () => {
  const done = vi.fn();
  rotate
    .mockResolvedValueOnce({ ...start, status: "needs_code" })
    .mockResolvedValueOnce({ ...start, status: "verified" });
  renderWithProviders(
    <ConfirmationProvider required>
      <RotationControl item={item} onFinish={done} />
    </ConfirmationProvider>,
  );
  fireEvent.click(await screen.findByRole("button", { name: "Start a password change" }));
  expect(rotate).toHaveBeenCalledTimes(1);
  fireEvent.change(screen.getByLabelText("Your passphrase"), { target: { value: "first" } });
  fireEvent.click(screen.getByText("Confirm"));
  fireEvent.change(await screen.findByLabelText("Code from the site"), { target: { value: "123456" } });
  expect(done).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText("Check sign-in"));
  expect(screen.getByLabelText("Your passphrase")).toHaveValue("");
  fireEvent.change(screen.getByLabelText("Your passphrase"), { target: { value: "second" } });
  fireEvent.click(screen.getByText("Confirm"));
  await waitFor(() => expect(done).toHaveBeenCalledOnce());
  expect(rotate).toHaveBeenLastCalledWith("item", {
    action: "verify",
    passphrase: "second",
    code: "123456",
    revision: 3,
  });
});
// [REQ:SEC-MAINT-001]
it("preserves the original after an uncertain submission and allows cancellation", async () => {
  const done = vi.fn();
  rotate
    .mockResolvedValueOnce({ ...start, status: "unconfirmed" })
    .mockRejectedValueOnce(new Error("Site offline"))
    .mockResolvedValueOnce({ ...start, status: "rolled_back" });
  renderWithProviders(<RotationControl item={item} onFinish={done} />);
  fireEvent.click(await screen.findByText("Start a password change"));
  fireEvent.click(await screen.findByText("Check sign-in"));
  expect(await screen.findByRole("alert")).toHaveTextContent("Site offline");
  fireEvent.click(screen.getByText("Cancel change"));
  expect(await screen.findByText("Start a password change")).toBeEnabled();
  expect(done).not.toHaveBeenCalled();
});
