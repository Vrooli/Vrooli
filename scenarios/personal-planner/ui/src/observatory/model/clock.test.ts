import { afterEach, describe, expect, it } from "vitest";
import { browserZone, isFreshUtc, workspaceZone } from "./clock";

const originalTz = process.env.TZ;

function setDeviceZone(zone: string) {
  process.env.TZ = zone;
}

afterEach(() => {
  if (originalTz === undefined) delete process.env.TZ;
  else process.env.TZ = originalTz;
});

describe("clock time zone resolution", () => {
  it("recognizes only the fresh revision-1 UTC placeholder as unset", () => {
    expect(isFreshUtc({ timezone: "UTC", revision: 1n })).toBe(true);
    expect(isFreshUtc({ timezone: "UTC", revision: 2n })).toBe(false);
    expect(isFreshUtc({ timezone: "America/New_York", revision: 1n })).toBe(false);
    expect(isFreshUtc(undefined)).toBe(false);
  });

  it("uses an explicit saved zone, and keeps an explicitly saved UTC as UTC", () => {
    setDeviceZone("America/New_York");
    expect(workspaceZone({ timezone: "Europe/Berlin", revision: 1n })).toBe("Europe/Berlin");
    expect(workspaceZone({ timezone: "Europe/Berlin", revision: 2n })).toBe("Europe/Berlin");
    expect(workspaceZone({ timezone: "UTC", revision: 2n })).toBe("UTC");
  });

  it("uses the device zone for the fresh UTC placeholder and when no setting exists", () => {
    setDeviceZone("America/New_York");
    expect(browserZone()).toBe("America/New_York");
    expect(workspaceZone({ timezone: "UTC", revision: 1n })).toBe("America/New_York");
    expect(workspaceZone(undefined)).toBe("America/New_York");
    expect(workspaceZone({ timezone: "", revision: 2n })).toBe("America/New_York");
  });
});
