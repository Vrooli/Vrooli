import { renderWithProviders } from "../test-utils";
import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, screen } from "@testing-library/react";
import {
  AuditAccessResponseSchema,
  SignInState,
} from "@vrooli/proto-types/tunnel-manager/v1/access/access_pb";
import {
  BootstrapCloudflareResponseSchema,
  GetConfigResponseSchema,
  VerifyCredentialsResponseSchema,
} from "@vrooli/proto-types/tunnel-manager/v1/config/config_pb";
import {
  ExposeResponseSchema,
  ExtendLeaseResponseSchema,
  LeaseSchema,
  RevokeLeaseResponseSchema,
} from "@vrooli/proto-types/tunnel-manager/v1/exposure/exposure_pb";
import {
  CreateRouteResponseSchema,
  DeleteRouteResponseSchema,
  RouteSchema,
} from "@vrooli/proto-types/tunnel-manager/v1/routes/routes_pb";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { accessClient } from "../api/access";
import { configClient } from "../api/config";
import { exposureClient, LeaseStatus } from "../api/exposure";
import { routesClient, PublicExposure, RouteSource, Tier } from "../api/routes";
import { setLocale } from "../i18n";
import en from "../i18n/locales/en.json";
import AccessFlow from "./AccessFlow";
import { phoneConfirmed } from "./preferences";
import type { Action, RemoteApp } from "./types";

const copy = en.remote;
const scenario = "web-console";
const hostname = "web-console.example.org";
const publicUrl = "https://" + hostname;
const installed: RemoteApp = {
  id: scenario,
  name: "Web Console",
  icon: "terminal",
  active: false,
  localPort: 4000,
};
const route = create(RouteSchema, {
  id: "address",
  tier: Tier.LEASED,
  scenario,
  publicUrl,
});
const saved = { ...installed, route };
const lease = create(LeaseSchema, {
  scenario,
  id: "session",
  status: LeaseStatus.ACTIVE,
  expiresAt: timestampFromDate(new Date(Date.now() + 3_600_000)),
});
const live = { ...saved, active: true, lease };

function launch(action: Action, app: RemoteApp) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  });
  const props = {
    app,
    action,
    apps: [app],
    go: vi.fn(),
    start: vi.fn(),
    add: vi.fn(),
    close: vi.fn(),
    refresh: vi.fn(() => Promise.resolve()),
  };
  const view = renderWithProviders(
    <QueryClientProvider client={client}>
      <AccessFlow {...props} />
    </QueryClientProvider>,
  );
  return { ...props, unmount: view.unmount };
}
function audit(published: boolean) {
  const state = SignInState.ASKS;
  return create(AuditAccessResponseSchema, {
    findings: [
      {
        hostname,
        published,
        state,
        setup: { state },
        outside: published ? { state } : undefined,
      },
    ],
  });
}
function connection(syncReady = true) {
  return vi.spyOn(configClient, "getConfig").mockResolvedValue(
    create(GetConfigResponseSchema, {
      readiness: { syncReady, remoteAvailable: true },
    }),
  );
}
async function click(label: string) {
  const el = await screen.findByText(label);
  await act(async () => {
    fireEvent.click(el);
    await Promise.resolve();
  });
}
function back() {
  fireEvent.click(screen.getByLabelText(copy.back));
}
function change(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
}
beforeEach(() => setLocale("en"));
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.restoreAllMocks();
});

