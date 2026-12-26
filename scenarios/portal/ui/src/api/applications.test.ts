import { Code, ConnectError } from "@connectrpc/connect";
import { create } from "@bufbuild/protobuf";
import { ApplicationLifecycleAction, ApplicationSchema, ApplicationLifecycleResponseSchema, ResolveApplicationResponseSchema } from "@vrooli/proto-types/portal/v1/surfaces/surfaces_pb";
import { beforeEach, expect, it, vi } from "vitest";
import { ApplicationStartAuthenticationError, ApplicationTargetUnavailableError, InvalidApplicationTargetError, resolveApplication, startApplication, validateApplicationTarget } from "./applications";

const catalog = vi.hoisted(() => ({
  listApplications: vi.fn(),
  resolveApplication: vi.fn(),
  act: vi.fn(),
}));

vi.mock("@connectrpc/connect", async importOriginal => {
  const actual = await importOriginal<typeof import("@connectrpc/connect")>();
  return { ...actual, createClient: () => catalog };
});
vi.mock("./client", () => ({ transport: {} }));

beforeEach(() => {
  catalog.resolveApplication.mockReset();
  catalog.act.mockReset();
});

it("starts a stopped catalog entry through the operator-authorized owner action", async () => {
  const notes = create(ApplicationSchema, { scenario: "notes", label: "Notes", runtimeState: "running" });
  catalog.act.mockResolvedValue(create(ApplicationLifecycleResponseSchema, { application: notes, outcome: "completed" }));
  const signal = new AbortController().signal;

  await expect(startApplication("notes", { actor: "operator", signal, account: { token: "operator-token", expires: Date.now() + 60_000 } }))
    .resolves.toEqual({ application: notes, outcome: "completed" });
  expect(catalog.act).toHaveBeenCalledWith(
    { scenario: "notes", action: ApplicationLifecycleAction.START },
    { headers: { Authorization: "Bearer operator-token" }, signal, timeoutMs: 180_000 },
  );
});

it("does not dispatch a lifecycle action without current operator account access", async () => {
  await expect(startApplication("notes")).rejects.toBeInstanceOf(ApplicationStartAuthenticationError);
  await expect(startApplication("notes", { actor: "operator", signal: new AbortController().signal, account: { token: "expired", expires: Date.now() - 1 } }))
    .rejects.toBeInstanceOf(ApplicationStartAuthenticationError);
  expect(catalog.act).not.toHaveBeenCalled();
});

it("returns a typed target only for the requested owner origin and selected live instance", async () => {
  const notes = create(ApplicationSchema, { scenario: "notes", label: "Notes", runtimeState: "running" });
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
  const notes = create(ApplicationSchema, { scenario: "notes", label: "Notes", runtimeState: "running" });
  catalog.resolveApplication.mockResolvedValue(create(ResolveApplicationResponseSchema, { application: notes, url: "/apps/notes/proxy/", instanceVariant: "auto" }));
  await expect(resolveApplication("notes", undefined, "gateway", "auto")).resolves.toEqual({ application: notes, url: "/apps/notes/proxy/", variant: "auto", shadowAvailable: false });
  expect(catalog.resolveApplication).toHaveBeenCalledWith({ scenario: "notes", useGateway: true, instanceVariant: "auto" }, expect.any(Object));
});

it("reuses the catalog URL policy for routed direct and gateway targets", () => {
  const notes = create(ApplicationSchema, { scenario: "notes", label: "Notes", runtimeState: "running" });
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
  const application = create(ApplicationSchema, { scenario: returnedScenario, label: "App", runtimeState: "running" });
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
