import { afterEach, it, expect, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import { Duplicates } from "./Duplicates";
const trash = vi.hoisted(() => vi.fn());
const restore = vi.hoisted(() => vi.fn());
vi.mock("../../lib/passwordManagerApi", () => ({ restoreVaultItem: restore, trashVaultItem: trash }));
afterEach(cleanup);
it("keeps at least one copy and permits a restore even after the list refreshes", async () => {
  const copies = ["New", "Old"].map((name) => ({
    id: name,
    name,
    type: "login",
    vault_id: "personal",
    username: "robin",
    uri: "https://example.test",
    tags: [],
    favorite: false,
    trashed: false,
    revision: 1,
    created_at: "",
    updated_at: "2026-12-24",
  }));
  const changed = vi.fn();
  const { rerender } = renderWithProviders(<Duplicates copies={copies} onChanged={changed} />);
  trash.mockRejectedValueOnce(new Error("Try later"));
  fireEvent.click(screen.getByText("Move Old to the bin"));
  expect(await screen.findByRole("alert")).toHaveTextContent("Try later");
  fireEvent.click(screen.getByText("Move Old to the bin"));
  await screen.findByText("Restore Old");
  rerender(<Duplicates copies={copies.slice(0, 1)} onChanged={changed} />);
  expect(screen.getByRole("button", { name: "Move New to the bin" })).toBeDisabled();
  fireEvent.click(screen.getByText("Restore Old"));
  await waitFor(() => expect(changed).toHaveBeenCalledTimes(2));
  expect(restore).toHaveBeenCalledWith("Old");
});
