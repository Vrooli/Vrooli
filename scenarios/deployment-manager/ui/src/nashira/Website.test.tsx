import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { useSearchParams } from "react-router-dom";
import { Website } from "./Website";
import { request } from "./shops";
import { listCloudDeployments } from "../lib/api";
import { openPreset } from "../api/profiles";
import { operatorApi } from "../api/operator";
import { landingApp, matchingServers } from "./websiteStatus";

vi.mock("./shops", () => ({ request: vi.fn() }));
vi.mock("../lib/api", () => ({ listCloudDeployments: vi.fn() }));
vi.mock("../api/profiles", () => ({ openPreset: vi.fn() }));
vi.mock("../api/operator", () => ({
  operatorApi: { prepareCloudDestination: vi.fn() },
}));
vi.mock("./Agent", () => ({
  Agent: ({
    app,
    subject,
    issues,
    back,
    done,
  }: {
    app: string;
    subject: string;
    issues: string[];
    back: () => void;
    done: () => void;
  }) => (
    <div>
      <h1>
        {app} · {subject}
      </h1>
      {issues.map((issue) => (
        <p key={issue}>{issue}</p>
      ))}
      <button onClick={back}>Return from help</button>
      <button onClick={done}>Finish investigation</button>
    </div>
  ),
}));
vi.mock("./CloudPrepare", () => ({
  CloudPrepare: ({ environment }: { environment: string }) => (
    <p>Build for {environment}</p>
  ),
}));
vi.mock("./CloudOwner", () => ({
  OwnerLink: ({ label, path }: { label: string; path: string }) => (
    <a href={path}>{label}</a>
  ),
}));
const site = {
  live: true,
  domain: "vrooli.com",
  mode: "Testing",
  plans: 3,
  catalog: "test",
  homepage: 200,
  ui: { http: 200, ready: true },
  api: { http: 200, ready: true },
  checked_at: "2026-12-29T07:00:00Z",
};
const target = {
  scenario_id: landingApp,
  domain: "staging.vrooli.com",
  environment: "staging",
  target_id: "machine:test",
  deployment_id: "preview",
  status: "deployed",
};
function Page() {
  const [params] = useSearchParams();
  if (params.get("page") === "cloud") return <p>{params.toString()}</p>;
  return <Website back={vi.fn()} />;
}
function open(view = "site") {
  renderWithProviders(<Page />, {
    route: "/?page=website&view=" + view,
  });
}
beforeEach(() => {
  vi.resetAllMocks();
  localStorage.clear();
  vi.mocked(request).mockResolvedValue(site);
  vi.mocked(listCloudDeployments).mockResolvedValue({
    scenario_id: landingApp,
    deployments: [],
  });
});
afterEach(cleanup);
it("shows the live website and real test mode when cloud access fails", async () => {
  vi.mocked(listCloudDeployments).mockRejectedValue(new Error("Denied"));
  open();
  expect(await screen.findByText("Server check failed")).toBeVisible();
  expect(screen.getByText("Live")).toBeVisible();
  expect(screen.getByText("Testing")).toBeVisible();
  fireEvent.click(screen.getByText("Get help"));
  expect(await screen.findByText("Check cloud access")).toBeVisible();
  expect(openPreset).not.toHaveBeenCalled();
});
it("requires confirmation and checks the public mode after a waitlist write", async () => {
  open("mode");
  fireEvent.click(await screen.findByText("Enable waitlist"));
  expect(request).not.toHaveBeenCalledWith("website/mode", expect.anything());
  vi.mocked(request).mockResolvedValue({ ...site, mode: "Waitlist" });
  fireEvent.click(screen.getByText("Confirm change"));
  expect(await screen.findByText("Public setting verified.")).toBeVisible();
  expect(request).toHaveBeenCalledWith("website/mode", {
    domain: "vrooli.com",
    enabled: true,
    confirm: "change-public-waitlist",
  });
  expect(screen.getByText("Show landing page")).toBeVisible();
});
it("keeps sign-in requirements separate from installation proof", async () => {
  open("checks");
  await screen.findByText(/Catalog in test mode/);
  vi.mocked(request).mockResolvedValue({
    ...site,
    downloads: 401,
    sign_in: 401,
  });
  fireEvent.click(screen.getByText("Run checks"));
  expect(await screen.findByText("Linux · Sign-in required")).toBeVisible();
  expect(screen.queryByText("Passed")).toBeNull();
});
it("carries the environment and public domain into initial setup", async () => {
  open("staging");
  expect(await screen.findByText("Open separately")).toHaveAttribute(
    "href",
    "/#wizard?scenario=landing-page-business-suite&domain=staging.vrooli.com&environment=staging",
  );
  expect(openPreset).not.toHaveBeenCalled();
});
it("refuses wrong domains, environments, retired deployments and unrelated apps", () => {
  const rows = [
    target,
    { ...target, domain: "vrooli.com" },
    { ...target, environment: "production" },
    { ...target, scenario_id: "web-console" },
    { ...target, retired_by_operation_id: "retired" },
  ];
  expect(matchingServers(rows, target.domain, "staging")).toEqual([target]);
});
it("stops if the selected machine changed before staging confirmation", async () => {
  vi.mocked(listCloudDeployments)
    .mockResolvedValueOnce({ scenario_id: landingApp, deployments: [target] })
    .mockResolvedValue({
      scenario_id: landingApp,
      deployments: [{ ...target, target_id: "machine:other" }],
    });
  open("staging");
  const selector = await screen.findByRole("combobox");
  await waitFor(() => expect(selector).toBeEnabled());
  fireEvent.change(selector, { target: { value: "preview" } });
  fireEvent.click(screen.getByRole("checkbox"));
  fireEvent.click(screen.getByText("Prepare staging"));
  expect(await screen.findByText(/server changed/)).toBeVisible();
  expect(operatorApi.prepareCloudDestination).not.toHaveBeenCalled();
});
it("uses the selected landing page server, never a Web Console order", async () => {
  vi.mocked(listCloudDeployments).mockResolvedValue({
    scenario_id: landingApp,
    deployments: [target],
  });
  vi.mocked(openPreset).mockResolvedValue({
    id: "lpbs",
    name: "Landing page",
    scenario: landingApp,
    tiers: [4],
    version: 1,
  });
  vi.mocked(operatorApi.prepareCloudDestination).mockResolvedValue({
    destination: {
      revision: {
        destinationRevisionId: "rev",
        destinationId: "preview",
        channel: "staging",
        kind: "cloud",
      },
    },
  } as Awaited<ReturnType<typeof operatorApi.prepareCloudDestination>>);
  open("staging");
  const selector = await screen.findByRole("combobox");
  await waitFor(() => expect(selector).toBeEnabled());
  fireEvent.change(selector, { target: { value: "preview" } });
  fireEvent.click(screen.getByRole("checkbox"));
  fireEvent.click(screen.getByText("Prepare staging"));
  expect(await screen.findByText("Build for staging")).toBeVisible();
  expect(operatorApi.prepareCloudDestination).toHaveBeenCalledWith({
    profileId: "lpbs",
    expectedProfileVersion: 1,
    environment: "staging",
    deploymentId: "preview",
    targetId: "machine:test",
  });
  fireEvent.click(screen.getByText("Release activity"));
  expect(
    await screen.findByText(
      "page=cloud&app=landing-page-business-suite&profile=lpbs&environment=staging&deployment=preview",
    ),
  ).toBeVisible();
});