it("[REQ:DASH-002] checks the domain before saving and lets the operator reconsider before publishing", async () => {
  connection();
  const save = vi
    .spyOn(routesClient, "createRoute")
    .mockResolvedValue(create(CreateRouteResponseSchema, { route }));
  const expose = vi.spyOn(exposureClient, "expose");
  vi.spyOn(accessClient, "auditAccess").mockResolvedValue(audit(false));
  const flow = launch("begin", installed);
  await click(copy.iCanInstallAnApp);
  expect(screen.getByText(copy.installTailscale)).toHaveAttribute(
    "href",
    "https://tailscale.com/download",
  );
  await click(copy.done);
  await click(copy.iWantABrowserLink);
  change(copy.domain, "https://example.org/path");
  await click(copy.saveAndCheckPolicy);
  expect(screen.getByText(copy.enterTheDomainNameWithoutA)).toBeInTheDocument();
  expect(save).not.toHaveBeenCalled();
  change(copy.domain, " Example.ORG ");
  await click(copy.saveAndCheckPolicy);
  expect(save).toHaveBeenCalledWith({
    scenario,
    subdomain: scenario,
    domain: "example.org",
    source: RouteSource.SCENARIO,
    localPort: 4000,
    tier: Tier.LEASED,
    enabled: false,
    publicExposure: PublicExposure.DISABLED,
    serviceTarget: "",
  });
  expect(
    screen.getByText(copy.accountsAllowedByCloudflareAccess),
  ).toBeInTheDocument();
  await click(copy.changeConnection);
  await click(copy.stayLocal);
  expect(flow.close).toHaveBeenCalledOnce();
  expect(expose).not.toHaveBeenCalled();
});

it("[REQ:DASH-002] uses saved Cloudflare credentials only after a successful recheck", async () => {
  connection(false);
  const verify = vi
    .spyOn(configClient, "verifyCredentials")
    .mockRejectedValueOnce(new Error("offline"))
    .mockResolvedValueOnce(
      create(VerifyCredentialsResponseSchema, {
        ready: false,
        capabilities: [{ name: "zone_read", reason: "Permission missing" }],
      }),
    )
    .mockResolvedValueOnce(
      create(VerifyCredentialsResponseSchema, {
        ready: true,
        capabilities: [{ name: "zone_read", ready: true }],
      }),
    );
  const provision = vi.spyOn(configClient, "bootstrapCloudflare");
  launch("begin", saved);
  await click(copy.iWantABrowserLink);
  await click(copy.guideMeThroughIt);
  expect(screen.getByText(copy.scopedAPIToken)).toHaveAttribute(
    "rel",
    "noreferrer",
  );
  await click(copy.enterToken);
  change(copy.cloudflareAPIToken, "fixture");
  back();
  await click(copy.setItUpMyself);
  expect(screen.getByLabelText(copy.cloudflareAPIToken)).toHaveValue("");
  back();
  await click(copy.checkSavedCloudflareToken);
  expect(
    screen.getByText(copy.verificationFailedCheckYourConnectionAnd),
  ).toBeInTheDocument();
  await click(copy.checkAgain);
  expect(screen.getByText(/Permission missing/)).toBeInTheDocument();
  expect(screen.queryByText(copy.continue)).toBeNull();
  await click(copy.checkAgain);
  await click(copy.continue);
  expect(screen.getByText(copy.requireSignIn)).toBeInTheDocument();
  expect(verify).toHaveBeenCalledTimes(3);
  expect(provision).not.toHaveBeenCalled();
  back();
  await click(copy.iWantABrowserLink);
  await click(copy.iDonTHaveADomain);
  await click(copy.done);
  expect(screen.getByText(copy.whichSoundsMoreLikeYou)).toBeInTheDocument();
});

