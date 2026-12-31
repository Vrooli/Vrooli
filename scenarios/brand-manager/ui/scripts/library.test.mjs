import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
import { webcrypto } from "node:crypto";
import { expect, it } from "vitest";

// Run the browser scripts together so these tests exercise the actual action
// handlers. Provide the editor's dependencies without starting a scenario.
function library() {
  const f = (name) =>
    readFileSync(
      new URL("../public/manual/" + name + ".js", import.meta.url),
      "utf8",
    );
  const app = {
    B: [],
    A: {},
    V: {},
    S: { q: "", seg: "all", sort: "name" },
    ACT: { run: [], done: [], need: [] },
    FAM: {},
    APP: {},
    appsOf: () => [],
    HS: { v: "letters" },
    ORD: ["live", "draft", "none", "name"],
    structuredClone,
    crypto: webcrypto,
    window: {},
    matchMedia: () => ({ addEventListener() {} }),
    words: () => ({}),
    real: (s) => s,
    behind: (b) => b.inApp < b.ver,
    pl: (n, s) => n + " " + s,
    mkHouse: (b) => ({ t: b.name[0] }),
    houseCols: () => [],
    go() {},
    draw() {},
    keep() {},
    say() {},
    flushWorkspace: async () => {},
    closeD() {},
    $: () => ({ value: "" }),
    api: async () => [],
  };
  return runInNewContext(
    f("lib") + f("creation") + f("activity") +
      "\n" +
      f("settings") + f("preferences") +
      "\n({A,B,S,FAM,APP,ACT,SV,nameHits,vis,newBrand,joinFamily,pendingActivity, start(name){NW.name=name;A.mkBlank()}})",
    app,
  );
}

it("searches app titles independently of managed brand names and detects spelling variants", () => {
  const { newBrand, APP, S, nameHits, vis } = library();
  APP["app-id"] = { n: "Café Hub" };
  const b = newBrand({ name: "My brand", apps: ["app-id"] });
  S.q = "café";
  expect(vis()).toEqual([b]);
  expect(nameHits("Ｃａｆé-Hub")).toEqual([b]);
  expect(nameHits("My Brand", b)).toEqual([]);
});
it("starts independent drafts and only shows requests that are still pending", () => {
  const { B, start, SV, pendingActivity } = library();
  start("Example");
  start("Example");
  expect(B[0].id).not.toBe(B[1].id);
  expect(B[0].house.t).toBe("E");
  expect(B[0].ver).toBe(0);
  expect(pendingActivity()).toHaveLength(0);
  B[0].st = "review";
  expect(pendingActivity().map((row) => row.id)).toEqual([B[0].id]);
  SV.n_rev = false;
  expect(pendingActivity()).toHaveLength(0);
});
it("moves membership without sharing mutable settings between drafts", () => {
  const { newBrand, FAM, joinFamily } = library();
  const b = newBrand({ name: "East" });
  FAM.first = { ids: [] };
  FAM.second = { ids: [] };
  joinFamily(b, "first");
  joinFamily(b, "second");
  joinFamily(b, "second");
  expect(FAM.first.ids).toEqual([]);
  expect(FAM.second.ids).toEqual([b.id]);
  expect(b.fam).toBe("second");
});
