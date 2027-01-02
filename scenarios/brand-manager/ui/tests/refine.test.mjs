import { test, expect } from "vitest";
import { createContext, runInContext } from "node:vm";
import { featureSource } from "../scripts/editor-module.mjs";

function studio(fail = false) {
  const source = {
    k: "source",
    assetId: "file",
    s: "P",
    c: "Compass",
    origin: "GENERATED",
  };
  const brand = { id: "books", legacyId: "archived", att: [source] };
  const calls = [];
  const drafts = [];
  const context = createContext({
    A: {},
    ACT: { run: [], done: [] },
    SV: {},
    cur: brand,
    R: {},
    by: () => brand,
    closeD() {},
    say() {},
    shell() {},
    async flushWorkspace() {
      drafts.push(structuredClone(brand));
    },
    async api(path, { body }) {
      calls.push([path.split("/").at(-1), body]);
      if (path.endsWith("/UploadAsset")) return { asset: { id: "selection" } };
      if (fail) throw Error("Cannot draw");
      return {
        candidate: {
          id: "next",
          assetId: "output",
          origin: "CANDIDATE_ORIGIN_EDITED",
          mediaType: "image/png",
          concept: "Compass",
          parentId: "source",
          note: body.instruction,
        },
      };
    },
  });
  runInContext(featureSource(["ideas/jobs", "ideas/refine"]), context);
  return { source, brand, context, calls, drafts };
}

test.each([
  { instruction: "Wider strokes" },
  { removeBackground: true },
  { vectorize: {} },
])(
  "Refine keeps the original and persists an unselected child %j",
  async (action) => {
    const { context, source, brand, calls, drafts } = studio();
    await context.refineIdea(brand, source, action);
    expect(calls).toEqual([
      ["RefineCandidate", { candidateId: "source", ...action }],
    ]);
    expect(drafts.at(-1).att).toEqual([
      source,
      expect.objectContaining({
        parent: "source",
        k: "next",
        src: "api/v1/workspace/assets/output",
        s: "N",
      }),
    ]);
    expect(source.s).toBe("P");
    expect(context.ACT.run).toHaveLength(0);
  },
);

test("The PNG selection is owned by the archived brand and used as a mask", async () => {
  const { context, source, brand, calls } = studio();
  await context.refineIdea(brand, source, {
    mask: { toDataURL: () => "data:image/png;base64,AQID" },
  });
  expect(calls).toEqual([
    [
      "UploadAsset",
      expect.objectContaining({
        brandId: "archived",
        mimeType: "image/png",
        content: "AQID",
      }),
    ],
    ["RefineCandidate", { candidateId: "source", maskAssetId: "selection" }],
  ]);
});

test("An unavailable editor never invents a child and releases the retry guard", async () => {
  const { context, source, brand } = studio(true);
  for (let i = 0; i < 2; i++)
    await expect(
      context.refineIdea(brand, source, { removeBackground: true }),
    ).rejects.toThrow("Cannot draw");
  expect(brand.att).toEqual([source]);
  expect(context.ACT.run).toHaveLength(0);
});

test("a failed draft write preserves the result and reports an incomplete change", async () => {
  const { context, source, brand } = studio();
  let writes = 0;
  context.flushWorkspace = async () => {
    if (++writes === 2) throw Error("Revision conflict");
  };
  await expect(
    context.refineIdea(brand, source, { vectorize: {} }),
  ).rejects.toThrow(/Revision conflict/);
  expect(brand.att[1].parent).toBe(source.k);
  expect(context.ACT.done[0][3]).toBe("incomplete");
  expect(context.ACT.done[0][0]).toMatch(/unsaved/i);
  expect(context.ACT.run).toHaveLength(0);
});

test("a late refinement cannot attach to a replacement source with the same key", async () => {
  const { context, source, brand } = studio();
  const call = context.api;
  context.api = async (...args) => {
    brand.att[0] = { ...source, assetId: "new-file" };
    return call(...args);
  };
  await expect(
    context.refineIdea(brand, source, { vectorize: {} }),
  ).rejects.toThrow(/source idea/i);
  expect(brand.att).toHaveLength(1);
  expect(context.ACT.run).toHaveLength(0);
});

test("identical imported keys on different brands can be refined independently", async () => {
  const { context, source, brand } = studio();
  const other = { id: "shops", att: [{ ...source }] };
  context.by = (id) => (id === brand.id ? brand : other);
  await Promise.all([
    context.refineIdea(brand, source, { vectorize: {} }),
    context.refineIdea(other, other.att[0], { vectorize: {} }),
  ]);
  expect(context.ACT.done.map((event) => event[2]).sort()).toEqual([
    "books",
    "shops",
  ]);
  expect(context.ACT.run).toHaveLength(0);
});

test("a later instruction remains editable when an earlier change finishes", async () => {
  const { context, source, brand } = studio();
  context.R = { mode: "explore", pick: source.k };
  context.Dg = () => ({ open: false });
  context.$ = () => ({ value: "Try a warmer blue" });
  await context.refineIdea(brand, source, { instruction: "Thicker lines" });
  expect(context.R.pick).toBe(source.k);
  expect(brand.att).toHaveLength(2);
});

test("failed refinement re-enables the open form and reports the cause there", async () => {
  const { context, source, brand } = studio(true);
  const form = { isConnected: true, disabled: false };
  const output = {};
  context.Dg = () => ({ open: true });
  context.$ = () => output;
  const done = context.refineIdea(
    brand,
    source,
    { removeBackground: true },
    form,
  );
  expect(form.disabled).toBe(true);
  expect(output.textContent).toContain("Making a new idea");
  await done;
  expect(form.disabled).toBe(false);
  expect(output.textContent).toBe("Cannot draw");
  expect(context.ACT.done[0][3]).toBe("incomplete");
});