it("[REQ:DASH-002] keeps credentials out of preview errors and reports a rejected tunnel save", async () => {
  connection();
  const bootstrap = vi
    .spyOn(configClient, "bootstrapCloudflare")
    .mockRejectedValueOnce(new Error("private-fixture"))
    .mockResolvedValueOnce(
      create(BootstrapCloudflareResponseSchema, { accountId: "acct" }),
    )
    .mockResolvedValueOnce(
      create(BootstrapCloudflareResponseSchema, { written: false }),
    );
  const verify = vi.spyOn(configClient, "verifyCredentials");
  launch("begin", saved);
  await click(copy.iWantABrowserLink);
  await click(copy.connectCloudflare);
  await click(copy.setItUpMyself);
  change(copy.accountIDOptional, " acct ");
  change(copy.tunnelIDOptional, " tunnel ");
  change(copy.cloudflareAPIToken, "private-fixture");
  await click(copy.previewConnection);
  expect(bootstrap).toHaveBeenCalledWith({
    apiToken: "private-fixture",
    accountId: "acct",
    tunnelId: "tunnel",
    dryRun: true,
  });
  expect(
    screen.getByText(copy.couldnTPreviewThisAccountCheck),
  ).toBeInTheDocument();
  expect(screen.queryByText(/private-fixture/)).toBeNull();
  change(copy.tunnelIDOptional, "");
  await click(copy.previewConnection);
  await click(copy.createTunnelAndSave);
  expect(
    screen.getByText(copy.couldnTConfirmSetupCheckCloudflare),
  ).toBeInTheDocument();
  expect(verify).not.toHaveBeenCalled();
  fireEvent.click(screen.getByLabelText(copy.close));
  expect(screen.getByText(copy.stayLocal)).toBeInTheDocument();
});

it("[REQ:DASH-002] returns from phone troubleshooting, confirms the test and closes the session", async () => {
  const checks = vi
    .spyOn(accessClient, "auditAccess")
    .mockResolvedValue(audit(true));
  const revoke = vi
    .spyOn(exposureClient, "revokeLease")
    .mockResolvedValue(create(RevokeLeaseResponseSchema, { retracted: true }));
  const flow = launch("manage", live);
  await click(copy.openLink);
  expect(await screen.findByText(publicUrl)).toHaveAttribute("href", publicUrl);
  await click(copy.iCanTConnect);
  back();
  await click(copy.iVeOpenedTheLink);
  back();
  await click(copy.iVeOpenedTheLink);
  await click(copy.itDidnTOpen);
  await click(copy.runChecks);
  expect(screen.getByText(copy.signInIsResponding)).toBeInTheDocument();
  expect(phoneConfirmed(lease.id)).toBe(false);
  await click(copy.showAddress);
  await click(copy.iVeOpenedTheLink);
  await click(copy.confirmRemoteTest);
  expect(checks).toHaveBeenCalledTimes(6);
  expect(phoneConfirmed(lease.id)).toBe(true);
  await click(copy.endAccess);
  expect(revoke).not.toHaveBeenCalled();
  await click(copy.endAccessNow);
  expect(revoke).toHaveBeenCalledWith({ leaseId: lease.id });
  expect(flow.close).toHaveBeenCalledOnce();
});

it("[REQ:DASH-002] can leave the handoff without stopping access", async () => {
  const revoke = vi.spyOn(exposureClient, "revokeLease");
  vi.spyOn(accessClient, "auditAccess").mockResolvedValue(audit(true));
  const flow = launch("handoff", live);
  await click(copy.endAccess);
  await click(copy.keepAccess);
  expect(revoke).not.toHaveBeenCalled();
  expect(flow.close).toHaveBeenCalledOnce();
});

it("[REQ:DASH-002] removes the QR at expiry and keeps the closure action available", async () => {
  vi.spyOn(accessClient, "auditAccess").mockResolvedValue(audit(true));
  vi.useFakeTimers();
  const expiresAt = timestampFromDate(new Date(Date.now() + 990));
  const flow = launch("handoff", {
    ...live,
    lease: create(LeaseSchema, { ...lease, expiresAt }),
  });
  await act(async () => {
    await vi.advanceTimersByTimeAsync(25);
  });
  expect(screen.getByText(publicUrl)).toHaveAttribute("href", publicUrl);
  act(() => {
    vi.advanceTimersByTime(1000);
  });
  expect(screen.queryByText(copy.iVeOpenedTheLink)).toBeNull();
  expect(screen.getByText(copy.accessIsEnding)).toBeInTheDocument();
  expect(screen.getByText(copy.endAccess)).toBeInTheDocument();
  fireEvent.click(screen.getByText(copy.diagnostics));
  expect(flow.go).toHaveBeenCalledWith("Diagnostics");
});

