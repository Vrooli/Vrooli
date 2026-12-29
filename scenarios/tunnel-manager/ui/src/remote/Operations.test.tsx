import { renderWithProviders } from "../test-utils";
import en from "../i18n/locales/en.json";
import { beforeEach } from "vitest";
import { setLocale } from "../i18n";
import { create } from "@bufbuild/protobuf";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, screen, cleanup, waitFor } from "@testing-library/react";
import { it, expect, afterEach, vi } from "vitest";
import {
  GetAccessHistoryResponseSchema,
  SignInState,
  AuditAccessResponseSchema,
} from "@vrooli/proto-types/tunnel-manager/v1/access/access_pb";
import {
  GetConfigResponseSchema,
  BootstrapCloudflareResponseSchema,
  VerifyCredentialsResponseSchema,
} from "@vrooli/proto-types/tunnel-manager/v1/config/config_pb";
import { RouteSchema } from "@vrooli/proto-types/tunnel-manager/v1/routes/routes_pb";
import { GetStatusResponseSchema } from "@vrooli/proto-types/tunnel-manager/v1/tunnel/tunnel_pb";
import { configClient } from "../api/config";
import { accessClient } from "../api/access";
import { tunnelClient } from "../api/tunnel";
import { LeaseSchema } from "@vrooli/proto-types/tunnel-manager/v1/exposure/exposure_pb";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import Operations, { IncidentBanner } from "./Operations";
import type { OperationsProps } from "./types";
import { readDefaultHours, readActivityDays, phoneConfirmed, confirmPhone } from "./preferences";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  localStorage.clear();
});
beforeEach(() => setLocale("en"));
const app = {
  name: "Notes",
  id: "notes",
  icon: "notebook",
  active: true,
  route: create(RouteSchema, { subdomain: "notes", domain: "example.org" }),
};
function mount(
  page: OperationsProps["page"],
  history = create(GetAccessHistoryResponseSchema),
  options: { idle?: boolean; inventoryNotice?: string; apps?: OperationsProps["apps"]; configured?: boolean; offline?: boolean; banner?: boolean } = {},
) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const historyRequest = vi.spyOn(accessClient, "getAccessHistory").mockResolvedValue(history);
  const tunnel = vi
    .spyOn(tunnelClient, "getStatus")
    .mockResolvedValue(create(GetStatusResponseSchema, { status: { status: options.idle ? "off" : "healthy" } }));
  const config = vi
    .spyOn(configClient, "getConfig")
    .mockResolvedValue(
      create(GetConfigResponseSchema, { readiness: { remoteAvailable: options.configured ?? false } }),
    );
  if (options.offline) {
    const unavailable = new Error("Offline");
    tunnel.mockRejectedValue(unavailable);
    config.mockRejectedValue(unavailable);
    historyRequest.mockRejectedValue(unavailable);
  }
  const props = {
    page,
    start: vi.fn(),
    refresh: vi.fn(async () => {
      await client.invalidateQueries();
    }),
    inventoryNotice: options.inventoryNotice ?? null,
    apps: options.apps ?? [app],
    go: vi.fn(),
    add: vi.fn(),
  };
  renderWithProviders(
    <QueryClientProvider client={client}>
      {options.banner ? <IncidentBanner {...props} /> : <Operations {...props} />}
    </QueryClientProvider>,
  );
  return { ...props, historyRequest };
}
const copy = en.remote;
const click = (name: string) => fireEvent.click(screen.getByText(name));

it("offers closure only for the exact managed hostname, leaving external findings for review", async () => {
  const { start } = mount(
    "Diagnostics",
    create(GetAccessHistoryResponseSchema, {
      lastAudit: {
        findings: [
          {
            scenario: "notes",
            hostname: "other.example.org",
            state: SignInState.OPEN,
            published: true,
            inManifest: false,
          },
          {
            scenario: "notes",
            hostname: "notes.example.org",
            state: SignInState.OPEN,
            published: true,
            inManifest: true,
          },
          {
            scenario: "notes",
            hostname: "saved.example.org",
            state: SignInState.OPEN,
            published: false,
          },
        ],
      },
    }),
  );
  expect(await screen.findByText(/^2 addresses are open to everyone$/)).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "Review" }));
  expect(screen.getByText(/Ask the address owner/)).toBeInTheDocument();
  expect(start).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText(en.remote.done));
  fireEvent.click(screen.getByText(en.remote.closeLink));
  expect(start).toHaveBeenCalledWith("end", app);
});

it("persists local preferences and keeps confirmations scoped to a session", () => {
  mount("Settings");
  fireEvent.change(screen.getByLabelText(en.remote.defaultDuration), {
    target: { value: "8" },
  });
  fireEvent.change(screen.getByLabelText(en.remote.showActivity), {
    target: { value: "7" },
  });
  expect(readDefaultHours()).toBe(8);
  expect(readActivityDays()).toBe(7);
  confirmPhone("first");
  expect(phoneConfirmed("first")).toBe(true);
  expect(phoneConfirmed("second")).toBe(false);
});

