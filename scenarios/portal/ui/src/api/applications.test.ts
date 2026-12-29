import { Code, ConnectError } from "@connectrpc/connect";
import { create } from "@bufbuild/protobuf";
import { ApplicationLifecycleAction, ApplicationSchema, ApplicationLifecycleResponseSchema, ApplicationState, ListApplicationsResponseSchema, ResolveApplicationResponseSchema } from "@vrooli/proto-types/portal/v1/surfaces/surfaces_pb";
import { beforeEach, expect, it, vi } from "vitest";
import { ApplicationNeedsGetError, ApplicationTargetUnavailableError, getPlan, InvalidApplicationTargetError, openApplicationTarget, resolveApplication, validateApplicationTarget, wakeApplication } from "./applications";

const catalog = vi.hoisted(() => ({
  listApplications: vi.fn(),
  resolveApplication: vi.fn(),
  act: vi.fn(),
  planApplication: vi.fn(),
}));

vi.mock("@connectrpc/connect", async importOriginal => {
  const actual = await importOriginal<typeof import("@connectrpc/connect")>();
  return { ...actual, createClient: () => catalog };
});
vi.mock("./client", () => ({ transport: {} }));

beforeEach(() => {
  catalog.planApplication.mockReset();
  catalog.resolveApplication.mockReset();
  catalog.act.mockReset();
  catalog.listApplications.mockReset();
});

const person = () => ({ actor: "operator", signal: new AbortController().signal, account: { token: "operator-token", expires: Date.now() + 60_000 } });

it("passes on the person's sign-in when there is one, and wakes without one", async () => {
  const notes = create(ApplicationSchema, { scenario: "notes", state: ApplicationState.ON });
  catalog.act.mockResolvedValue(create(ApplicationLifecycleResponseSchema, { application: notes, outcome: "completed" }));
  const access = person();
  const request = { scenario: "notes", action: ApplicationLifecycleAction.START };

  await wakeApplication("notes", access);
  expect(catalog.act).toHaveBeenLastCalledWith(request, { headers: { Authorization: "Bearer operator-token" }, signal: access.signal, timeoutMs: 180_000 });
  await wakeApplication("notes");
  expect(catalog.act).toHaveBeenLastCalledWith(request, { signal: undefined, timeoutMs: 180_000 });
  await wakeApplication("notes", { ...access, account: { token: "old", expires: Date.now() - 1 } });
  expect(catalog.act).toHaveBeenLastCalledWith(request, { signal: access.signal, timeoutMs: 180_000 });
});

it("takes the plan page from the library and puts it on Onboarding's address", async () => {
  catalog.planApplication.mockResolvedValue({ page: "/plan?wishes=abc" });
  catalog.resolveApplication.mockResolvedValue(create(ResolveApplicationResponseSchema, {
    application: create(ApplicationSchema, { scenario: "vrooli-onboarding" }), url: "http://localhost:4400/", instanceVariant: "live",
  }));
  await expect(getPlan("notes", new AbortController().signal)).resolves.toEqual({ url: "http://localhost:4400/plan?wishes=abc" });
  expect(catalog.planApplication).toHaveBeenCalledWith({ scenario: "notes" }, expect.anything());
  expect(catalog.act).not.toHaveBeenCalled();
});

it("gives the blocker and no page", async () => {
  catalog.planApplication.mockResolvedValue({ page: "/plan?wishes=abc", blocker: "There is not enough room." });
  await expect(getPlan("notes", new AbortController().signal)).resolves.toEqual({ blocker: "There is not enough room." });
  expect(catalog.resolveApplication).not.toHaveBeenCalled();
});

it.each(["", "/keys", "/plan?wishes=abc&target=foreign", "/plan?wishes=abc#details", "https://elsewhere.example/plan", "//elsewhere.example/plan"])("never follows a plan page to another place (%s)", async (page) => {
  catalog.planApplication.mockResolvedValue({ page });
  catalog.resolveApplication.mockResolvedValue(create(ResolveApplicationResponseSchema, {
    application: create(ApplicationSchema, { scenario: "vrooli-onboarding" }), url: "http://localhost:4400/", instanceVariant: "live",
  }));
  await expect(getPlan("notes", new AbortController().signal)).rejects.toBeInstanceOf(InvalidApplicationTargetError);
});

const asleep = () => {
  catalog.resolveApplication
    .mockRejectedValueOnce(new ConnectError("application is not running", Code.FailedPrecondition))
    .mockResolvedValue(create(ResolveApplicationResponseSchema, { application: create(ApplicationSchema, { scenario: "notes" }), url: "http://localhost:4301/", instanceVariant: "live" }));
};
const listed = (state: ApplicationState) => catalog.listApplications.mockResolvedValue(
  create(ListApplicationsResponseSchema, { applications: [create(ApplicationSchema, { scenario: "notes", state })] }),
);

it.each([ApplicationState.ASLEEP, ApplicationState.STOPPED])("opens a sleeping or stopped app by waking it (state %s)", async (state) => {
  asleep();
  listed(state);
  catalog.act.mockResolvedValue(create(ApplicationLifecycleResponseSchema, { application: create(ApplicationSchema, { scenario: "notes" }) }));
  const access = person();

  await expect(openApplicationTarget("notes", { signal: access.signal, access })).resolves.toHaveProperty("url", "http://localhost:4301/");
  expect(catalog.act).toHaveBeenCalledTimes(1);
});