it("[REQ:DASH-002] converts open-ended access to a custom local deadline and requires fresh consent when switching back", async () => {
  const perpetual = create(LeaseSchema, {
    id: lease.id,
    scenario,
    status: LeaseStatus.ACTIVE,
    untilStopped: true,
  });
  const local = "2038-04-10T15:30";
  const expiresAt = timestampFromDate(new Date(local));
  const extend = vi
    .spyOn(exposureClient, "extendLease")
    .mockResolvedValueOnce(
      create(ExtendLeaseResponseSchema, { lease: { ...lease, expiresAt } }),
    )
    .mockResolvedValueOnce(
      create(ExtendLeaseResponseSchema, { lease: perpetual }),
    );
  launch("manage", { ...live, lease: perpetual });
  expect(screen.queryByText(copy.extendByOneHour)).toBeNull();
  await click(copy.changeDuration);
  back();
  await click(copy.changeDuration);
  await click(copy.custom);
  fireEvent.change(screen.getByLabelText(/End on this computer/), {
    target: { value: local },
  });
  await click(copy.saveChanges);
  expect(extend).toHaveBeenCalledWith({ leaseId: lease.id, expiresAt });
  await click(copy.extendByOneHour);
  back();
  await click(copy.changeDuration);
  await click(copy.neverEnds);
  await click(copy.iUnderstandAccessWonTExpire);
  await click(copy.duration24Hours);
  await click(copy.neverEnds);
  await click(copy.saveChanges);
  expect(extend).toHaveBeenCalledTimes(1);
  expect(screen.getByText(copy.confirmThatYouWantAccessTo)).toBeInTheDocument();
  await click(copy.iUnderstandAccessWonTExpire);
  await click(copy.saveChanges);
  expect(extend).toHaveBeenLastCalledWith({
    leaseId: lease.id,
    untilStopped: true,
  });
  expect(screen.queryByText(copy.extendByOneHour)).toBeNull();
});

it("[REQ:DASH-002] routes an unconfirmed duration update back to the live inventory", async () => {
  vi.spyOn(exposureClient, "extendLease").mockResolvedValue(
    create(ExtendLeaseResponseSchema),
  );
  const flow = launch("manage", live);
  await click(copy.changeDuration);
  await click(copy.duration1Hour);
  await click(copy.saveChanges);
  expect(screen.getByText(copy.theNewDurationCouldnTBe)).toBeInTheDocument();
  await click(copy.yourApps);
  expect(flow.go).toHaveBeenCalledWith("Your apps");
});

it.each([true, false])(
  "[REQ:DASH-002] removes only a disabled saved address after approval, deleted=%s",
  async (deleted) => {
    const remove = vi
      .spyOn(routesClient, "deleteRoute")
      .mockResolvedValue(create(DeleteRouteResponseSchema, { deleted }));
    const flow = launch("manage", saved);
    await click(copy.removeFromList);
    expect(remove).not.toHaveBeenCalled();
    await click(copy.removeAddress);
    expect(remove).toHaveBeenCalledWith({ id: route.id });
    expect(flow.refresh).toHaveBeenCalledOnce();
    expect(flow.close).toHaveBeenCalledTimes(deleted ? 1 : 0);
    if (!deleted)
      expect(
        screen.getByText(copy.theSavedAddressCouldnTBe),
      ).toBeInTheDocument();
  },
);

it.each([
  "http://console.example.org",
  "secret",
  "https://operator@example.org",
  "",
])("[REQ:DASH-002] hides an unsafe or missing handoff URL %s", (publicUrl) => {
  launch("handoff", {
    ...live,
    route: create(RouteSchema, { ...route, publicUrl }),
  });
  expect(screen.getByText(copy.addressUnavailable)).toBeInTheDocument();
  expect(screen.queryByText(copy.iVeOpenedTheLink)).toBeNull();
  expect(screen.getByText(copy.endAccess)).toBeInTheDocument();
});

