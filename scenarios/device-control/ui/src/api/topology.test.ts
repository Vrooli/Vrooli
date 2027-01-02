import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import type { Device } from "./deviceControl";
import { hasDeclaredCapability, hasTransportKind, transportKindOf } from "./topology";

const device = (over: Partial<Device> = {}): Device => ({
  id: "target",
  name: "Target",
  kind: "physical",
  strategy_id: "opaque",
  status: "available",
  ...over,
});

describe("declared transport topology", () => {
  it("reads the device kind and transport rows without a strategy identifier", () => {
    expect(hasTransportKind(device({ transport_kind: "adb" }), "adb")).toBe(true);
    expect(
      hasTransportKind(
        device({ transports: [{ strategy_id: "opaque", name: "mdns", transport_kind: "cast" }] }),
        "cast",
      ),
    ).toBe(true);
    expect(transportKindOf(device({ transports: [{ strategy_id: "opaque", name: "usb", transport_kind: "adb" }] }))).toBe("adb");
    expect(hasTransportKind(device(), "adb")).toBe(false);
  });

  it("reads capabilities from the device or any transport declaration", () => {
    expect(
      hasDeclaredCapability(device({ capabilities: [{ name: "app-lifecycle", status: "available" }] }), "app-lifecycle"),
    ).toBe(true);
    expect(
      hasDeclaredCapability(
        device({
          transports: [
            {
              strategy_id: "opaque",
              name: "transport",
              capabilities: { "app-lifecycle": { name: "app-lifecycle", status: "available" } },
            },
          ],
        }),
        "app-lifecycle",
      ),
    ).toBe(true);
    expect(hasDeclaredCapability(device(), "app-lifecycle")).toBe(false);
  });

  it("keeps strategy identifiers out of production UI policy branches", () => {
    const root = join(process.cwd(), "src");
    const offenders: string[] = [];
    const visit = (dir: string) => {
      for (const entry of readdirSync(dir, { withFileTypes: true })) {
        const path = join(dir, entry.name);
        if (entry.isDirectory()) visit(path);
        else if (/\.(ts|tsx)$/.test(entry.name) && !/\.test\.(ts|tsx)$/.test(entry.name)) {
          const source = readFileSync(path, "utf8");
          if (/strategy_id\s*[!=]==?/.test(source)) offenders.push(path.slice(root.length + 1));
        }
      }
    };
    visit(root);
    expect(offenders).toEqual([]);
  });
});
