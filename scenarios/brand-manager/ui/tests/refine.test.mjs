import { test, expect } from "vitest";
import { createContext, runInContext } from "node:vm";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, resolve } from "node:path";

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
  runInContext(
    readFileSync(
      resolve(dirname(fileURLToPath(import.meta.url)), "../public/manual/refine.js"),
      "utf8",
    ),
    context,
  );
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