it("rejects a live domain for first setup and preserves the preferred site until a server is confirmed", async () => {
  open();
  fireEvent.click(await screen.findByText("Connect another site"));
  fireEvent.click(screen.getByText("New site"));
  const input = screen.getByLabelText("Domain");
  expect(screen.getByText("Choose server")).toBeDisabled();
  fireEvent.change(input, { target: { value: "vrooli.com" } });
  fireEvent.click(screen.getByText("Choose server"));
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "already serves a website",
  );
  fireEvent.change(input, { target: { value: "NEW.example.org" } });
  vi.mocked(request).mockResolvedValue({
    ...site,
    domain: "new.example.org",
    live: false,
    homepage: 0,
  });
  fireEvent.click(screen.getByText("Choose server"));
  expect(await screen.findByText("Open separately")).toHaveAttribute(
    "href",
    "/#wizard?scenario=landing-page-business-suite&domain=new.example.org&environment=production",
  );
  expect(localStorage.getItem("deployment-manager:website")).toBeNull();
  expect(openPreset).not.toHaveBeenCalled();
});

it("saves only the discovered existing domain after a successful homepage check", async () => {
  open("setup");
  await waitFor(() => expect(request).toHaveBeenCalled());
  const input = screen.getByLabelText("Website URL");
  fireEvent.change(input, {
    target: { value: "https://existing.example.org/" },
  });
  vi.mocked(request).mockResolvedValueOnce({ ...site, live: false });
  fireEvent.click(screen.getByText("Find website"));
  expect(await screen.findByRole("alert")).toHaveTextContent("Couldn’t reach");
  vi.mocked(request).mockResolvedValue({
    ...site,
    domain: "existing.example.org",
  });
  fireEvent.click(screen.getByText("Find website"));
  expect(await screen.findByText("Server access")).toBeVisible();
  expect(localStorage.getItem("deployment-manager:website")).toBe(
    "existing.example.org",
  );
  expect(operatorApi.prepareCloudDestination).not.toHaveBeenCalled();
});

