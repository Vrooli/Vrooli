import { ConfirmationProvider } from "../asking/Confirmation";
import { AccessPage } from "../asking/AccessPage";
import { act, cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { getVaultStatus, setOwnerToken } from "../../lib/passwordManagerApi";
import { Confirmation } from "../asking/confirmationContext";
import { ManagePasskeys, PasskeyUnlock } from "./Passkeys";

class DeviceKey {
  static parseCreationOptionsFromJSON = vi.fn((options: unknown) => options);
  static parseRequestOptionsFromJSON = vi.fn((options: unknown) => options);
  toJSON() {
    return { id: "opaque-device-id", authenticatorAttachment: "platform" };
  }
}
const fetchStub = vi.fn<typeof fetch>();
const create = vi.fn();
const get = vi.fn();
const start = { ceremony_id: "once", publicKey: { challenge: "YQ" } };
const key = { id: "entry", label: "Laptop" };
const confirm = vi.fn();
const signedOut = vi.fn();
const response = (value: unknown, status = 200) =>
  fetchStub.mockResolvedValueOnce(Response.json(value, { status }));
const click = (name: string) => fireEvent.click(screen.getByRole("button", { name }));
function manage() {
  renderWithProviders(
    <Confirmation.Provider value={confirm}>
      <ManagePasskeys onSignedOut={signedOut} />
    </Confirmation.Provider>,
  );
}
beforeEach(() => {
  vi.stubGlobal("isSecureContext", true);
  vi.stubGlobal("PublicKeyCredential", DeviceKey);
  Object.defineProperty(navigator, "credentials", { configurable: true, value: { create, get } });
  vi.stubGlobal("fetch", fetchStub);
  confirm.mockResolvedValue("owner-proof");
  create.mockResolvedValue(new DeviceKey());
  get.mockResolvedValue(new DeviceKey());
  setOwnerToken("memory");
});
afterEach(() => {
  cleanup();
  Reflect.deleteProperty(navigator, "credentials");
  vi.unstubAllGlobals();
  vi.clearAllMocks();
  fetchStub.mockReset();
  setOwnerToken("");
});
// [REQ:SEC-PROOF-001]
it("enrolls with fresh proof, passes native options, then removes a different key without signing out", async () => {
  response({ passkeys: [] });
  response(start);
  response({ status: "ok" });
  response({ passkeys: [key] });
  response({ status: "ok" });
  response({ passkeys: [] });
  manage();
  fireEvent.change(screen.getByLabelText("Passkey name"), { target: { value: " Laptop " } });
  click("Add passkey");
  await screen.findByText("Passkey added.");
  expect(DeviceKey.parseCreationOptionsFromJSON).toHaveBeenCalledWith(start.publicKey);
  expect(fetchStub.mock.calls[1]?.[1]).toMatchObject({
    mode: "same-origin",
    redirect: "error",
    body: JSON.stringify({ label: "Laptop", passphrase: "owner-proof" }),
  });
  expect(fetchStub.mock.calls[2]?.[1]?.body).toBe(
    JSON.stringify({ ceremony_id: "once", credential: new DeviceKey().toJSON() }),
  );
  await screen.findByText("Laptop");
  click("Remove Laptop");
  await screen.findByText("Passkey removed.");
  expect(fetchStub.mock.calls[4]?.[1]?.body).toBe(JSON.stringify({ id: key.id, passphrase: "owner-proof" }));
  expect(confirm).toHaveBeenCalledTimes(2);
  expect(signedOut).not.toHaveBeenCalled();
});
// [REQ:SEC-PROOF-001]
it("clears the bearer and immediately locks the screen on current passkey removal", async () => {
  response({ passkeys: [key] });
  response({ status: "ok", signed_out: true });
  response({ status: "locked" });
  manage();
  await screen.findByText("Laptop");
  click("Remove Laptop");
  await waitFor(() => expect(signedOut).toHaveBeenCalledOnce());
  await getVaultStatus();
  expect(new Headers(fetchStub.mock.calls[2]?.[1]?.headers).has("Authorization")).toBe(false);
});
// [REQ:SEC-PROOF-001]
it("preserves fallback on cancellation, then uses the session issued after assertion", async () => {
  const refreshed = vi.fn();
  get.mockRejectedValueOnce(new DOMException("private error", "NotAllowedError"));
  response(start);
  response(start);
  response({ status: "unlocked", owner_token: "fresh" });
  response({ status: "unlocked" });
  renderWithProviders(<PasskeyUnlock onUnlocked={refreshed} />);
  click("Unlock with passkey");
  await screen.findByText(/canceled/);
  expect(refreshed).not.toHaveBeenCalled();
  expect(fetchStub).toHaveBeenCalledTimes(1);
  click("Unlock with passkey");
  await waitFor(() => expect(refreshed).toHaveBeenCalledOnce());
  expect(DeviceKey.parseRequestOptionsFromJSON).toHaveBeenCalledWith(start.publicKey);
  await getVaultStatus();
  expect(new Headers(fetchStub.mock.calls[3]?.[1]?.headers).get("Authorization")).toBe("Bearer fresh");
});
// [REQ:SEC-PROOF-001]
it("keeps removal available without native support and retries list failures", async () => {
  vi.stubGlobal("isSecureContext", false);
  response({}, 500);
  response({ passkeys: [key] });
  manage();
  await screen.findByRole("alert");
  click("Retry");
  await screen.findByText("Laptop");
  expect(screen.queryByText("Add passkey")).toBeNull();
});
// [REQ:SEC-PROOF-001]
it("does not complete a credential request after leaving the screen", async () => {
  const refreshed = vi.fn();
  response(start);
  let finish: (key: DeviceKey) => void = () => {};
  get.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
  );
  const { unmount } = renderWithProviders(<PasskeyUnlock onUnlocked={refreshed} />);
  click("Unlock with passkey");
  await waitFor(() => expect(get).toHaveBeenCalledOnce());
  unmount();
  finish(new DeviceKey());
  await new Promise((resolve) => setTimeout(resolve, 0));
  expect(fetchStub).toHaveBeenCalledTimes(1);
  expect(refreshed).not.toHaveBeenCalled();
});

