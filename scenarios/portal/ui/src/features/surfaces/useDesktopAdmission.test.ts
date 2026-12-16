// provider-free-exception: Exercise the real desktop session store with isolated owner RPCs.
import { create } from "@bufbuild/protobuf";
import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { SurfaceKind, SurfaceRefSchema } from "@vrooli/proto-types/common/v1/surface_pb";
import { OwnerListAdmissionsResponseSchema, OwnerOpenResponseSchema, StopResponseSchema } from "@vrooli/proto-types/device-control/v1/desktop/desktop_pb";
import { ListResponseSchema } from "@vrooli/proto-types/portal/v1/surfaces/surfaces_pb";
import { desktopClient } from "../../api/desktop";
import { listSurfaces } from "../../api/surfaces";
import { DesktopSessionsProvider, useDesktopSession } from "./useDesktopSession";
import { useDesktopAdmission } from "./useDesktopAdmission";

vi.mock("../../api/surfaces", async original => ({ ...await original<typeof import("../../api/surfaces")>(), listSurfaces: vi.fn() }));
vi.mock("../../api/desktop", () => ({
  desktopClient: { listAdmissions: vi.fn(), open: vi.fn(), stop: vi.fn() },
  operatorHeaders: (token: string) => ({ Authorization: "Bearer " + token }),
}));
const ref = create(SurfaceRefSchema, { ownerScenario: "device-control", surfaceId: "desktop",
  target: { ownerScenario: "vrooli-bridge", resourceId: "office", hostNodeId: "office" } });
const catalog = (session = "2") => create(ListResponseSchema, { surfaces: [{
  ref, kind: SurfaceKind.DESKTOP, displayLabel: "Office", desktopSessionId: session,
}] });
const opened = (session = "2") => create(OwnerOpenResponseSchema, {
  session: { surface: ref, sessionId: "lease", desktopSessionId: session },
  control: true, expiresAt: { seconds: BigInt(Math.floor(Date.now() / 1000) + 120) },
});
beforeEach(() => {
  localStorage.clear();
  vi.resetAllMocks();
  vi.mocked(listSurfaces).mockResolvedValue(catalog());
  vi.mocked(desktopClient.listAdmissions).mockResolvedValue(create(OwnerListAdmissionsResponseSchema));
  vi.mocked(desktopClient.open).mockResolvedValue(opened());
  vi.mocked(desktopClient.stop).mockResolvedValue(create(StopResponseSchema));
});
afterEach(() => { cleanup(); vi.useRealTimers(); localStorage.clear(); });

async function setup() {
  const { result, rerender } = renderHook((scope: string) => ({
    ...useDesktopAdmission(scope, true), store: useDesktopSession().store,
  }), { initialProps: "chat", wrapper: DesktopSessionsProvider });
  await act(async () => {
    result.current.store.setAccount({ id: "owner", token: "operator", refresh: "", email: "", realm: "local", expires: Date.now() + 120000 });
    await result.current.store.recover();
  });
  const run = async (input: string, expected: string, speech = true, following = false) => {
    await act(async () => { expect(await result.current.route(input, speech, following)).toBe(expected); });
  };
  return { result, run, rerender };
}
const start = "Start desktop control.";
const confirm = "Confirm desktop control.";
it("opens once with owner identity and stops even when control is uncertain", async () => {
  const { result, run } = await setup();
  await run(start, "confirm");
  expect(result.current.request?.host).toBe("office");
  expect(desktopClient.open).not.toHaveBeenCalled();
  await run(confirm, "opened", true, true);
  expect(desktopClient.open).toHaveBeenCalledWith(expect.objectContaining({ surface: ref, control: true, ttlSeconds: 120 }),
    { headers: { Authorization: "Bearer operator" } });
  await run(confirm, "failed", true, true);
  expect(desktopClient.open).toHaveBeenCalledTimes(1);
  act(() => result.current.store.setUncertain(true, result.current.store.getSnapshot().active?.ref));
  await run("Stop desktop control", "stopped");
  expect(desktopClient.stop).toHaveBeenCalledOnce();
  expect(result.current.controlling).toBe(false);
});
it("rejects changed destinations, mixed inputs, stale chats, and expired confirmations", async () => {
  vi.useFakeTimers();
  const { run, rerender } = await setup();
  await run(start, "confirm");
  vi.mocked(listSurfaces).mockResolvedValueOnce(catalog("3"));
  await run(confirm, "failed", true, true);
  await run(start, "confirm");
  await run(confirm, "failed", false);
  await run(start, "confirm");
  await run(confirm, "failed");
  await run(start, "confirm");
  rerender("other");
  await run(confirm, "failed", true, true);
  await run(start, "confirm");
  act(() => { vi.advanceTimersByTime(15001); });
  await run(confirm, "failed", true, true);
  expect(desktopClient.open).not.toHaveBeenCalled();
});
it("refuses ambiguity and releases an unexpected session returned after approval", async () => {
  const { run } = await setup();
  const data = catalog();
  data.surfaces.push(...catalog("3").surfaces);
  vi.mocked(listSurfaces).mockResolvedValueOnce(data);
  await run(start, "unavailable", false);
  await run(start, "confirm", false);
  vi.mocked(desktopClient.open).mockResolvedValueOnce(opened("3"));
  await run(confirm, "failed", false);
  expect(desktopClient.stop).toHaveBeenCalledOnce();
});

it("rejects an incomplete owner inventory even when it contains one desktop", async () => {
  const { run } = await setup();
  const data = create(ListResponseSchema, {
    surfaces: catalog().surfaces,
    sources: [{ ownerScenario: "device-control", state: "partial" }],
  });
  vi.mocked(listSurfaces).mockResolvedValueOnce(data);
  await run(start, "unavailable");
  expect(desktopClient.open).not.toHaveBeenCalled();
});
