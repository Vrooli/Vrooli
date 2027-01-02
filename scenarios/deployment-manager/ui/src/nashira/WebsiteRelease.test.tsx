import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { Website } from "./Website";
import { request } from "./shops";
import { listCloudDeployments } from "../lib/api";
import { openPreset } from "../api/profiles";
import { landingApp } from "./websiteStatus";
import { historyServer } from "./websiteRelease";

vi.mock("./shops", () => ({ request: vi.fn() }));
vi.mock("../lib/api", () => ({ listCloudDeployments: vi.fn() }));
vi.mock("../api/profiles", () => ({ openPreset: vi.fn() }));
vi.mock("./Agent", () => ({ Agent: () => null }));
vi.mock("./CloudPrepare", () => ({ CloudPrepare: () => null }));
vi.mock("./CloudOwner", () => ({
  OwnerLink: ({ label, path }: { label: string; path: string }) => (
    <a href={path}>{label}</a>
  ),
}));

const observed = "2026-12-28T12:00:00Z";
const server = {
  scenario_id: landingApp,
  environment: "production",
  domain: "vrooli.com",
  deployment_id: "site",
  target_id: "machine:prod",
  status: "deployed",
  last_deployed_at: observed,
};
const preview = {
  ...server,
  domain: "staging.vrooli.com",
  deployment_id: "preview",
  target_id: "machine:stage",
  environment: "staging",
};
const site = {
  domain: server.domain,
  live: true,
  homepage: 200,
  ui: { http: 200, ready: true },
  api: { http: 200, ready: true },
  build: "a".repeat(64),
  local_build: "b".repeat(64),
  checked_at: observed,
  mode: "Testing",
};
const history = {
  bundle_sha256: "c".repeat(64),
  observed_at: observed,
  target_id: server.target_id,
};
function open(view = "site") {
  renderWithProviders(<Website back={vi.fn()} />, {
    route: "/?page=website&view=" + view,
  });
}
beforeEach(() => {
  vi.resetAllMocks();
  localStorage.clear();
  vi.mocked(listCloudDeployments).mockResolvedValue({
    scenario_id: landingApp,
    deployments: [server, preview],
  });
  vi.mocked(request).mockResolvedValueOnce(site);
});
afterEach(cleanup);

it("compares live builds even when an owner session is unavailable", async () => {
  vi.mocked(listCloudDeployments).mockRejectedValue(
    new Error("access required"),
  );
  open();
  expect(
    await screen.findByText("Public and local builds differ"),
  ).toBeVisible();
  expect(screen.getByText("Testing")).toBeVisible();
  expect(screen.getByText("Retry access")).toBeVisible();
  expect(screen.queryByText("Source changed")).toBeNull();
  expect(request).toHaveBeenCalledTimes(1);
});

it("keeps signed bundle history visible when no source comparison exists", async () => {
  vi.mocked(request)
    .mockResolvedValueOnce(history)
    .mockRejectedValueOnce(new Error("git unavailable"));
  open();
  expect(await screen.findByText("Deployment recorded")).toBeVisible();
  fireEvent.click(screen.getByText("Health and release details"));
  expect(screen.getByText(/Bundle ccccccc/)).toBeVisible();
  expect(screen.getByText("Local build · bbbbbbb")).toBeVisible();
  expect(screen.queryByText("Source matches")).toBeNull();
});

it("reads staging history with its own domain and never selects a production receipt", async () => {
  vi.mocked(listCloudDeployments).mockResolvedValue({
    scenario_id: landingApp,
    deployments: [preview],
  });
  vi.mocked(request)
    .mockResolvedValueOnce({ ...history, target_id: preview.target_id })
    .mockResolvedValueOnce({ commit: "f".repeat(40) });
  open("staging");
  expect(await screen.findByText(/Bundle ccccccc/)).toBeVisible();
  expect(request).toHaveBeenCalledWith(
    "website/release?domain=staging.vrooli.com&deployment=preview&environment=staging",
  );
  expect(screen.getByText("Prepare staging")).toBeDisabled();
});

it("shows the most recent dated record with no inferred authority to update it", async () => {
  const previous = {
    ...server,
    deployment_id: "earlier",
    last_deployed_at: "2026-11-01T00:00:00Z",
  };
  vi.mocked(listCloudDeployments).mockResolvedValue({
    scenario_id: landingApp,
    deployments: [previous, server],
  });
  vi.mocked(request)
    .mockResolvedValueOnce(history)
    .mockResolvedValueOnce({ commit: "f".repeat(40) });
  open();
  expect(await screen.findByText("Deployment recorded")).toBeVisible();
  expect(request).toHaveBeenCalledWith(
    "website/release?domain=vrooli.com&deployment=site",
  );
  fireEvent.click(screen.getByText("Prepare update"));
  expect(screen.getByRole("combobox")).toHaveValue("");
  expect(openPreset).not.toHaveBeenCalled();
  expect(
    historyServer([previous, { ...previous, deployment_id: "tie" }]),
  ).toBeUndefined();
});

it("drops mismatched evidence and requires another review if deployment time changes during confirmation", async () => {
  vi.mocked(request)
    .mockResolvedValueOnce({ ...history, target_id: "machine:other" })
    .mockResolvedValueOnce({ commit: "f".repeat(40) });
  vi.mocked(listCloudDeployments)
    .mockResolvedValueOnce({ scenario_id: landingApp, deployments: [server] })
    .mockResolvedValue({
      scenario_id: landingApp,
      deployments: [{ ...server, last_deployed_at: "2026-12-29T10:00:00Z" }],
    });
  open("access");
  expect(await screen.findByText("Inspect history")).toHaveAttribute(
    "href",
    "/#deployments/site?tab=history",
  );
  expect(screen.getByText(/Cloud record/)).toBeVisible();
  expect(screen.queryByText(/Bundle ccccccc/)).toBeNull();
  await waitFor(() => expect(screen.getByRole("checkbox")).toBeEnabled());
  fireEvent.click(screen.getByRole("checkbox"));
  fireEvent.click(screen.getByText("Verify and connect"));
  expect(await screen.findByText(/server changed/)).toBeVisible();
  expect(openPreset).not.toHaveBeenCalled();
});
