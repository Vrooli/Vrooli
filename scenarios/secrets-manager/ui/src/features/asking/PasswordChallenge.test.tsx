import { act, cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { ConfirmationProvider } from "./Confirmation";
import {
  createVaultItem,
  registerPasswordPrompt,
  setOwnerToken,
  startPersonalVault,
  getSharedItems,
} from "../../lib/passwordManagerApi";

const fetchMock = vi.fn();
const session = (owner_token: string) => Response.json({ status: "unlocked", owner_token });
const deny = (error: string) => Response.json({ error }, { status: 403 });

beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  vi.stubGlobal("fetch", fetchMock);
});

afterEach(() => {
  cleanup();
  setOwnerToken("");
  fetchMock.mockReset();
  vi.unstubAllGlobals();
});

async function open() {
  renderWithProviders(
    <ConfirmationProvider required={false} registerPrompt={registerPasswordPrompt}>
      <span>Vault</span>
    </ConfirmationProvider>,
  );
  fetchMock.mockResolvedValueOnce(session("automatic"));
  await startPersonalVault({ action: "open" });
}

it.each([
  ["password_required", "unlock", "Vault password", "Confirm"],
  ["password_setup_required", "create", "New vault password", "Set password and continue"],
])("confirms %s and retries the original mutation only once", async (error, action, label, submit) => {
  await open();
  fetchMock
    .mockResolvedValueOnce(deny(error))
    .mockResolvedValueOnce(session("confirmed"))
    .mockResolvedValueOnce(Response.json({ id: "new" }));
  const saved = createVaultItem({ name: "Login" });
  fireEvent.change(await screen.findByLabelText(label), { target: { value: "sample password" } });
  await act(async () => {
    fireEvent.click(screen.getByText(submit));
    await saved;
  });
  await expect(saved).resolves.toEqual({ id: "new" });
  const first = fetchMock.mock.calls[1]?.[1];
  const retry = fetchMock.mock.calls[3]?.[1];
  expect(JSON.parse(fetchMock.mock.calls[2]?.[1].body)).toEqual({ action, passphrase: "sample password" });
  expect(retry.body).toEqual(first.body);
  expect(retry.headers.get("Idempotency-Key")).toBe(first.headers.get("Idempotency-Key"));
  expect(retry.headers.get("Authorization")).toBe("Bearer confirmed");
  expect(fetchMock).toHaveBeenCalledTimes(4);
});

it("never retries a cancellation or unrelated refusal", async () => {
  await open();
  fetchMock.mockResolvedValueOnce(deny("password_required")).mockResolvedValueOnce(deny("access_denied"));
  const saved = createVaultItem({ name: "Login" });
  fireEvent.click(await screen.findByText("Cancel"));
  await expect(saved).rejects.toThrow("Cancelled");
  await expect(createVaultItem({ name: "Login" })).rejects.toMatchObject({ status: 403 });
  expect(fetchMock).toHaveBeenCalledTimes(3);
});

it("filters the public list to items available to every agent", async () => {
  const shared = { id: "1", name: "Mail", type: "login", who: "every_agent" };
  fetchMock.mockResolvedValueOnce(Response.json({ items: [shared, { ...shared, who: "only_me" }] }));
  expect(await getSharedItems()).toEqual([shared]);
  expect(fetchMock.mock.calls[0]?.[0]).toMatch(/\/shared\/items$/);
});