it("previews before a credential write and commits the reviewed account and tunnel", async () => {
  const ids = { accountId: "account", tunnelId: "known-tunnel" };
  const bootstrap = vi
    .spyOn(configClient, "bootstrapCloudflare")
    .mockResolvedValueOnce(create(BootstrapCloudflareResponseSchema, ids))
    .mockResolvedValueOnce(create(BootstrapCloudflareResponseSchema, { ...ids, written: true }));
  vi.spyOn(configClient, "verifyCredentials").mockResolvedValue(
    create(VerifyCredentialsResponseSchema, { ready: true }),
  );
  const { add } = mount("Connections");
  fireEvent.click(screen.getByText(en.remote.cloudflare));
  fireEvent.click(screen.getByText(en.remote.setItUpMyself));
  fireEvent.change(screen.getByLabelText(en.remote.cloudflareAPIToken), {
    target: { value: "example-only" },
  });
  fireEvent.click(screen.getByText(en.remote.previewConnection));
  await screen.findByText(ids.tunnelId);
  expect(bootstrap).toHaveBeenCalledTimes(1);
  expect(bootstrap).toHaveBeenCalledWith(expect.objectContaining({ dryRun: true }));
  fireEvent.click(screen.getByText(en.remote.saveAndVerify));
  await waitFor(() =>
    expect(bootstrap).toHaveBeenLastCalledWith({
      ...ids,
      apiToken: "example-only",
      dryRun: false,
    }),
  );
  expect(await screen.findByText(en.remote.requiredChecksPassed)).toBeInTheDocument();
  click(copy.continue);
  expect(add).toHaveBeenCalledOnce();
});
it("compares private and local connections without starting access", async () => {
  const { go, add, start } = mount("Connections");
  await screen.findByText(copy.noChecksYet);
  click(copy.helpMeChoose);
  click(copy.onlyAtHome);
  expect(screen.getByText(copy.stayOnHomeWiFi)).toBeInTheDocument();
  click(copy.iNeedAccessAwayFromHome);
  fireEvent.click(screen.getByLabelText(copy.back));
  click(copy.awayFromHomeLabel);
  click(copy.yesIOwnBothDevices);
  expect(screen.getByText(copy.installTailscale)).toHaveAttribute("href", "https://tailscale.com/download");
  expect(screen.getByText(copy.yourTailscaleAccount)).toHaveAttribute(
    "href",
    "https://login.tailscale.com/admin/machines",
  );
  click(copy.deviceMissing);
  expect(screen.getByText(copy.checkBothDevicesAreOnlineUsing)).toBeInTheDocument();
  click(copy.done);
  click(copy.homeNetwork);
  click(copy.done);
  click(copy.tailscale);
  expect(screen.getByText(copy.connectYourDevices)).toBeInTheDocument();
  click(copy.done);
  click(copy.diagnostics);
  expect(go).toHaveBeenCalledWith("Diagnostics");
  expect(add).not.toHaveBeenCalled();
  expect(start).not.toHaveBeenCalled();
});

it("opens the app picker for a configured browser connection", async () => {
  const { add } = mount("Connections", undefined, { configured: true });
  await screen.findByText(copy.browserSignInChooseAnApp);
  click(copy.helpMeChoose);
  click(copy.awayFromHomeLabel);
  click(copy.iNeedABrowserLink);
  expect(add).toHaveBeenCalledOnce();
  expect(screen.queryByText(copy.connectCloudflare)).not.toBeInTheDocument();
});

it("shows phone confirmations only while the matching lease is active", async () => {
  const current = { ...app, lease: create(LeaseSchema, { id: "now" }) };
  confirmPhone("now");
  confirmPhone("past");
  const { go, start } = mount("Devices", undefined, {
    apps: [
      current,
      { ...app, id: "old", name: "Old", active: false, lease: create(LeaseSchema, { id: "past" }) },
    ],
  });
  expect(await screen.findByText(/Tunnel · healthy/)).toBeVisible();
  expect(screen.getAllByText(app.name)).toHaveLength(2);
  expect(screen.queryByText(copy.noConfirmedSessions)).toBeNull();
  click(copy.checkConnection);
  click(copy.openLabel);
  click(copy.manageLabel);
  expect(go).toHaveBeenCalledWith("Diagnostics");
  expect(start.mock.calls).toEqual([
    ["handoff", current],
    ["manage", current],
  ]);
});

