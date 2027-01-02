import { expect, it } from "vitest";
import { destination } from "./destinations";

it("keeps pre-preset directory listings accessible without overriding an explicit setup", () => {
  const local = {
    scenario: "system-monitor",
    id: "local",
    name: "Vega",
    version: 2,
    tiers: [2],
  };
  const dir = { package_id: "0123456789abcdef" };
  expect(destination(local)).toBe("desktop");
  expect(destination({ ...local, settings: { shops: { dir } } })).toBe(
    "plugin",
  );
  expect(
    destination({ ...local, settings: { shops: { dir, linux: {} } } }),
  ).toBeUndefined();
  expect(
    destination({
      ...local,
      settings: { delivery_target: "desktop", shops: { dir } },
    }),
  ).toBe("desktop");
});
