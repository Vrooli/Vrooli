import { describe, expect, it } from "vitest";

import { applyFieldDefaults, mountingPlan } from "./story-mounting";

describe("mountingPlan", () => {
  const harness = { harness: { export: "Showcase" } };
  const specimen = { specimen: { export: "Table", module: "./story.tsx" } };

  it("mounts a story with a specimen only through its specimen, whatever args it also has", () => {
    // The regression: a story with both used to also mount the raw component with
    // its raw args, which crashes for components whose function-valued props the
    // specimen derives (DataTable columns: `column.accessor is not a function`).
    expect(
      mountingPlan({
        composition: specimen,
        args: { columns: [{ id: "name" }] },
      }),
    ).toBe("specimen");
  });

  it("lets a harness win over a specimen, as the preview harness does", () => {
    expect(mountingPlan({ composition: { ...harness, ...specimen } })).toBe(
      "harness",
    );
  });

  it("mounts a hook story through the hook fixture and an args-only story through the component", () => {
    expect(mountingPlan({ kind: "hook" })).toBe("hook");
    expect(mountingPlan({ kind: "component", args: { label: "x" } })).toBe(
      "component",
    );
    expect(mountingPlan({})).toBe("component");
  });

  it("keeps a specimen ahead of the hook fixture", () => {
    expect(mountingPlan({ kind: "hook", composition: specimen })).toBe(
      "specimen",
    );
  });
});

describe("applyFieldDefaults", () => {
  it("fills a default only where the story left the field absent", () => {
    const resolved = applyFieldDefaults({ label: "Given" }, [
      { path: "label", default: "Fallback" },
      { path: "density", default: "comfortable" },
    ]);
    expect(resolved).toEqual({ label: "Given", density: "comfortable" });
  });

  it("never overwrites an explicit value, including null and false", () => {
    const resolved = applyFieldDefaults({ note: null, open: false }, [
      { path: "note", default: "text" },
      { path: "open", default: true },
    ]);
    expect(resolved).toEqual({ note: null, open: false });
  });

  it("creates parents before nested defaults whatever the declaration order", () => {
    const resolved = applyFieldDefaults({}, [
      { path: "filter.mode.kind", default: "all" },
      { path: "filter", default: {} },
    ]);
    expect(resolved).toEqual({ filter: { mode: { kind: "all" } } });
  });

  it("refuses a default that would cross a non-object value, as the API does", () => {
    expect(() =>
      applyFieldDefaults({ filter: "none" }, [
        { path: "filter.mode", default: "all" },
      ]),
    ).toThrow(/crosses an explicit non-object/);
  });

  it("does not mutate the story's own args or share default objects between stories", () => {
    const args = { rows: [1] };
    const fields = [{ path: "options", default: { dense: true } }];
    const first = applyFieldDefaults(args, fields);
    const second = applyFieldDefaults(args, fields);
    (first.options as Record<string, unknown>).dense = false;
    expect(args).toEqual({ rows: [1] });
    expect((second.options as Record<string, unknown>).dense).toBe(true);
  });
});
