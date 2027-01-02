import { runInNewContext } from "node:vm";
import { readFileSync } from "node:fs";
import { expect, it, vi } from "vitest";

function catalog() {
  const api = vi.fn();
  const D = { apps: [], catalogError: "" };
  const APP = {};
  const refresh = runInNewContext(
    readFileSync("src/features/workspace/catalog.js", "utf8") +
      "\nrefreshCatalog",
    { api, D, APP, WEB: [], A: {} },
  );
  return { api, refresh, D, APP };
}
const sample = { s: "sample", n: "Sample", k: "own" };

it("retains the last inspection on an incomplete catalog and clears the alert on recovery", async () => {
  const { api, refresh, D, APP } = catalog();
  api
    .mockResolvedValueOnce([sample])
    .mockResolvedValueOnce([{ s: "partial" }])
    .mockResolvedValueOnce([]);
  await refresh();
  await expect(refresh()).rejects.toThrow(/incomplete/);
  expect(APP).toEqual({ sample });
  expect(D.apps).toEqual([sample]);
  expect(D.catalogError).toContain("incomplete");
  await refresh();
  expect(APP).toEqual({});
  expect(D.catalogError).toBe("");
});

it("a late refresh cannot replace inspection results after a repair", async () => {
  const { api, refresh, D } = catalog();
  let finish: (rows: unknown[]) => void = () => {};
  api
    .mockReturnValueOnce(
      new Promise((resolve) => {
        finish = resolve;
      }),
    )
    .mockResolvedValueOnce([sample]);
  const stale = refresh();
  await refresh();
  finish([{ ...sample, k: "missing" }]);
  await stale;
  expect(D.apps).toEqual([sample]);
});

it("waits for validation of a superseding scan before allowing a dependent action", async () => {
  const { api, refresh } = catalog();
  api.mockResolvedValueOnce([sample]).mockResolvedValueOnce({});
  const results = await Promise.allSettled([refresh(), refresh()]);
  expect(results.map((r) => r.status)).toEqual(["rejected", "rejected"]);
});

it.each([
  [sample, sample],
  [{ ...sample, n: " " }],
  [{ ...sample, k: "new-status" }],
])("rejects ambiguous or unsupported catalog entries %j", async (...rows) => {
  const { api, refresh, APP } = catalog();
  api.mockResolvedValueOnce([sample]).mockResolvedValueOnce(rows);
  await refresh();
  await expect(refresh()).rejects.toThrow(/incomplete/);
  expect(APP).toEqual({ sample });
});
