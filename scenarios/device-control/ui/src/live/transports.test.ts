import { describe, it, expect } from "vitest";
import { iosSimulator, type Surface } from "../api/surfaces";
import { mediaOperations, propertyWritable } from "./transports";
import { keyCommand } from "./inputs";

const tv: Surface = {
  id: "screen",
  name: "TV",
  kind: "tv",
  availability: "ready",
  driver: "idle",
  capabilities: ["input", "key", "media", "property"],
  transports: { media: ["cast", "remote"], property: ["cast", "remote"], input: ["remote", "wireless"] },
  device: {
    id: "screen",
    name: "TV",
    kind: "physical",
    status: "available",
    strategy_id: "android-tv-remote",
    transports: [
      {
        name: "cast",
        strategy_id: "google-cast",
        operations: ["volume-set", "mute"],
        properties: [
          { name: "volume", value_type: "number", writable: true, state_domain: "receiver_volume" },
        ],
      },
      {
        name: "remote",
        strategy_id: "android-tv-remote",
        operations: ["play", "pause"],
        capabilities: {
          input: {
            name: "input",
            status: "available",
            input_steps: ["key", "text"],
            key_support: { mode: "exact", keys: ["DPAD_CENTER", "HOME", "BACK", "ENTER"], allows_numeric: true },
          },
        },
        properties: [
          { name: "volume", value_type: "number", writable: false, state_domain: "physical_output" },
        ],
      },
      {
        name: "wireless",
        strategy_id: "android-adb",
        operations: ["stop"],
        capabilities: {
          input: { name: "input", status: "available", input_steps: ["key", "text", "tap"], key_support: { mode: "any" } },
        },
      },
    ],
  },
};

describe("Observed controls on a merged device", () => {
  it("combines only admitted playback operations and narrows them for an explicit transport", () => {
    expect([...mediaOperations(tv)]).toEqual(["volume-set", "mute", "play", "pause"]);
    expect([...mediaOperations(tv, "cast")]).toEqual(["volume-set", "mute"]);
    expect([...mediaOperations(tv, "remote")]).toEqual(["play", "pause"]);
    expect(mediaOperations(tv, "wireless").size).toBe(0);
    expect(mediaOperations({ ...tv, capabilities: [] }).size).toBe(0);
  });
  it("does not infer physical volume control from receiver settings", () => {
    expect(propertyWritable(tv, "volume", undefined, "receiver_volume")).toBe(true);
    expect(propertyWritable(tv, "volume", undefined, "physical_output")).toBe(false);
    expect(propertyWritable(tv, "volume", "remote")).toBe(false);
    expect(propertyWritable({ ...tv, transports: {} }, "volume", "cast")).toBe(false);
  });
  it("does not send unsupported keys to an Android TV Remote", () => {
    expect(keyCommand(tv, "Tab", [], "remote")).toBeUndefined();
    expect(keyCommand(tv, "Delete")).toBeUndefined();
    expect(keyCommand(tv, "Tab", [], "wireless")).toEqual({ type: "key", key: "KEYCODE_TAB" });
    expect(keyCommand(tv, "Enter", [], "remote")).toEqual({ type: "key", key: "KEYCODE_DPAD_CENTER" });
  });
  it("recognizes a URL-only iOS Simulator without enabling Android controls", () => {
    const simulator: Surface = {
      ...tv,
      kind: "emulator",
      device: undefined,
      device_class: "ios-simulator",
      capabilities: ["frame", "navigate", "input", "record"],
    };
    expect(iosSimulator(simulator)).toBe(true);
    expect(keyCommand(simulator, "Enter")).toBeUndefined();
    expect(mediaOperations(simulator).size).toBe(0);
  });
});