it("keeps the library reachable without an online host", async () => {
  const { go } = mount("Devices", undefined, { apps: [], offline: true });
  expect(await screen.findByText(copy.hostStatusUnavailable)).toBeVisible();
  expect(screen.getByText(copy.noConfirmedSessions)).toBeVisible();
  click(copy.yourApps);
  expect(go).toHaveBeenCalledWith("Your apps");
});

it("reviews saved credentials and delegates the stop decision to confirmation", async () => {
  const verify = vi
    .spyOn(configClient, "verifyCredentials")
    .mockResolvedValue(create(VerifyCredentialsResponseSchema, { ready: true }));
  const { go, start } = mount("Settings", undefined, { configured: true });
  await screen.findByText(copy.cloudflareConfiguredReviewCredentials);
  click(copy.review);
  fireEvent.click(screen.getByLabelText(copy.close));
  expect(verify).not.toHaveBeenCalled();
  click(copy.review);
  click(copy.checkSavedCloudflareToken);
  await screen.findByText(copy.requiredChecksPassed);
  click(copy.continue);
  expect(screen.queryByText(copy.requiredChecksPassed)).not.toBeInTheDocument();
  click(copy.checkNow);
  click(copy.manageLabel);
  expect(go.mock.calls).toEqual([["Diagnostics"], ["Connections"]]);
  click(copy.endAllAccess);
  expect(start.mock.calls).toEqual([["endAll"]]);
});

it("shows a failed preference write without claiming a new default", async () => {
  mount("Settings", undefined, { apps: [], offline: true });
  await screen.findByText(copy.couldnTLoadConnectionStatus);
  expect(screen.queryByText(copy.endAllAccess)).toBeNull();
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw new Error("storage blocked");
  });
  fireEvent.change(screen.getByLabelText(copy.defaultDuration), { target: { value: "24" } });
  expect(screen.getByRole("alert")).toHaveTextContent(copy.enableBrowserStorageToSaveThis);
  expect(readDefaultHours()).toBe(1);
});

it("recovers after notification permission failure and permits opt-out", async () => {
  const permission = vi.fn().mockRejectedValueOnce(new Error("denied")).mockResolvedValue("granted");
  vi.stubGlobal("Notification", { permission: "granted", requestPermission: permission });
  mount("Settings");
  const toggle = screen.getByRole("switch");
  fireEvent.click(toggle);
  expect(await screen.findByRole("alert")).toHaveTextContent(copy.allowNotificationsAndStorageInThis);
  expect(toggle).not.toBeChecked();
  fireEvent.click(toggle);
  await waitFor(() => expect(toggle).toBeChecked());
  expect(screen.queryByRole("alert")).toBeNull();
  fireEvent.click(toggle);
  await waitFor(() => expect(toggle).not.toBeChecked());
  expect(permission).toHaveBeenCalledTimes(2);
});

const finding = { hostname: "notes.example.org", inManifest: true, published: true, state: SignInState.OPEN };
const danger = create(GetAccessHistoryResponseSchema, { lastAudit: { findings: [finding] } });
const safe = create(GetAccessHistoryResponseSchema, {
  lastAudit: {
    checkedAt: timestampFromDate(new Date()),
    findings: [{ ...finding, state: SignInState.ASKS, outside: { state: SignInState.ASKS } }],
  },
});
it("routes an exposed address from the incident banner to diagnostics", async () => {
  const { go } = mount("Overview", danger, { banner: true });
  await screen.findByText(/^1 address is open to everyone$/);
  click(copy.reviewRisks);
  expect(go).toHaveBeenCalledWith("Diagnostics");
});
it("removes the overview warning once every managed address has a sign-in check", async () => {
  const { historyRequest } = mount("Overview", safe, { banner: true });
  await waitFor(() => expect(screen.queryByRole("status")).toBeNull());
  expect(historyRequest).toHaveBeenCalledWith({ limit: 20 });
});

it("offers the direct stop action for one exposed app and links to the whole library", async () => {
  const apps = [
    app,
    ...Array.from({ length: 6 }, (_, i) => ({
      ...app,
      route: undefined,
      id: String(i),
      name: "extra " + String(i),
      active: false,
      localPort: 3000,
    })),
  ];
  const { go, start } = mount("Diagnostics", danger, { apps });
  fireEvent.click(await screen.findByText(copy.closeExposedLink));
  expect(start).toHaveBeenCalledWith("end", app);
  expect(screen.getByText(copy.sharedPorts)).toBeInTheDocument();
  fireEvent.click(screen.getByText(/See all 7/));
  click(copy.viewActivity);
  expect(go.mock.calls).toEqual([["Your apps"], ["Activity"]]);
});