it("can cancel a mode change and rejects a successful write without matching public readback", async () => {
  vi.mocked(request).mockResolvedValue({ ...site, mode: "Waitlist" });
  open("mode");
  fireEvent.click(await screen.findByText("Show landing page"));
  fireEvent.click(screen.getByText("Cancel"));
  expect(request).not.toHaveBeenCalledWith("website/mode", expect.anything());
  fireEvent.click(screen.getByText("Show landing page"));
  fireEvent.click(screen.getByText("Confirm change"));
  expect(await screen.findByRole("alert")).toHaveTextContent(
    /hasn’t confirmed/,
  );
  expect(request).toHaveBeenCalledWith("website/mode", {
    domain: "vrooli.com",
    enabled: false,
    confirm: "change-public-waitlist",
  });
  expect(screen.queryByText("Public setting verified.")).toBeNull();
  fireEvent.click(screen.getByText("Customer checks"));
  expect(await screen.findByText("Run checks")).toBeVisible();
});

it("keeps mode changes unavailable when branding is unknown even if a live catalog exists", async () => {
  vi.mocked(request).mockResolvedValue({
    ...site,
    mode: "Unknown",
    catalog: "live",
  });
  open("mode");
  expect(
    await screen.findByText("Live catalog · Checkout unverified"),
  ).toBeVisible();
  expect(screen.queryByText("Enable waitlist")).toBeNull();
  expect(screen.queryByText("Show landing page")).toBeNull();
});

it("distinguishes failed services, an offered download and a successful anonymous response from completed journeys", async () => {
  open("checks");
  await screen.findByText(/Catalog in test mode/);
  vi.mocked(request).mockResolvedValue({
    ...site,
    downloads: 200,
    sign_in: 200,
    api: {
      ...site.api,
      dependencies: {
        payments: false,
        payments_credentials: true,
        sign_in_email: true,
        sign_in_email_dns: true,
        sign_in_provider_credentials: true,
      },
    },
  });
  fireEvent.click(screen.getByText("Run checks"));
  expect(
    await screen.findByText(/Download offered, installation unverified/),
  ).toBeVisible();
  expect(request).toHaveBeenCalledWith(
    "website?checks=customer&domain=vrooli.com",
  );
  expect(
    screen.getByText(
      "Session check HTTP 200 · Services connected · Unverified",
    ),
  ).toBeVisible();
  expect(
    screen.getByText("Catalog in test mode · Service check failed"),
  ).toBeVisible();
  vi.mocked(request).mockRejectedValueOnce(
    new Error("Customer checks unavailable"),
  );
  fireEvent.click(screen.getByText("Run checks"));
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Customer checks unavailable",
  );
  expect(screen.queryByText(/Checked vrooli.com/)).toBeNull();
});

