import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, expect, it, vi } from "vitest";
import { PluginRelease } from "./PluginRelease";

const profile = {
  id: "vega-linux",
  name: "Vega",
  scenario: "system-monitor",
  version: 3,
  tiers: [2],
};
const candidate = {
  id: "tool-7",
  source_revision: "a".repeat(40),
  version: "0.9.0",
  digest: "sha256:" + "b".repeat(64),
  checked_at: "2026-01-01T01:00:00Z",
  rehearsed: true,
  conformant: true,
  attested: true,
  source_verified: true,
  reported: true,
};
const data = {
  scenario: profile.scenario,
  profile_version: 3,
  version: candidate.version,
  eligible: true,
  service_client: true,
  profile_configured: true,
  manager_configured: true,
  signing_configured: true,
  provenance_configured: true,
  scanner_configured: true,
  coordinate: "https://registry.example/tools/vega",
  candidate,
  linked: true,
};
const shopLink = "?page=street&shop=dir&profile=vega-linux&app=system-monitor";
const scope = { profile_id: profile.id, git_commit_hash: candidate.source_revision };
const record = {
  ...scope,
  platform: "tool",
  id: "approval-7",
  validation_id: candidate.id,
};
type Options = {
  status?: string;
  differentProfile?: boolean;
  differentRun?: boolean;
  failedReply?: boolean;
  shop?: string;
  digest?: string;
};

function mount(options: Options = {}) {
  const writes: { method: string; payload: unknown }[] = [];
  vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
    const method = url.split("/").pop() || "";
    if (url.includes("/shops?")) {
      if (options.shop === "unavailable")
        return Response.json({ error: "Offline" }, { status: 503 });
      return Response.json({
        shops: [{ id: "dir", state: options.shop ?? "none", digest: options.digest }],
      });
    }
    const payload: unknown = await new Response(init.body).json();
    if (method === "CheckReleaseGate") {
      return Response.json({
        ...scope,
        profile_id: options.differentProfile ? "unrelated" : profile.id,
        ready: options.status === "approved",
        targets: [
          {
            target: { ramp: "scenario-to-plugin", platform: "tool", os: "linux" },
            evidence_run_id: options.differentRun ? "older" : candidate.id,
            evidence_disposition: "DISPOSITION_PASSED",
            approval_status: options.status,
          },
        ],
      });
    }
    if (method === "List")
      return Response.json(options.status ? [{ ...record, status: options.status }] : []);
    writes.push({ method, payload });
    if (method === "Create") options.status = "pending";
    if (
      method === "Decide" &&
      payload &&
      typeof payload === "object" &&
      "decision" in payload
    )
      options.status = String(payload.decision);
    if (options.failedReply)
      return Response.json(
        { code: "unavailable", message: "No confirmation" },
        { status: 503 },
      );
    return Response.json({ ...record, status: options.status });
  });
  renderWithProviders(
    <PluginRelease profile={profile} data={data} shopLink={shopLink} blocked={false} />,
  );
  return writes;
}
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("requests a review for the exact plugin and requires a deliberate hold before accepting the owner decision", async () => {
  const writes = mount();
  fireEvent.click(await screen.findByRole("button", { name: "Request approval" }));
  const approve = await screen.findByRole("button", { name: "Hold to approve" });
  expect(writes).toEqual([
    {
      method: "Create",
      payload: { ...scope, platform: "tool", validation_id: candidate.id },
    },
  ]);
  fireEvent.keyDown(approve, { key: "Enter" });
  fireEvent.keyUp(approve, { key: "Enter" });
  expect(writes).toHaveLength(1);
  fireEvent.keyDown(approve, { key: " " });
  await screen.findByText(/Approved for release/, {}, { timeout: 3500 });
  expect(writes[1]).toMatchObject({
    method: "Decide",
    payload: {
      id: record.id,
      decision: "approved",
      notes: "Agent plugin " + candidate.id + " · " + candidate.digest,
    },
  });
  expect(writes).toHaveLength(2);
  expect(screen.getByRole("link", { name: /AI directories/ })).toHaveAttribute(
    "href",
    shopLink,
  );
  expect(screen.queryByText(/Registry copy confirmed/)).toBeNull();
});

it("reads back a rejection after a lost response without automatically repeating the decision", async () => {
  const writes = mount({ status: "pending", failedReply: true, shop: "waiting" });
  fireEvent.click(await screen.findByRole("button", { name: "Reject revision" }));
  await screen.findByText(/Couldn’t confirm the decision/);
  expect(screen.getByText(/Check the registry copy before/)).toBeVisible();
  fireEvent.click(screen.getByText("Try again"));
  await screen.findByText(/This revision is rejected/);
  await waitFor(() =>
    expect(screen.getByRole("button", { name: "Refresh approval" })).toBeEnabled(),
  );
  expect(writes).toMatchObject([
    {
      method: "Decide",
      payload: { id: record.id, decision: "rejected" },
    },
  ]);
  expect(screen.queryByText("Hold to approve")).toBeNull();
});

it("refuses foreign gate evidence, recovers via a fresh read and never treats another package as listed", async () => {
  const state = {
    differentProfile: true,
    differentRun: true,
    shop: "listed",
    digest: "older",
  };
  const writes = mount(state);
  await screen.findByText("Unconfirmed release decision.");
  state.differentProfile = false;
  fireEvent.click(screen.getByText("Try again"));
  await screen.findByText(/release check does not match/);
  expect(screen.queryByText("Request approval")).toBeNull();
  state.differentRun = false;
  fireEvent.click(screen.getByText("Refresh approval"));
  expect(await screen.findByRole("button", { name: "Request approval" })).toBeEnabled();
  expect(screen.queryByText(/Registry copy confirmed/)).toBeNull();
  expect(writes).toEqual([]);
});

it("retires decision controls only for a registry copy matching this package", async () => {
  const writes = mount({ shop: "listed", digest: candidate.digest.slice(7) });
  await screen.findByText(/Registry copy confirmed/);
  expect(screen.queryByText("Request approval")).toBeNull();
  expect(screen.getByRole("link", { name: /View AI directories/ })).toHaveAttribute(
    "href",
    shopLink,
  );
  expect(writes).toHaveLength(0);
});
