import { renderWithProviders } from "../test-utils";
import en from "../i18n/locales/en.json";
import { beforeEach } from "vitest";
import { setLocale } from "../i18n";
import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import {
  act,
  screen,
  fireEvent,
  cleanup,
} from "@testing-library/react";
import {
  AuditAccessResponseSchema,
  SignInState,
} from "@vrooli/proto-types/tunnel-manager/v1/access/access_pb";
import {
  GetConfigResponseSchema,
  GetDriftResponseSchema,
  PruneIngressResponseSchema,
  OwnershipState,
} from "@vrooli/proto-types/tunnel-manager/v1/config/config_pb";
import {
  CheckLocalAppResponseSchema,
  ExposeResponseSchema,
  ExtendLeaseResponseSchema,
  LeaseSchema,
  RevokeLeaseResponseSchema,
} from "@vrooli/proto-types/tunnel-manager/v1/exposure/exposure_pb";
import {
  CreateRouteResponseSchema,
  GetRouteResponseSchema,
  UpdateRouteResponseSchema,
  RouteSchema,
} from "@vrooli/proto-types/tunnel-manager/v1/routes/routes_pb";
import { afterEach, expect, it, vi } from "vitest";

import { accessClient } from "../api/access";
import { configClient } from "../api/config";
import { exposureClient, LeaseStatus } from "../api/exposure";
import { routesClient, RouteSource, Tier, PublicExposure } from "../api/routes";
import AccessFlow from "./AccessFlow";
import { allow, stop } from "./accessActions";
import { phoneConfirmed } from "./preferences";
import type { RemoteApp } from "./types";

beforeEach(() => setLocale("en"));
const scenario = "notes";
const hostname = "notes.example.org";
const publicUrl = "https://" + hostname;
const route = create(RouteSchema, { scenario, publicUrl, tier: Tier.LEASED });
const lease = create(LeaseSchema, {
  scenario,
  id: "grant",
  status: LeaseStatus.ACTIVE,
  expiresAt: timestampFromDate(new Date(Date.now() + 7200000)),
});
const app: RemoteApp = {
  id: scenario,
  name: "Notes",
  icon: "notebook",
  active: true,
  route,
  lease,
};
const props = {
  close: vi.fn(),
  go: vi.fn(),
  refresh: vi.fn(() => Promise.resolve()),
  start: vi.fn(),
  add: vi.fn(),
  apps: [app],
};
const click = async (text: string) => {
  const button = await screen.findByText(text);
  await act(async () => {
    fireEvent.click(button);
    await Promise.resolve();
  });
};
function audit(published: boolean) {
  const state = SignInState.ASKS;
  return create(AuditAccessResponseSchema, {
    findings: [
      {
        hostname,
        state,
        published,
        setup: { state, application: { policies: ["Allow editor"] } },
        outside: published ? { state } : undefined,
      },
    ],
  });
}
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.clearAllMocks();
});

