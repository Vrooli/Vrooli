import { act, renderHook } from "@testing-library/react";
import { create } from "@bufbuild/protobuf";
import { LaunchAppResponseSchema, ListDevicesResponseSchema } from "@vrooli/proto-types/device-control/v1/devices/devices_pb";
import { afterEach, expect, it, vi } from "vitest";
import { deviceApps, deviceAgent } from "../../api/deviceApps";
import { deviceCommand, useDeviceLaunch } from "./useDeviceLaunch";

const targets = [{ id: "android-tv:1", name: "SmartTV 4K" }, { id: "android-1", name: "moto_g_7_" }];
function setup() {
  const access = { signal: new AbortController().signal, actor: "user", account: { token: "account", expires: Date.now() + 120000 } };
  const list = vi.spyOn(deviceApps, "listDevices").mockResolvedValue(create(ListDevicesResponseSchema, { devices: targets }));
  const launch = vi.spyOn(deviceApps, "launchApp").mockResolvedValue(create(LaunchAppResponseSchema, {
    deviceId: targets[0]?.id, status: "foreground_verified", package: "com.player", foregroundPackage: "com.player",
  }));
  const { result, rerender } = renderHook(scope => useDeviceLaunch(scope, access, true), { initialProps: "one" });
  const say = (text: string, following = false, speech = true) => act(async () => { await result.current.route(text, speech, following); });
  return { list, launch, result, say, rerender };
}
afterEach(() => { vi.restoreAllMocks(); vi.useRealTimers(); });

it("preserves app identity and consumes the next spoken confirmation exactly once", async () => {
  const { launch, result, say } = setup();
  expect(deviceCommand("Open Web Console")).toBe(false);
  await say("Open com.Example.Player on Smart TV 4 K.");
  expect(result.current.request?.label).toBe("SmartTV 4K");
  expect(launch).not.toHaveBeenCalled();
  await say("Confirm app launch.", true);
  expect(launch).toHaveBeenCalledWith({ device: "id:android-tv:1", app: "com.Example.Player" }, expect.objectContaining({ headers: { Authorization: "Bearer account" } }));
  expect(result.current.status).toBe("deviceOpened");
  await say("Confirm app launch", true);
  expect(launch).toHaveBeenCalledOnce();
});

it("rejects ambiguous labels, channel changes, unrelated confirmations, chat changes and timeouts", async () => {
  vi.useFakeTimers();
  const { list, launch, result, say, rerender } = setup();
  const start = "Launch Settings on Moto G 7";
  const confirm = "Confirm app launch";
  list.mockResolvedValueOnce(create(ListDevicesResponseSchema, { devices: [...targets, { id: "other", name: "Moto G 7" }] }));
  await say(start);
  expect(result.current.status).toBe("deviceMissing");
  await say(start);
  expect(result.current.request?.id).toBe("android-1");
  await say(confirm, false, false);
  await say(start);
  await say(confirm);
  await say(start);
  rerender("two");
  await say(confirm, true);
  await say(start);
  act(() => { vi.advanceTimersByTime(15001); });
  await say(confirm, true);
  expect(launch).not.toHaveBeenCalled();
});

it("never treats a transport acknowledgement as foreground proof", async () => {
  const { launch, result, say } = setup();
  launch.mockResolvedValueOnce(create(LaunchAppResponseSchema, { deviceId: "android-1", status: "launched_unverified" }));
  await say("Open Settings on Moto G 7", false, false);
  await say("Confirm app launch", false, false);
  expect(result.current.status).toBe("deviceUnknown");
  expect(launch).toHaveBeenCalledOnce();
});

it("binds selection to its own confirmation, device and verified result", async () => {
  const { say, result, launch } = setup();
  const action = vi.spyOn(deviceAgent, "startAgent").mockResolvedValue({
    $typeName: "vrooli.device_control.v1.agents.StartAgentResponse",
    agent: { device_id: "android-1", goal_verified: true },
  });
  const command = "Select Library on Moto G 7";
  await say(command);
  await say("Confirm app launch", true);
  expect(action).not.toHaveBeenCalled();
  await say(command);
  await say("Confirm selection", true);
  expect(action).toHaveBeenCalledWith({ deviceId: "android-1", expectSelected: "Library" }, expect.anything());
  expect(result.current.status).toBe("deviceSelected");
  await say("Confirm selection", true);
  expect(action).toHaveBeenCalledTimes(1);
  expect(launch).not.toHaveBeenCalled();
});

it("reuses only a verified device and still asks before the next action", async () => {
  const { say, result, launch } = setup();
  await say("Open Player on SmartTV 4K");
  await say("Confirm app launch", true);
  await say("Select Library on it.");
  expect(result.current.request).toMatchObject({ selecting: true, app: "Library", id: targets[0]?.id, label: targets[0]?.name });
  expect(launch).toHaveBeenCalledTimes(1);
});

it.each(["timeout", "chat", "channel", "replacement", "failed", "cancel"])("clears device references on %s", async reason => {
  vi.useFakeTimers();
  const { say, result, rerender, launch, list } = setup();
  if (reason === "failed") launch.mockRejectedValueOnce(new Error("offline"));
  await say("Open Player on SmartTV 4K");
  await say("Confirm app launch", true);
  if (reason === "timeout") vi.advanceTimersByTime(61000);
  if (reason === "chat") rerender("two");
  if (reason === "cancel") act(() => result.current.cancel());
  if (reason === "replacement") list.mockResolvedValueOnce(create(ListDevicesResponseSchema, { devices: [{ ...targets[0], id: "replacement" }] }));
  await say("Open Player on that device", false, reason !== "channel");
  expect(result.current.request).toBeUndefined();
  expect(result.current.status).toBe("deviceMissing");
  expect(launch).toHaveBeenCalledTimes(1);
});