it.each([true, false])(
  "[REQ:DASH-002] withholds handoff when the outside check fails, rollback confirmed=%s",
  async (retracted) => {
    connection();
    const auditCall = vi
      .spyOn(accessClient, "auditAccess")
      .mockResolvedValueOnce(audit(false))
      .mockResolvedValueOnce(
        create(AuditAccessResponseSchema, {
          findings: [{ hostname, published: true, state: SignInState.OPEN }],
        }),
      );
    const expose = vi
      .spyOn(exposureClient, "expose")
      .mockResolvedValue(create(ExposeResponseSchema, { publicUrl, lease }));
    const revoke = vi
      .spyOn(exposureClient, "revokeLease")
      .mockResolvedValue(create(RevokeLeaseResponseSchema, { retracted }));
    const flow = launch("manage", saved);
    await click(copy.setUpAccess);
    await click(copy.iWantABrowserLink);
    await click(copy.saveAndCheckPolicy);
    expect(expose).not.toHaveBeenCalled();
    await click(copy.duration8Hours);
    await click(copy.allowAndTest);
    expect(expose).toHaveBeenCalledWith(
      expect.objectContaining({ scenario, ttlSeconds: 28800n }),
    );
    expect(auditCall).toHaveBeenCalledTimes(2);
    expect(revoke).toHaveBeenCalledWith({ leaseId: lease.id });
    expect(screen.queryByText(copy.iVeOpenedTheLink)).toBeNull();
    if (retracted)
      expect(screen.getByText(/Access was withdrawn/)).toBeInTheDocument();
    else
      expect(
        screen.getByText(copy.signInVerificationFailedAndThis),
      ).toBeInTheDocument();
    await click(copy.diagnostics);
    expect(flow.go).toHaveBeenCalledWith("Diagnostics");
  },
);

it("[REQ:DASH-002] a delayed closure refreshes inventory without dismissing a newly opened dialog", async () => {
  const result = create(RevokeLeaseResponseSchema, { retracted: true });
  let finish: () => void = () => {
    throw new Error("No stop request");
  };
  const revoke = vi.spyOn(exposureClient, "revokeLease").mockImplementation(
    () =>
      new Promise((resolve) => {
        finish = () => resolve(result);
      }),
  );
  const flow = launch("end", live);
  await click(copy.endAccessNow);
  expect(revoke).toHaveBeenCalledOnce();
  const dialog = screen.getByText(copy.closingAccess).closest("dialog");
  if (!dialog) throw new Error("Expected the closing dialog");
  fireEvent(dialog, new Event("cancel", { cancelable: true }));
  expect(flow.close).toHaveBeenCalledOnce();
  flow.unmount();
  const other = launch("manage", saved);
  await act(async () => {
    finish();
    await Promise.resolve();
  });
  expect(flow.refresh).toHaveBeenCalledOnce();
  expect(flow.close).toHaveBeenCalledOnce();
  expect(other.close).not.toHaveBeenCalled();
  expect(screen.getByText(copy.setUpAccess)).toBeInTheDocument();
});

it("[REQ:DASH-002] hides an existing link until its outside challenge succeeds on retry", async () => {
  vi.spyOn(accessClient, "auditAccess")
    .mockResolvedValueOnce(audit(false))
    .mockResolvedValue(audit(true));
  launch("handoff", live);
  expect(screen.queryByRole("link")).toBeNull();
  await screen.findByText(copy.addressUnavailable);
  expect(screen.queryByText(copy.iVeOpenedTheLink)).toBeNull();
  await click(copy.retry);
  expect(await screen.findByText(publicUrl)).toHaveAttribute("href", publicUrl);
});