it("[REQ:DASH-002] withdraws a new grant when the outside check is missing", async () => {
  vi.spyOn(exposureClient, "expose").mockResolvedValue(
    create(ExposeResponseSchema, { publicUrl, lease }),
  );
  vi.spyOn(accessClient, "auditAccess").mockResolvedValue(
    create(AuditAccessResponseSchema, {
      findings: [
        {
          hostname,
          published: true,
          state: SignInState.ASKS,
          setup: { state: SignInState.ASKS },
        },
      ],
    }),
  );
  const revoke = vi
    .spyOn(exposureClient, "revokeLease")
    .mockResolvedValue(create(RevokeLeaseResponseSchema, { retracted: true }));
  await expect(
    allow({ ...app, active: false, lease: undefined }, { ttlSeconds: 3600n }),
  ).rejects.toThrow("Access was withdrawn");
  expect(revoke).toHaveBeenCalledWith({ leaseId: "grant" });
});
it("[REQ:DASH-002] adds one hour to the session deadline", async () => {
  const extend = vi
    .spyOn(exposureClient, "extendLease")
    .mockResolvedValue(create(ExtendLeaseResponseSchema, { lease }));
  renderWithProviders(<AccessFlow {...props} app={app} action="manage" />);
  await click("Extend by one hour");
  expect(extend).not.toHaveBeenCalled();
  await click("Confirm extension");
  await screen.findByText(en.remote.openLink);
  expect(extend).toHaveBeenCalledWith({
    leaseId: "grant",
    expiresAt: expect.objectContaining({
      seconds: (lease.expiresAt?.seconds ?? 0n) + 3600n,
    }),
  });
});
it("[REQ:DASH-002] attempts every closure and surfaces incomplete revocations", async () => {
  const revoke = vi
    .spyOn(exposureClient, "revokeLease")
    .mockRejectedValueOnce(new Error("Unavailable"))
    .mockResolvedValue(create(RevokeLeaseResponseSchema, { retracted: true }));
  const other = {
    ...app,
    name: "Files",
    lease: create(LeaseSchema, {
      id: "other",
      scenario,
      status: LeaseStatus.CLOSING,
    }),
  };
  renderWithProviders(<AccessFlow {...props} apps={[app, other]} action="endAll" />);
  expect(revoke).not.toHaveBeenCalled();
  await click("End access now");
  await screen.findByText(/Closure unconfirmed for Notes/);
  expect(revoke).toHaveBeenLastCalledWith({ leaseId: "other" });
  expect(props.close).not.toHaveBeenCalled();
});
it("[REQ:DASH-002] checks a local endpoint, saves it disabled and confirms indefinite access", async () => {
  const check = vi
    .spyOn(exposureClient, "checkLocalApp")
    .mockResolvedValue(
      create(CheckLocalAppResponseSchema, { status: 200, ownerId: "owner" }),
    );
  vi.spyOn(configClient, "getConfig").mockResolvedValue(
    create(GetConfigResponseSchema, { readiness: { syncReady: true } }),
  );
  const save = vi
    .spyOn(routesClient, "createRoute")
    .mockResolvedValue(create(CreateRouteResponseSchema, { route }));
  vi.spyOn(accessClient, "auditAccess")
    .mockResolvedValueOnce(audit(false))
    .mockResolvedValue(audit(true));
  const expose = vi.spyOn(exposureClient, "expose").mockResolvedValue(
    create(ExposeResponseSchema, {
      publicUrl,
      lease: { ...lease, untilStopped: true, expiresAt: undefined },
    }),
  );
  renderWithProviders(<AccessFlow {...props} apps={[]} action="local" />);
  fireEvent.change(screen.getByPlaceholderText(en.remote.photoJournal), {
    target: { value: "Notes" },
  });
  const port = screen.getByLabelText(en.remote.port);
  fireEvent.change(port, { target: { value: "65536" } });
  await click("Check local app");
  expect(check).not.toHaveBeenCalled();
  fireEvent.change(port, { target: { value: "3000" } });
  await click("Check local app");
  await click("Choose connection");
  expect(check).toHaveBeenCalledWith({ port: 3000 });
  await click("I want a browser link");
  await click("Save and check policy");
  await screen.findByText(/^Allow editor$/);
  expect(save).toHaveBeenCalledWith(
    expect.objectContaining({
      enabled: false,
      source: RouteSource.EXTERNAL,
      serviceTarget: "http://127.0.0.1:3000",
      tier: Tier.LEASED,
    }),
  );
  await click("Never ends");
  await click("Allow and test");
  expect(expose).not.toHaveBeenCalled();
  await click("I understand access won’t expire.");
  await click("Allow and test");
  await screen.findByText(publicUrl);
  expect(expose).toHaveBeenCalledWith({
    scenario,
    untilStopped: true,
    requestedBy: "tunnel-manager",
    localOwnerId: "owner",
  });
  expect(phoneConfirmed(lease.id)).toBe(false);
  await click("I’ve opened the link");
  await click("Confirm remote test");
  await screen.findByText(en.remote.readyForYourNextTrip);
  expect(phoneConfirmed(lease.id)).toBe(true);
});
it("[REQ:DASH-002] rejects a past deadline and changes to a preset from now", async () => {
  const extend = vi
    .spyOn(exposureClient, "extendLease")
    .mockResolvedValue(create(ExtendLeaseResponseSchema, { lease }));
  renderWithProviders(<AccessFlow {...props} app={app} action="manage" />);
  await click("Change duration");
  fireEvent.change(screen.getByLabelText(/End on this computer/), {
    target: { value: "2000-01-01T12:00" },
  });
  await click("Save changes");
  expect(extend).not.toHaveBeenCalled();
  await screen.findByText(/Choose a valid future date/);
  await click("8 hours");
  await click("Save changes");
  expect(extend).toHaveBeenCalledWith({ leaseId: "grant", ttlSeconds: 28800n });
});
it("[REQ:DASH-002] stops only the selected managed address for an always-on app", async () => {
  const core = create(RouteSchema, {
    id: "route",
    updatedAt: timestampFromDate(new Date()),
    publicUrl,
    tier: Tier.CORE,
    enabled: true,
  });
  vi.spyOn(routesClient, "getRoute").mockResolvedValue(
    create(GetRouteResponseSchema, { route: core }),
  );
  const update = vi
    .spyOn(routesClient, "updateRoute")
    .mockResolvedValue(
      create(UpdateRouteResponseSchema, { route: { ...core, enabled: false } }),
    );
  vi.spyOn(configClient, "getDrift").mockResolvedValue(
    create(GetDriftResponseSchema, {
      entries: [
        { hostname: "other.example.org", state: OwnershipState.ORPHANED },
        { hostname, state: OwnershipState.ORPHANED },
      ],
    }),
  );
  const prune = vi
    .spyOn(configClient, "pruneIngress")
    .mockResolvedValue(create(PruneIngressResponseSchema, { pruned: true }));
  const verify = vi
    .spyOn(accessClient, "auditAccess")
    .mockResolvedValue(audit(false));
  await stop({ ...app, lease: undefined, route: core });
  expect(update).toHaveBeenCalledWith({ id: "route", enabled: false, expectedUpdatedAt: core.updatedAt });
  expect(prune).toHaveBeenCalledTimes(1);
  expect(prune).toHaveBeenCalledWith({ hostname });
  expect(verify).toHaveBeenCalled();
});
it("[REQ:DASH-002] refuses to prepare the address when a different app takes a local port", async () => {
  vi.spyOn(exposureClient, "checkLocalApp")
    .mockResolvedValueOnce(
      create(CheckLocalAppResponseSchema, { status: 200, ownerId: "initial" }),
    )
    .mockResolvedValueOnce(
      create(CheckLocalAppResponseSchema, {
        status: 200,
        ownerId: "different",
      }),
    );
  vi.spyOn(configClient, "getConfig").mockResolvedValue(
    create(GetConfigResponseSchema, { readiness: { syncReady: true } }),
  );
  const createAddress = vi.spyOn(routesClient, "createRoute");
  renderWithProviders(<AccessFlow {...props} apps={[]} action="local" />);
  fireEvent.change(screen.getByPlaceholderText(en.remote.photoJournal), {
    target: { value: "Notes" },
  });
  fireEvent.change(screen.getByLabelText(en.remote.port), {
    target: { value: "3000" },
  });
  await click("Check local app");
  await click("Choose connection");
  await click("I want a browser link");
  await click("Save and check policy");
  await screen.findByText(/app on this port changed/);
  expect(createAddress).not.toHaveBeenCalled();
});
it("[REQ:DASH-002] leaves a disabled address off when policy checks are inconclusive", async () => {
  vi.spyOn(configClient, "getConfig").mockResolvedValue(
    create(GetConfigResponseSchema, { readiness: { syncReady: true } }),
  );
  vi.spyOn(accessClient, "auditAccess").mockResolvedValue(
    create(AuditAccessResponseSchema, {
      findings: [
        { hostname, state: SignInState.NOT_KNOWN, detail: "No policy found" },
      ],
    }),
  );
  const expose = vi.spyOn(exposureClient, "expose");
  renderWithProviders(
    <AccessFlow
      {...props}
      action="begin"
      app={{ ...app, lease: undefined, active: false }}
    />,
  );
  await click("I want a browser link");
  await click("Save and check policy");
  await screen.findByText(/^No policy found$/);
  expect(expose).not.toHaveBeenCalled();
  expect(screen.queryByText(en.remote.allowAndTest)).toBeNull();
});

