import { renderWithProviders } from "../test-utils";
import { create } from "@bufbuild/protobuf";
import {
  act,
  cleanup,
  fireEvent,
  screen,
} from "@testing-library/react";
import {
  AuditAccessResponseSchema,
  AddressFindingSchema,
  SignInState,
} from "@vrooli/proto-types/tunnel-manager/v1/access/access_pb";
import {
  GetConfigResponseSchema,
  GetDriftResponseSchema,
  OwnershipState,
} from "@vrooli/proto-types/tunnel-manager/v1/config/config_pb";
import {
  CheckLocalAppResponseSchema,
  ExposeResponseSchema,
  RevokeLeaseResponseSchema,
} from "@vrooli/proto-types/tunnel-manager/v1/exposure/exposure_pb";
import {
  CreateRouteResponseSchema,
  GetRouteResponseSchema,
  RouteSchema,
  UpdateRouteResponseSchema,
} from "@vrooli/proto-types/tunnel-manager/v1/routes/routes_pb";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { accessClient } from "../api/access";
import { configClient } from "../api/config";
import { exposureClient, LeaseStatus } from "../api/exposure";
import { routesClient, PublicExposure, Tier } from "../api/routes";
import { setLocale } from "../i18n";
import en from "../i18n/locales/en.json";
import AccessFlow from "./AccessFlow";
import { allow, prepare, stop } from "./accessActions";
import type { Action, RemoteApp } from "./types";

const copy = en.remote;
const scenario = "photos";
const hostname = "photos.example.org";
const publicUrl = "https://" + hostname;
const route = create(RouteSchema, {
  id: "photos-address",
  tier: Tier.LEASED,
  scenario,
  publicUrl,
  localPort: 8000,
});
const app: RemoteApp = {
  id: scenario,
  name: "Photo Gallery",
  icon: "image",
  route,
  active: false,
};
const core = create(RouteSchema, { ...route, tier: Tier.CORE });
const state = SignInState.ASKS;

function show(action: Action, selected?: RemoteApp) {
  const props = {
    action,
    app: selected,
    apps: [app],
    go: vi.fn(),
    start: vi.fn(),
    add: vi.fn(),
    close: vi.fn(),
    refresh: vi.fn(() => Promise.resolve()),
  };
  renderWithProviders(<AccessFlow {...props} />);
  return props;
}
async function click(label: string) {
  const el = await screen.findByText(label);
  await act(async () => {
    fireEvent.click(el);
    await Promise.resolve();
  });
}
function enter(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
}
beforeEach(() => setLocale("en"));
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

it("[REQ:DASH-002] validates name and reserved addresses before contacting a local service", async () => {
  const check = vi
    .spyOn(exposureClient, "checkLocalApp")
    .mockResolvedValueOnce(create(CheckLocalAppResponseSchema, { status: 200 }))
    .mockResolvedValueOnce(
      create(CheckLocalAppResponseSchema, { status: 200, ownerId: "listener" }),
    );
  const createRoute = vi.spyOn(routesClient, "createRoute");
  const flow = show("local");
  enter(copy.port, "8000");
  for (const [name, error] of [
    ["...?", copy.useLettersSpacesNumbersDotsOr],
    ["photos", copy.thatNameOrAddressIsIn],
    ["PHOTO GALLERY", copy.thatNameOrAddressIsIn],
    ["Journal", copy.thatPortIsAlreadySavedManage],
  ] as const) {
    enter(copy.appName, name);
    await click(copy.checkLocalApp);
    expect(screen.getByText(error)).toBeInTheDocument();
  }
  expect(check).not.toHaveBeenCalled();
  enter(copy.port, "3000");
  await click(copy.checkLocalApp);
  expect(screen.getByText(copy.aWebPageRespondedButThis)).toBeInTheDocument();
  await click(copy.checkLocalApp);
  expect(screen.getByText(/http:\/\/127\.0\.0\.1:3000/)).toBeInTheDocument();
  fireEvent.click(screen.getByLabelText(copy.back));
  expect(screen.getByLabelText(copy.appName)).toHaveValue("Journal");
  expect(screen.getByLabelText(copy.port)).toHaveValue("3000");
  fireEvent.click(screen.getByLabelText(copy.back));
  expect(flow.add).toHaveBeenCalledOnce();
  expect(createRoute).not.toHaveBeenCalled();
});

it.each(["begin", "manage"] as const)(
  "[REQ:DASH-002] returns to the picker if %s lacks an app",
  async (action) => {
    const flow = show(action);
    await click(copy.chooseApp);
    expect(flow.add).toHaveBeenCalledOnce();
  },
);

