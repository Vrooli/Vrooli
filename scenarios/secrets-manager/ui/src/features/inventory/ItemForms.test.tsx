import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import { CreateItemModal } from "./ItemForms";

afterEach(cleanup);

it.each([
  ["api_credential", "token"],
  ["ssh", "private_key"],
  ["passkey", "credential_id"],
  ["totp", "totp"],
  ["bank", "password"],
  ["main_email", "password"],
])("keeps the %s value in its own field", async (type, field) => {
  const create = vi.fn().mockResolvedValue(undefined);
  renderWithProviders(<CreateItemModal onCreated={create} onImport={vi.fn()} onClose={vi.fn()} />);
  function fill(element: HTMLElement, value: string) {
    fireEvent.change(element, { target: { value } });
  }
  fill(screen.getByLabelText("Name"), "Example");
  fill(screen.getByPlaceholderText("Import into an authenticator later"), "discard me");
  fill(screen.getByLabelText("Item type"), type);
  fill(screen.getByPlaceholderText("Paste or generate a value"), "invented");
  if (type === "ssh") fill(screen.getByLabelText("Server address"), "ssh://example.test:22");
  fireEvent.click(screen.getByText("Save encrypted item"));
  await waitFor(() =>
    expect(create).toHaveBeenCalledWith(
      expect.objectContaining({ type, fields: { notes: "", [field]: "invented" } }),
    ),
  );
});