it("[REQ:DASH-002] never revokes a replacement lease when the inventory refreshes during confirmation", async () => {
  const revoke = vi.spyOn(exposureClient, "revokeLease");
  const update = vi.spyOn(routesClient, "updateRoute");
  const { rerender } = renderWithProviders(<AccessFlow {...props} action="end" app={app} />);
  const replacement = {
    ...app,
    lease: create(LeaseSchema, { ...lease, id: "replacement" }),
  };
  rerender(
    <AccessFlow {...props} action="end" app={app} apps={[replacement]} />,
  );
  await click("End access now");
  await screen.findByText(/Closure unconfirmed for Notes/);
  expect(revoke).not.toHaveBeenCalled();
  expect(update).not.toHaveBeenCalled();
});

it.each([
  { publicUrl: "https://another.example.org" },
  { tier: Tier.LEASED },
  { enabled: false },
  { localPort: 4900 },
  { updatedAt: timestampFromDate(new Date()) },
])(
  "[REQ:DASH-002] refuses a stale always-on stop after a route edit %o",
  async (change) => {
    const core = create(RouteSchema, {
      ...route,
      id: "same-id",
      tier: Tier.CORE,
      enabled: true,
    });
    vi.spyOn(routesClient, "getRoute").mockResolvedValue(
      create(GetRouteResponseSchema, { route: { ...core, ...change } }),
    );
    const update = vi.spyOn(routesClient, "updateRoute");
    const prune = vi.spyOn(configClient, "pruneIngress");
    const revoke = vi.spyOn(exposureClient, "revokeLease");
    await expect(
      stop({ ...app, lease: undefined, route: core }),
    ).rejects.toThrow(en.remote.checkThisAddressInDiagnostics);
    expect(update).not.toHaveBeenCalled();
    expect(prune).not.toHaveBeenCalled();
    expect(revoke).not.toHaveBeenCalled();
  },
);