it.each([
  { reason: "declared public", change: { declaredPublic: { hostname } } },
  { reason: "withdrawn", change: { closure: { hostname } } },
  {
    reason: "public path",
    change: { publicPath: { state: SignInState.OPEN } },
  },
  { reason: "already published", change: { published: true } },
  {
    reason: "open subpath",
    change: { setup: { state, openPaths: [{ path: "/other" }] } },
  },
  { reason: "wrong hostname", change: { hostname: "unrelated.example.org" } },
])(
  "[REQ:DASH-002] refuses review for a disabled route with $reason",
  async ({ change }) => {
    vi.spyOn(configClient, "getConfig").mockResolvedValue(
      create(GetConfigResponseSchema, { readiness: { syncReady: true } }),
    );
    const finding = create(AddressFindingSchema, {
      hostname,
      state,
      setup: { state },
      ...change,
    });
    vi.spyOn(accessClient, "auditAccess").mockResolvedValue(
      create(AuditAccessResponseSchema, { findings: [finding] }),
    );
    const expose = vi.spyOn(exposureClient, "expose");
    const flow = show("begin", app);
    await click(copy.iWantABrowserLink);
    await click(copy.saveAndCheckPolicy);
    expect(screen.queryByText(copy.allowAndTest)).toBeNull();
    await click(copy.diagnostics);
    expect(flow.go).toHaveBeenCalledWith("Diagnostics");
    expect(expose).not.toHaveBeenCalled();
  },
);

it.each([{ enabled: true }, { localPort: 8001 }, { leaseId: "new-session" }])(
  "[REQ:DASH-002] rechecks a disabled always-on route before conversion when it changes %o",
  async (change) => {
    vi.spyOn(routesClient, "getRoute").mockResolvedValue(
      create(GetRouteResponseSchema, { route: { ...core, ...change } }),
    );
    const update = vi.spyOn(routesClient, "updateRoute");
    show("begin", { ...app, route: core });
    await click(copy.switchAction);
    expect(
      screen.getByText(copy.checkThisAddressInDiagnostics),
    ).toBeInTheDocument();
    expect(update).not.toHaveBeenCalled();
  },
);

it("[REQ:DASH-002] rejects a conversion that leaves a public override", async () => {
  vi.spyOn(routesClient, "getRoute").mockResolvedValue(
    create(GetRouteResponseSchema, { route: core }),
  );
  vi.spyOn(routesClient, "updateRoute").mockResolvedValue(
    create(UpdateRouteResponseSchema, {
      route: { ...route, publicExposure: PublicExposure.ENABLED },
    }),
  );
  show("begin", { ...app, route: core });
  await click(copy.switchAction);
  expect(
    screen.getByText(copy.checkThisAddressInDiagnostics),
  ).toBeInTheDocument();
  expect(screen.queryByText(copy.iWantABrowserLink)).toBeNull();
});

it("[REQ:DASH-002] demands a disabled response before showing policy details", async () => {
  vi.spyOn(routesClient, "createRoute").mockResolvedValue(
    create(CreateRouteResponseSchema, { route: { ...route, enabled: true } }),
  );
  await expect(
    prepare({ ...app, route: undefined }, "", "example.org"),
  ).rejects.toThrow(copy.couldnTConfirmADisabledAddress);
});

it("[REQ:DASH-002] disallows a handoff when a grant response omits the lease", async () => {
  vi.spyOn(exposureClient, "expose").mockResolvedValue(
    create(ExposeResponseSchema, { publicUrl }),
  );
  await expect(allow(app, { ttlSeconds: 3600n })).rejects.toThrow(
    copy.noSessionReturnedReviewTheAddress,
  );
});

it("[REQ:DASH-002] withdraws the returned lease when the server changes the destination", async () => {
  vi.spyOn(exposureClient, "expose").mockResolvedValue(
    create(ExposeResponseSchema, {
      publicUrl: "https://different.example.org",
      lease: { id: "new", status: LeaseStatus.ACTIVE, scenario },
    }),
  );
  const revoke = vi
    .spyOn(exposureClient, "revokeLease")
    .mockResolvedValue(create(RevokeLeaseResponseSchema, { retracted: true }));
  await expect(allow(app, { ttlSeconds: 3600n })).rejects.toThrow(
    copy.theAddressChangedDuringSetup,
  );
  expect(revoke).toHaveBeenCalledWith({ leaseId: "new" });
});

it("[REQ:DASH-002] leaves unmanaged ingress intact and reports an unverified stop if an address remains published", async () => {
  const enabled = create(RouteSchema, { ...core, enabled: true });
  vi.spyOn(routesClient, "getRoute").mockResolvedValue(
    create(GetRouteResponseSchema, { route: enabled }),
  );
  vi.spyOn(routesClient, "updateRoute").mockResolvedValue(
    create(UpdateRouteResponseSchema, { route: core }),
  );
  vi.spyOn(configClient, "getDrift")
    .mockResolvedValueOnce(
      create(GetDriftResponseSchema, {
        entries: [{ hostname, state: OwnershipState.UNMANAGED }],
      }),
    )
    .mockResolvedValueOnce(create(GetDriftResponseSchema));
  vi.spyOn(accessClient, "auditAccess").mockResolvedValue(
    create(AuditAccessResponseSchema, {
      findings: [{ hostname, published: true }],
    }),
  );
  const prune = vi.spyOn(configClient, "pruneIngress");
  const active = { ...app, active: true, route: enabled };
  await expect(stop(active)).rejects.toThrow(
    copy.reviewThisAddressWithItsOwner,
  );
  await expect(stop(active)).rejects.toThrow(
    copy.remoteClosureIsStillUnconfirmed,
  );
  expect(prune).not.toHaveBeenCalled();
});