const binding = { operation: "approve-access-request:visit:once", request_digest: "exact" };
const posts = () =>
  fetchStub.mock.calls
    .filter(([, init]) => init?.method === "POST")
    .map(([url, init]) => [String(url).split("/api/v1").pop(), init?.body]);
async function review(operation = binding.operation, enrolled = true) {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  fetchStub.mockImplementation(async (url) => {
    const path = String(url).split("/api/v1").pop();
    switch (path) {
      case "/access-requests":
        return Response.json({
          requests: [
            {
              id: "visit",
              request_digest: "exact",
              item_id: "mail",
              status: "pending",
              operation: "use",
              requested_by: "Echo",
            },
          ],
        });
      case "/passkeys":
        return Response.json({ passkeys: enrolled ? [key] : [] });
      case "/passkeys/approval/start":
        return Response.json(start);
      case "/passkeys/approval/finish":
        return Response.json({ operation, assurance_token: "single-use" });
      case "/assurance":
        return Response.json({ assurance_token: "password-proof" });
      default:
        return Response.json({});
    }
  });
  renderWithProviders(
    <ConfirmationProvider required>
      <AccessPage
        onChange={vi.fn()}
        revision={1}
        requestId="visit"
        unlocked
        passkeysAvailable
        addLogin={vi.fn()}
        items={[]}
        onCreate={vi.fn()}
      />
    </ConfirmationProvider>,
    { initialEntries: ["/access"] },
  );
  fireEvent.click(await screen.findByText("One visit"));
  click("Let in");
  await screen.findByRole("dialog", { name: "Let in · Echo · One visit" });
  if (enrolled) await screen.findByRole("button", { name: "Confirm with passkey" });
}
// [REQ:SEC-JOB-001]
it("binds explicit passkey approval to the selected duration, action and exact request", async () => {
  await review();
  expect(get).not.toHaveBeenCalled();
  expect(posts()).toEqual([]);
  click("Confirm with passkey");
  await screen.findByText("You said yes.");
  expect(posts()).toEqual([
    ["/passkeys/approval/start", JSON.stringify(binding)],
    [
      "/passkeys/approval/finish",
      JSON.stringify({ ...binding, ceremony_id: "once", credential: new DeviceKey().toJSON() }),
    ],
    [
      "/access-requests/visit/approve",
      JSON.stringify({ duration: "once", request_digest: "exact", assurance_token: "single-use" }),
    ],
  ]);
});
// [REQ:SEC-JOB-001]
it("does not silently fall back after a canceled assertion and supports explicit passphrase confirmation", async () => {
  get.mockRejectedValueOnce(new DOMException("canceled", "NotAllowedError"));
  await review();
  click("Confirm with passkey");
  await screen.findByText(/canceled or timed out/);
  expect(posts()).toHaveLength(1);
  fireEvent.change(screen.getByLabelText("Your passphrase"), { target: { value: "chosen" } });
  click("Confirm");
  await screen.findByText("You said yes.");
  expect(posts().slice(1)).toEqual([
    ["/assurance", JSON.stringify({ passphrase: "chosen", ...binding })],
    [
      "/access-requests/visit/approve",
      JSON.stringify({ duration: "once", request_digest: "exact", assurance_token: "password-proof" }),
    ],
  ]);
});
// [REQ:SEC-JOB-001]
it("never approves on a different returned operation", async () => {
  await review("approve-access-request:visit:always");
  click("Confirm with passkey");
  await screen.findByText(/Couldn’t confirm/);
  await act(async () => {
    click("Cancel");
  });
  expect(posts()).toHaveLength(2);
});
// [REQ:SEC-JOB-001]
it("offers only a passphrase before enrollment", async () => {
  await review(binding.operation, false);
  expect(screen.queryByText("Confirm with passkey")).toBeNull();
  expect(screen.getByLabelText("Your passphrase")).toBeEnabled();
  await act(async () => {
    click("Cancel");
  });
  expect(posts()).toEqual([]);
});

// [REQ:SEC-JOB-001]
it("drops the pending assertion when the confirmation dialog closes", async () => {
  let finish: (key: DeviceKey) => void = () => {};
  get.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
  );
  await review();
  click("Confirm with passkey");
  await waitFor(() => expect(get).toHaveBeenCalledOnce());
  expect(screen.getByLabelText("Your passphrase")).toBeDisabled();
  await act(async () => {
    click("Cancel");
  });
  await act(async () => {
    finish(new DeviceKey());
  });
  expect(posts()).toHaveLength(1);
  expect(screen.queryByRole("dialog")).toBeNull();
});