it("[REQ:DASH-002] refuses a lease attached to a different route or an always-on address", async () => {
  const revoke = vi.spyOn(exposureClient, "revokeLease");
  const update = vi.spyOn(routesClient, "updateRoute");
  for (const change of [
    { leaseId: "different" },
    { tier: Tier.CORE },
    { scenario: "other" },
  ]) {
    await expect(
      stop({ ...app, route: create(RouteSchema, { ...route, ...change }) }),
    ).rejects.toThrow(en.remote.checkThisAddressInDiagnostics);
  }
  expect(revoke).not.toHaveBeenCalled();
  expect(update).not.toHaveBeenCalled();
});

it("[REQ:DASH-002] retries a closing grant by lease ID alone even when its local switch is off", async () => {
  const revoke = vi
    .spyOn(exposureClient, "revokeLease")
    .mockResolvedValue(create(RevokeLeaseResponseSchema, { retracted: true }));
  const update = vi.spyOn(routesClient, "updateRoute");
  const prune = vi.spyOn(configClient, "pruneIngress");
  await stop({
    ...app,
    lease: create(LeaseSchema, { ...lease, status: LeaseStatus.CLOSING }),
  });
  expect(revoke).toHaveBeenCalledWith({ leaseId: lease.id });
  expect(update).not.toHaveBeenCalled();
  expect(prune).not.toHaveBeenCalled();
});

it("[REQ:DASH-002] converts an off core route only on approval, without publishing", async () => {
  const core = create(RouteSchema, { ...route, tier: Tier.CORE, id: "saved", updatedAt: timestampFromDate(new Date()) });
  const read = vi
    .spyOn(routesClient, "getRoute")
    .mockResolvedValue(create(GetRouteResponseSchema, { route: core }));
  const update = vi.spyOn(routesClient, "updateRoute").mockResolvedValue(
    create(UpdateRouteResponseSchema, {
      route: {
        ...core,
        tier: Tier.LEASED,
        publicExposure: PublicExposure.DISABLED,
      },
    }),
  );
  const expose = vi.spyOn(exposureClient, "expose");
  renderWithProviders(
    <AccessFlow
      {...props}
      action="begin"
      app={{ ...app, active: false, lease: undefined, route: core }}
    />,
  );
  expect(read).not.toHaveBeenCalled();
  await click(en.remote.switchAction);
  expect(update).toHaveBeenCalledWith({
    id: "saved",
    expectedUpdatedAt: core.updatedAt,
    enabled: false,
    tier: Tier.LEASED,
    publicExposure: PublicExposure.DISABLED,
  });
  expect(expose).not.toHaveBeenCalled();
  expect(screen.getByText(en.remote.stayLocal)).toBeInTheDocument();
});