const production = {
  ...target,
  domain: site.domain,
  environment: "production",
  deployment_id: "public",
};
it.each([
  ["a".repeat(40), "Source matches"],
  ["b".repeat(40), "Source changed"],
  ["aaaaaaa", "Server found"],
])(
  "compares only complete committed source from a single production server for %s",
  async (commit, label) => {
    vi.mocked(listCloudDeployments).mockResolvedValue({
      scenario_id: landingApp,
      deployments: [production, target],
    });
    vi.mocked(request)
      .mockResolvedValueOnce(site)
      .mockResolvedValueOnce({
        commit,
        observed_at: site.checked_at,
        target_id: production.target_id,
        bundle_sha256: "c".repeat(64),
      })
      .mockResolvedValueOnce({ commit: "a".repeat(40) });
    open();
    await waitFor(() => expect(request).toHaveBeenCalledWith("shops/source"));
    expect(request).toHaveBeenCalledWith(
      "website/release?domain=vrooli.com&deployment=public",
    );
    expect(await screen.findByText(label)).toBeVisible();
    if (commit.length === 40) {
      expect(
        screen.getAllByText(
          "Last deployment " + commit.slice(0, 7) + " · Latest commit aaaaaaa",
        )[0],
      ).toBeVisible();
    }
    fireEvent.click(screen.getByLabelText("Refresh website status"));
    await waitFor(() => expect(listCloudDeployments).toHaveBeenCalledTimes(2));
  },
);

it("avoids guessing between production servers and clears approval on a selection change", async () => {
  vi.mocked(listCloudDeployments).mockResolvedValue({
    scenario_id: landingApp,
    deployments: [
      production,
      { ...production, deployment_id: "other", target_id: "machine:other" },
    ],
  });
  open();
  fireEvent.click(await screen.findByText("Prepare update"));
  expect(request).not.toHaveBeenCalledWith("shops/source");
  const server = screen.getByRole("combobox");
  expect(screen.queryByRole("checkbox")).toBeNull();
  fireEvent.change(server, { target: { value: "public" } });
  fireEvent.click(screen.getByRole("checkbox"));
  expect(screen.getByText("Verify and connect")).toBeEnabled();
  fireEvent.change(server, { target: { value: "other" } });
  expect(screen.getByRole("checkbox")).not.toBeChecked();
  expect(screen.getByText("Verify and connect")).toBeDisabled();
});

it("recovers from missing inventory on retry without losing the public site", async () => {
  vi.mocked(listCloudDeployments).mockRejectedValueOnce(new Error("No access"));
  open();
  fireEvent.click(await screen.findByText("Retry access"));
  expect(await screen.findByText("Connect your server")).toBeVisible();
  expect(screen.getByText("Live")).toBeVisible();
});

it("scopes delegated work to the selected domain and rechecks inventory only on completion", async () => {
  open();
  await screen.findByText("Connect your server");
  fireEvent.click(screen.getByText("Staging"));
  fireEvent.click(screen.getByText("Get help"));
  expect(screen.getByText(landingApp + " · staging.vrooli.com")).toBeVisible();
  expect(screen.getByText("Isolate the preview database")).toBeVisible();
  fireEvent.click(screen.getByText("Return from help"));
  expect(listCloudDeployments).toHaveBeenCalledTimes(1);
  fireEvent.click(screen.getByText("Website"));
  fireEvent.click(screen.getByText("Customer checks"));
  fireEvent.click(screen.getByText("Resolve gaps"));
  expect(screen.getByText(landingApp + " · vrooli.com")).toBeVisible();
  expect(screen.getByText("Test checkout without a live charge")).toBeVisible();
  fireEvent.click(screen.getByText("Finish investigation"));
  expect(await screen.findByText("Run checks")).toBeVisible();
  await waitFor(() => expect(listCloudDeployments).toHaveBeenCalledTimes(2));
});

it("allows recovery from server setup when the public UI and API disagree and cloud access fails", async () => {
  vi.mocked(request).mockResolvedValue({
    ...site,
    ui: { ...site.ui, build: "aaaaaaa" },
    api: { http: 0, ready: false, build: "bbbbbbb" },
  });
  vi.mocked(listCloudDeployments).mockRejectedValueOnce(new Error("No access"));
  open();
  fireEvent.click(await screen.findByText("Health and release details"));
  expect(await screen.findByText("UI and API builds differ")).toBeVisible();
  expect(
    screen.getByText(/API · No response · Readiness unconfirmed/),
  ).toBeVisible();
  fireEvent.click(await screen.findByText("Server setup"));
  expect(screen.getByText("Check cloud access")).toHaveAttribute(
    "href",
    "/#deployments",
  );
  fireEvent.click(screen.getByText("Refresh servers"));
  expect(await screen.findByText("Open separately")).toBeVisible();
});