it("distinguishes partial bypass and unknown checks from closed routes", async () => {
  const evidence = "Public request returned app content";
  const unknown = create(GetAccessHistoryResponseSchema, {
    closed: [{ hostname: "removed.example.org", reason: "Removed", comesBack: "Recheck later" }],
    lastAudit: {
      findings: [
        {
          ...finding,
          state: SignInState.OPEN_TO_SOME,
          outside: { checks: [{ path: "/test", detail: evidence }] },
        },
        { ...finding, hostname: "unknown.example.org", state: SignInState.NOT_KNOWN, inManifest: false },
      ],
    },
  });
  const { start } = mount("Diagnostics", unknown);
  expect(await screen.findByText(copy.signInNeedsAttention)).toBeVisible();
  expect(screen.getByText(copy.partialBypass)).toBeVisible();
  expect(screen.getByText(copy.unverified)).toBeVisible();
  expect(screen.getByText(/Removed Recheck later/)).toBeVisible();
  click(copy.reviewAddress);
  expect(screen.getByText(evidence)).toBeInTheDocument();
  fireEvent.click(screen.getByLabelText(copy.close));
  expect(screen.queryByText(evidence)).toBeNull();
  expect(start).not.toHaveBeenCalled();
});

it("reports a public declaration without classifying the address as an accidental exposure", async () => {
  mount(
    "Diagnostics",
    create(GetAccessHistoryResponseSchema, {
      lastAudit: { findings: [{ ...finding, declaredPublic: { reason: "Public documentation" } }] },
    }),
  );
  await screen.findByText(copy.publicAddressesConfigured);
  expect(screen.queryByText(copy.closeExposedLink)).toBeNull();
  click(copy.reviewAddress);
  expect(screen.getByText(/Public documentation/)).toBeInTheDocument();
});

it("preserves the last check on an audit failure and refreshes the ledger after retry", async () => {
  const audit = vi
    .spyOn(accessClient, "auditAccess")
    .mockRejectedValueOnce(new Error("offline"))
    .mockResolvedValue(create(AuditAccessResponseSchema));
  const { historyRequest, refresh, go } = mount("Diagnostics", safe, {
    apps: [
      {
        ...app,
        localPort: 3100,
        lease: create(LeaseSchema, { expiresAt: timestampFromDate(new Date(Date.now() + 3600000)) }),
      },
    ],
  });
  await screen.findByText(copy.signInChecksPassed);
  expect(screen.getByText(copy.noDuplicates)).toBeInTheDocument();
  expect(screen.getByText(copy.scheduled)).toBeInTheDocument();
  click(copy.runChecks);
  expect(await screen.findByRole("alert")).toHaveTextContent(copy.couldnTCompleteTheCheckReview);
  expect(screen.getByText(copy.checksUnavailable)).toBeVisible();
  expect(refresh).not.toHaveBeenCalled();
  click(copy.connections);
  expect(go).toHaveBeenCalledWith("Connections");
  historyRequest.mockResolvedValue(danger);
  click(copy.runChecks);
  expect(await screen.findByText(copy.closeExposedLink)).toBeVisible();
  expect(screen.queryByRole("alert")).toBeNull();
  expect(audit).toHaveBeenCalledTimes(2);
  expect(refresh).toHaveBeenCalledOnce();
});

it("distinguishes an empty audit from unexamined active routes", async () => {
  mount("Diagnostics", create(GetAccessHistoryResponseSchema, { lastAudit: {} }));
  expect(await screen.findByText(copy.someActiveAddressesNeedAFresh)).toBeVisible();
});
it("shows a completed empty audit when no apps are registered", async () => {
  mount("Diagnostics", create(GetAccessHistoryResponseSchema, { lastAudit: {} }), { apps: [] });
  await screen.findByText(copy.noActiveManagedLinks);
  expect(screen.getByText(copy.noAppsRegisteredYet)).toBeVisible();
  expect(screen.getByText(copy.noActiveTimers)).toBeInTheDocument();
});
it("keeps checks unavailable when history and tunnel requests fail", async () => {
  mount("Diagnostics", undefined, { offline: true });
  await screen.findByText(copy.checksUnavailable);
  expect(screen.getByText(copy.unavailable)).toBeInTheDocument();
});

it.each(["Devices", "Settings", "Diagnostics"] as const)(
  "does not claim access is off on %s when the manifest is unavailable",
  async (page) => {
    mount(page, undefined, { apps: [], inventoryNotice: copy.canTVerifyRemoteAccess });
    expect((await screen.findAllByText(copy.canTVerifyRemoteAccess)).length).toBeGreaterThan(0);
    for (const misleading of [copy.noActiveSessions, copy.noConfirmedSessions, copy.noActiveTimers, copy.noAppsRegisteredYet]) {
      expect(screen.queryByText(misleading)).toBeNull();
    }
    if (page === "Settings") expect(screen.queryByText(copy.off)).toBeNull();
  },
);

it("shows an idle desktop connector as off without a failure warning", async () => {
  mount("Devices", undefined, { idle: true, apps: [] });
  expect(await screen.findByText(/Tunnel · off/i)).toBeVisible();
});
