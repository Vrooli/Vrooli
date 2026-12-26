import { describe, expect, it } from "vitest";
import type { Device, DeviceTransport, OnboardingRung } from "../../api/deviceControl";
import { isLegacyWireless, situationFromDevice, situationFromReport, toneOf } from "./situation";

const rung = (id: string, status: string): OnboardingRung => ({ id, status, next_action: "" });
const transport = (overrides: Partial<DeviceTransport>): DeviceTransport => ({
  strategy_id: "android-adb",
  name: "usb",
  ...overrides,
});
const device = (transports: DeviceTransport[]): Device => ({
  id: "d",
  name: "d",
  kind: "physical",
  strategy_id: "android-adb",
  transport_kind: "adb",
  status: "available",
  transports,
});

describe("situationFromReport", () => {
  it("ignores empty and non-Android reports", () => {
    expect(situationFromReport(undefined)).toBeNull();
    expect(
      situationFromReport({
        kind: "ios",
        rungs: [rung("ios-xcuitest", "unavailable")],
        first_next_action: "",
      }),
    ).toBeNull();
  });

  it("is ready when wireless ADB is authorized", () => {
    const situation = situationFromReport({
      rungs: [
        rung("android-sdk", "available"),
        rung("usb-bus", "available"),
        rung("usb-debugging", "available"),
        rung("wireless-adb", "available"),
      ],
      first_next_action: "",
    });
    expect(situation?.id).toBe("ready");
    expect(situation?.tone).toBe("ready");
  });

  it("guides to pairing when a phone advertises wireless debugging but is not paired", () => {
    const situation = situationFromReport({
      rungs: [
        { id: "usb-bus", status: "unavailable", next_action: "" },
        { id: "usb-debugging", status: "unavailable", next_action: "" },
        { id: "wireless-adb", status: "unavailable", next_action: "", advertised: true },
      ],
      first_next_action: "",
    });
    expect(situation?.id).toBe("pair");
    expect(situation?.tone).toBe("attention");
  });

  it("asks for wireless when only USB debugging is authorized", () => {
    const situation = situationFromReport({
      rungs: [rung("usb-bus", "available"), rung("usb-debugging", "available"), rung("wireless-adb", "unavailable")],
      first_next_action: "",
    });
    expect(situation?.id).toBe("wirelessOff");
    expect(situation?.tone).toBe("attention");
  });

  it("asks the person to finish phone setup when the phone is only on the USB bus", () => {
    const situation = situationFromReport({
      rungs: [rung("usb-bus", "available"), rung("usb-debugging", "unavailable")],
      first_next_action: "",
    });
    expect(situation?.id).toBe("phoneSetup");
  });

  it("asks for a cable when nothing is visible", () => {
    const situation = situationFromReport({
      rungs: [rung("usb-bus", "unavailable"), rung("usb-debugging", "unavailable")],
      first_next_action: "",
    });
    expect(situation?.id).toBe("cable");
    expect(situation?.tone).toBe("blocked");
  });

  it("only reports missing tools when the sdk rung is explicitly unmet", () => {
    expect(
      situationFromReport({ rungs: [rung("android-sdk", "unavailable")], first_next_action: "" })?.id,
    ).toBe("tools");
    // A report that simply omits the sdk rung is not a missing-tools state.
    expect(
      situationFromReport({ rungs: [rung("usb-bus", "available")], first_next_action: "" })?.id,
    ).toBe("phoneSetup");
  });
});

describe("isLegacyWireless", () => {
  it("detects classic TCP ADB endpoints and ignores TLS or USB", () => {
    expect(isLegacyWireless(transport({ name: "wireless", endpoint: "192.168.1.9:5555" }))).toBe(true);
    expect(isLegacyWireless(transport({ name: "wireless", endpoint: "192.168.1.9:37123" }))).toBe(false);
    expect(isLegacyWireless(transport({ name: "usb", endpoint: "SERIAL" }))).toBe(false);
  });
});

describe("situationFromDevice", () => {
  it("returns null without a device", () => {
    expect(situationFromDevice({ availability: "ready" })).toBeNull();
  });

  it("asks for the cable when an offline legacy-wireless phone is unreachable", () => {
    const situation = situationFromDevice({
      availability: "offline",
      device: device([transport({ name: "wireless", endpoint: "192.168.1.9:5555", health: "unavailable" })]),
    });
    expect(situation?.id).toBe("replug");
    expect(situation?.tone).toBe("attention");
  });

  it("gives an unreachable phone actionable reconnect steps", () => {
    const situation = situationFromDevice({
      availability: "offline",
      device: device([transport({ name: "usb", endpoint: "SERIAL", health: "unavailable" })]),
    });
    expect(situation?.id).toBe("reconnect");
  });

  it("keeps the short offline note for non-phone devices", () => {
    const situation = situationFromDevice({
      availability: "offline",
      device: { ...device([transport({ name: "usb", endpoint: "SERIAL", health: "unavailable" })]), strategy_id: "android-tv-remote", transport_kind: "tv-remote" },
    });
    expect(situation?.id).toBe("offline");
  });

  it("is ready when a transport is available", () => {
    const situation = situationFromDevice({
      availability: "ready",
      device: device([transport({ name: "wireless", endpoint: "192.168.1.9:37123", health: "available" })]),
    });
    expect(situation?.id).toBe("ready");
  });

  it("flags a dropped legacy wireless link while still reachable over USB", () => {
    const situation = situationFromDevice({
      availability: "ready",
      device: device([
        transport({ name: "usb", endpoint: "SERIAL", health: "available" }),
        transport({ name: "wireless", endpoint: "192.168.1.9:5555", health: "unavailable" }),
      ]),
    });
    expect(situation?.id).toBe("wirelessOff");
  });
});

describe("toneOf", () => {
  it("maps situations to their tone", () => {
    expect(toneOf("ready")).toBe("ready");
    expect(toneOf("cable")).toBe("blocked");
    expect(toneOf("replug")).toBe("attention");
  });
});
