import { describe, expect, it } from "vitest";
import { networkAccessDetails, networkAccessLabel } from "./networkAccess";

describe("network access policy labels", () => {
  it("does not describe the legacy localhost value as loopback-only", () => {
    expect(networkAccessLabel("localhost")).toBe("Unrestricted network (legacy localhost)");
    expect(networkAccessDetails("localhost")).toContain("cannot enforce loopback-only");
  });

  it("distinguishes blocked network from unrestricted access", () => {
    expect(networkAccessLabel("none")).toBe("Blocked network");
    expect(networkAccessLabel("full")).toBe("Unrestricted network");
  });
});
