import { cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { Confirmation } from "../asking/confirmationContext";
import { ProviderKeys } from "./ProviderKeys";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const profile = {
  available: true,
  revision: 7,
  status: "idle",
  account: "Invoices",
  origin: "https://keys.test",
};
function mount() {
  const finish = vi.fn();
  renderWithProviders(
    <Confirmation.Provider value={async () => "invented"}>
      <ProviderKeys id="a/b" onFinish={finish} />
    </Confirmation.Provider>,
  );
  return finish;
}

it.each([
  ["Make a look-only key", "read_only", "issued", /Look-only key saved/],
  ["Replace the key", "replace", "replaced", /New key in place/],
] as const)("checks the source revision before %s", async (label, action, status, message) => {
  const fetch = vi
    .fn<typeof globalThis.fetch>()
    .mockResolvedValueOnce(Response.json(profile))
    .mockResolvedValueOnce(Response.json({ ...profile, status, action }));
  vi.stubGlobal("fetch", fetch);
  const finish = mount();
  fireEvent.click(await screen.findByText(label));
  fireEvent.click(screen.getByText("Cancel"));
  expect(fetch).toHaveBeenCalledTimes(1);
  fireEvent.click(screen.getByText(label));
  fireEvent.click(screen.getByText("Start"));
  await screen.findByText(message);
  expect(fetch.mock.calls[1]?.[0]).toContain("/a%2Fb/provider");
  expect(JSON.parse(String(fetch.mock.calls[1]?.[1]?.body))).toEqual({
    revision: 7,
    action,
    passphrase: "invented",
  });
  fireEvent.click(screen.getByText("Back to passwords"));
  expect(finish).toHaveBeenCalledOnce();
});

it("resumes the pending action without reporting an unverified key", async () => {
  vi.stubGlobal(
    "fetch",
    vi
      .fn<typeof globalThis.fetch>()
      .mockResolvedValueOnce(Response.json({ ...profile, status: "pending", action: "replace" }))
      .mockRejectedValueOnce(new Error("offline")),
  );
  mount();
  fireEvent.click(await screen.findByText("Resume"));
  await screen.findByRole("alert");
  expect(screen.queryByText(/New key in place/)).toBeNull();
});