it.each([ApplicationState.PUT_AWAY, ApplicationState.NOT_HERE])("never adds an app by opening it (state %s)", async (state) => {
  asleep();
  listed(state);
  const access = person();

  await expect(openApplicationTarget("notes", { signal: access.signal, access })).rejects.toBeInstanceOf(ApplicationNeedsGetError);
  expect(catalog.act).not.toHaveBeenCalled();
});

it("returns a typed target only for the requested owner origin and selected live instance", async () => {
  const notes = create(ApplicationSchema, { scenario: "notes", label: "Notes", state: ApplicationState.ON });
  catalog.resolveApplication.mockResolvedValue(create(ResolveApplicationResponseSchema, {
    application: notes,
    url: "http://localhost:4301/",
    instanceVariant: "live",
  }));
  const signal = new AbortController().signal;

  await expect(resolveApplication("notes", signal)).resolves.toEqual({
    application: notes,
    url: "http://localhost:4301/",
    variant: "live",
    shadowAvailable: false,
  });
  expect(catalog.resolveApplication).toHaveBeenCalledWith(
    { scenario: "notes", useGateway: false, instanceVariant: "live" },
    { signal, timeoutMs: 15_000 },
  );
});

it("keeps the legacy same-origin gateway contract exact when explicitly requested", async () => {
  const notes = create(ApplicationSchema, { scenario: "notes", label: "Notes", state: ApplicationState.ON });
  catalog.resolveApplication.mockResolvedValue(create(ResolveApplicationResponseSchema, { application: notes, url: "/apps/notes/proxy/", instanceVariant: "auto" }));
  await expect(resolveApplication("notes", undefined, "gateway", "auto")).resolves.toEqual({ application: notes, url: "/apps/notes/proxy/", variant: "auto", shadowAvailable: false });
  expect(catalog.resolveApplication).toHaveBeenCalledWith({ scenario: "notes", useGateway: true, instanceVariant: "auto" }, expect.any(Object));
});

it("reuses the catalog URL policy for routed direct and gateway targets", () => {
  const notes = create(ApplicationSchema, { scenario: "notes", label: "Notes", state: ApplicationState.ON });
  expect(validateApplicationTarget({ application: notes, url: "/apps/notes/proxy/" })).toEqual({
    target: { application: notes, url: "/apps/notes/proxy/" },
    url: "/apps/notes/proxy/",
    mode: "gateway",
  });
  expect(validateApplicationTarget({ application: notes, url: "http://localhost:4301/", variant: "live", shadowAvailable: false })).toEqual({
    target: { application: notes, url: "http://localhost:4301/", variant: "live", shadowAvailable: false },
    url: "http://localhost:4301/",
    mode: "direct",
  });
  expect(validateApplicationTarget({ application: notes, url: "https://untrusted.example/" })).toBeNull();
});

it.each([
  ["different scenario identity", "calendar", "http://localhost:4301/", "live", "live"],
  ["same-origin URL", "notes", "/apps/notes/proxy/", "auto", "live"],
  ["arbitrary external endpoint", "notes", "https://notes.example.test/", "live", "live"],
  ["credential-bearing owner URL", "notes", "http://user:pass@localhost:4301/", "live", "live"],
  ["wrong instance", "notes", "http://localhost:4301/", "shadow", "live"],
])("rejects a target with %s", async (_label, returnedScenario, url, returnedVariant, requestedVariant) => {
  const application = create(ApplicationSchema, { scenario: returnedScenario, label: "App", state: ApplicationState.ON });
  catalog.resolveApplication.mockResolvedValue(create(ResolveApplicationResponseSchema, { application, url, instanceVariant: returnedVariant }));

  await expect(resolveApplication("notes", undefined, "direct", requestedVariant as "live" | "shadow")).rejects.toBeInstanceOf(InvalidApplicationTargetError);
});

it("normalizes the catalog owner's failed-precondition availability response", async () => {
  catalog.resolveApplication.mockRejectedValue(new ConnectError("application is stopped", Code.FailedPrecondition));

  await expect(resolveApplication("notes")).rejects.toBeInstanceOf(ApplicationTargetUnavailableError);
  await expect(resolveApplication("notes")).rejects.toHaveProperty("scenario", "notes");
});

it.each([
  ["http://192.168.1.2:24965", "http://192.168.1.2:21233/", true],
  ["https://192.168.1.2:24965", "http://192.168.1.2:21233/", false],
  ["http://[fd00::2]:24965", "http://[fd00::2]:21233/", true],
  ["http://10.1.1.2:24965", "http://10.1.1.3:21233/", false],
  ["http://portal.local:24965", "http://localhost:21233/", false],
  ["https://portal.example.test", "https://notes.example.test/", true],
  ["https://portal.example.test", "http://notes.example.test/", false],
])("checks the invoking origin %s before accepting %s", (origin, url, accepted) => {
  vi.stubGlobal("location", new URL(origin));
  try {
    const application = create(ApplicationSchema, { scenario: "notes", label: "Notes" });
    expect(Boolean(validateApplicationTarget({ application, url }))).toBe(accepted);
  } finally {
    vi.unstubAllGlobals();
  }
});
