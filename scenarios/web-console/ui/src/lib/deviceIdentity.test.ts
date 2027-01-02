import { beforeEach, describe, expect, it, vi } from "vitest";
import { deviceIdentity, setDeviceLabel } from "./deviceIdentity";
describe("deviceIdentity", () => {
  beforeEach(() => localStorage.clear());
  it("keeps the generated identifier across reload-like reads", () => {
    const first = deviceIdentity();
    expect(deviceIdentity().id).toBe(first.id);
    setDeviceLabel("Desk");
    expect(deviceIdentity().label).toBe("Desk");
  });

  it("uses platform-independent labels and the random fallback when needed", () => {
    expect(deviceIdentity().label).toBe("Desktop");
    localStorage.clear();
    vi.stubGlobal("crypto", {});
    vi.stubGlobal("screen", { width: 500, height: 900 });
    vi.stubGlobal("navigator", { userAgent: "Android", maxTouchPoints: 5 });
    expect(deviceIdentity().label).toBe("Android phone");
    localStorage.clear();
    vi.stubGlobal("screen", { width: 1200, height: 800 });
    vi.stubGlobal("navigator", { userAgent: "iPad", maxTouchPoints: 5 });
    expect(deviceIdentity().label).toBe("Tablet");
    expect(deviceIdentity().deviceClass).toBe("tablet");
    vi.unstubAllGlobals();
  });

  it("keeps the default label aligned with the stable declared frame class", () => {
    vi.stubGlobal("screen", { width: 1024, height: 1366 });
    vi.stubGlobal("navigator", { userAgent: "Touch browser", maxTouchPoints: 5 });

    const identity = deviceIdentity();
    expect(identity.deviceClass).toBe("tablet");
    expect(identity.label).toBe("Tablet");

    // The editable label remains independent of the geometry contract.
    setDeviceLabel("Kitchen display");
    expect(deviceIdentity().label).toBe("Kitchen display");
    expect(deviceIdentity().deviceClass).toBe("tablet");
    vi.unstubAllGlobals();
  });

  it("does not classify a landscape touch laptop as a tablet", () => {
    // A 1080p touch laptop has a short edge under the tablet threshold, but its
    // landscape screen must still frame as a laptop, not a portrait tablet.
    vi.stubGlobal("screen", { width: 1920, height: 1080 });
    vi.stubGlobal("navigator", { userAgent: "Chrome", maxTouchPoints: 10 });
    expect(deviceIdentity().deviceClass).toBe("laptop");
    vi.unstubAllGlobals();
  });
});
