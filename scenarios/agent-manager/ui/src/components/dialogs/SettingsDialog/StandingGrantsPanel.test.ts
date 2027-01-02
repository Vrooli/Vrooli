import assert from "node:assert/strict";
import { createElement } from "react";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, test, vi } from "vitest";
import { renderWithProviders } from "../../../test-utils/index.js";
import { queryClient } from "../../../providers/QueryProvider.js";
import { StandingGrantsPanel } from "./StandingGrantsPanel.js";

afterEach(() => {
  vi.unstubAllGlobals();
  queryClient.removeQueries({ queryKey: ["standing-grants"] });
});

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

test("creates a bounded grant with the chosen lifetime and immediately revokes it", async () => {
  let grantState = "approved";
  const grant = {
    id: "grant-1", subject: "prompt-manager", state: "approved", effective_state: "approved",
    operations: ["run.create"], targets: ["agent-manager:*"], max_concurrent_runs: 3,
    approved_at: "2026-12-06T12:00:00Z", effective_expires_at: "2026-12-13T12:00:00Z",
  };
  const fetch = vi.fn(async (url: string, init?: RequestInit) => {
    if (url.endsWith("/standing-grants") && init?.method === "POST") return json({ ...grant });
    if (url.endsWith("/standing-grants/grant-1/revoke") && init?.method === "POST") {
      grantState = "revoked";
      return json({ revoked: true });
    }
    if (url.endsWith("/standing-grants")) {
      return json({ grants: [{ ...grant, state: grantState, effective_state: grantState }], has_more: false });
    }
    throw new Error(`Unexpected request: ${String(init?.method)} ${url}`);
  });
  vi.stubGlobal("fetch", fetch);

  renderWithProviders(createElement(StandingGrantsPanel));
  await screen.findByText("prompt-manager");
  fireEvent.change(screen.getByLabelText("Verified service subject"), { target: { value: "prompt-manager" } });
  fireEvent.change(screen.getByLabelText("Grant lifetime value"), { target: { value: "7" } });
  fireEvent.change(screen.getByLabelText("Grant lifetime unit"), { target: { value: "days" } });
  fireEvent.click(screen.getByRole("button", { name: "Create time-limited grant" }));

  await waitFor(() => assert.ok(fetch.mock.calls.some(([url, init]) => String(url).endsWith("/standing-grants") && init?.method === "POST")));
  const createCall = fetch.mock.calls.find(([url, init]) => String(url).endsWith("/standing-grants") && init?.method === "POST");
  assert.deepEqual(JSON.parse(String(createCall?.[1]?.body)), {
    subject: "prompt-manager", ttl_seconds: 7 * 24 * 60 * 60, max_concurrent_runs: 3,
  });

  fireEvent.click(await screen.findByRole("button", { name: "Revoke" }));
  fireEvent.click(screen.getByRole("button", { name: "Confirm revoke" }));
  await waitFor(() => assert.ok(fetch.mock.calls.some(([url, init]) => String(url).endsWith("/standing-grants/grant-1/revoke") && init?.method === "POST")));
  assert.ok(await screen.findByText("revoked", { selector: "span" }));
});

test("does not offer creation beyond the 30-day grant limit", async () => {
  const fetch = vi.fn(async () => json({ grants: [], has_more: false }));
  vi.stubGlobal("fetch", fetch);
  renderWithProviders(createElement(StandingGrantsPanel));
  await screen.findByText("No standing grants recorded.");
  fireEvent.change(screen.getByLabelText("Verified service subject"), { target: { value: "prompt-manager" } });
  fireEvent.change(screen.getByLabelText("Grant lifetime unit"), { target: { value: "days" } });
  fireEvent.change(screen.getByLabelText("Grant lifetime value"), { target: { value: "31" } });
  assert.equal((screen.getByRole("button", { name: "Create time-limited grant" }) as HTMLButtonElement).disabled, true);
  assert.equal(fetch.mock.calls.some(([, init]) => init?.method === "POST"), false);
});
