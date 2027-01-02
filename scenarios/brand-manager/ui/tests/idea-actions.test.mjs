import { expect, test, vi } from "vitest";
import { createContext, runInContext } from "node:vm";
import { featureSource } from "../scripts/editor-module.mjs";

function studio() {
  const brand = {
    id: "books",
    name: "Books",
    apps: [],
    cols: [],
    m: { src: "original" },
    att: [
      { k: "original", s: "P" },
      { k: "next", s: "N", src: "next" },
      { k: "last", s: "N", src: "last" },
    ],
  };
  const context = createContext({
    document,
    B: [brand],
    cur: brand,
    by: (id) => context.B.find((b) => b.id === id),
    R: { p: "brand", tab: "logo", mode: "explore", id: brand.id },
    V: {},
    A: {},
    ACT: { run: [], done: [] },
    SV: { clean: true },
    $: (s) => document.querySelector(s),
    Engine: {
      mk: () => ({
        width: 1,
        getContext: () => ({ drawImage() {} }),
        toDataURL: () => "picture",
      }),
      getSplit: async () => ({ pal: [] }),
    },
    URL: { createObjectURL: () => "blob:picture", revokeObjectURL: vi.fn() },
    Image: class {
      width = 1;
      height = 1;
      async decode() {}
    },
    K: () => [],
    keep: vi.fn(),
    draw: vi.fn(),
    go: vi.fn(),
    closeD: vi.fn(),
    say: vi.fn(),
    runAction: (fn) => fn(),
    brandDate: () => "2026-12-31",
    libraryID: () => "new",
    words: () => [],
    scheduleSave: vi.fn(),
    wholeModel: vi.fn(async ({ src }) => ({ src, bg: { kind: "none" } })),
  });
  runInContext(
    featureSource([
      "brand/overview",
      "ideas/ideas",
      "library/creation",
      "ideas/jobs",
      "ideas/preparation",
      "ideas/generation",
    ]),
    context,
  );
  return context;
}

test("an unreadable idea leaves the current logo, selection and undo history intact", async () => {
  const ui = studio();
  ui.wholeModel.mockRejectedValueOnce(Error("Picture unavailable"));
  await expect(ui.A.useA("next")).rejects.toThrow(/Picture unavailable/);
  expect(ui.cur.att.map((c) => c.s)).toEqual(["P", "N", "N"]);
  expect(ui.cur.m.src).toBe("original");
  expect(ui.R.mode).toBe("explore");
  expect(ui.keep).not.toHaveBeenCalled();
});

test("the last choice wins even if another logo finishes loading later", async () => {
  const ui = studio();
  let finish;
  ui.wholeModel.mockReturnValueOnce(
    new Promise((resolve) => {
      finish = resolve;
    }),
  );
  const first = ui.A.useA("next");
  await ui.A.useA("last");
  finish({ src: "next" });
  await first;
  expect(ui.cur.att.map((c) => c.s)).toEqual(["S", "N", "P"]);
  expect(ui.cur.m.src).toBe("last");
  expect(ui.keep).toHaveBeenCalledOnce();
});

test("Bring a logo adds to the existing brand, preserving its other ideas", async () => {
  const ui = studio();
  const input = document.createElement("input");
  Object.defineProperty(input, "files", {
    value: [new File(["png"], "import.png", { type: "image/png" })],
  });
  const create = vi.spyOn(document, "createElement").mockReturnValueOnce(input);
  try {
    ui.A.door2();
  } finally {
    create.mockRestore();
  }
  await input.onchange();
  expect(ui.B).toHaveLength(1);
  expect(ui.cur.m.src).toBe("picture");
  expect(ui.cur.att.map((c) => c.s)).toEqual(["S", "N", "N", "P"]);
  expect(ui.go).toHaveBeenCalledWith(
    "brand",
    expect.objectContaining({ id: "books", mode: "adjust" }),
  );
});

function drawing() {
  const ui = studio();
  Object.assign(ui, {
    SV: { maker: "only" },
    shell: vi.fn(),
    pl: (n) => n + " idea(s)",
    look: (b) => b.m,
    Dg: () => ({ open: false }),
    flushWorkspace: vi.fn(async () => {}),
    api: vi.fn(async (_path, { body }) => ({
      candidates: Array.from({ length: body.variations }, (_, i) => ({
        id: "c" + i,
        assetId: "a" + i,
      })),
    })),
  });
  return ui;
}

test("a drawing round keeps its ideas without pulling the user off the guide", async () => {
  const ui = drawing();
  const done = ui.generateIdeas(ui.cur, "Garden", 1);
  ui.R.tab = "guide";
  ui.R.mode = null;
  await done;
  expect(ui.cur.att.at(-1).assetId).toBe("a0");
  expect(ui.R).toMatchObject({ tab: "guide", mode: null });
});

test("a save failure never reports a saved or completed drawing round", async () => {
  const ui = drawing();
  ui.flushWorkspace
    .mockResolvedValueOnce()
    .mockRejectedValueOnce(Error("Conflict"));
  await ui.generateIdeas(ui.cur, "Garden", 1);
  expect(ui.cur.att.at(-1).assetId).toBe("a0");
  expect(ui.ACT.done[0][3]).toBe("incomplete");
  expect(ui.say.mock.lastCall[0]).toMatch(/Conflict/);
  expect(ui.say.mock.lastCall[0]).not.toMatch(/idea\(s\) saved/);
});

test("a batch with no image is rejected before changing the library", async () => {
  const ui = drawing();
  ui.api.mockResolvedValueOnce({ candidates: [{ id: "broken" }] });
  await ui.generateIdeas(ui.cur, "Garden", 1);
  expect(ui.cur.att).toHaveLength(3);
  expect(ui.ACT.done[0][3]).toBe("incomplete");
  expect(ui.say.mock.lastCall[0]).toMatch(/image/i);
});

test("a failed request with an unknown outcome never triggers a paid fallback", async () => {
  const ui = drawing();
  ui.SV.maker = "local";
  ui.api.mockRejectedValueOnce(
    Object.assign(Error("Connection lost"), { code: "network" }),
  );
  await ui.generateIdeas(ui.cur, "Garden", 1);
  expect(ui.api).toHaveBeenCalledOnce();
  expect(ui.ACT.done[0][0]).toContain("Connection lost");
});

test("stopping a long round keeps the active batch and skips the next request", async () => {
  const ui = drawing();
  let finish;
  ui.api.mockReturnValueOnce(
    new Promise((resolve) => {
      finish = resolve;
    }),
  );
  const done = ui.generateIdeas(ui.cur, "Garden", 6);
  await vi.waitFor(() => expect(ui.api).toHaveBeenCalledOnce());
  ui.A.stopRound(ui.cur.id);
  finish({
    candidates: Array.from({ length: 4 }, (_, i) => ({
      id: "c" + i,
      assetId: "a" + i,
    })),
  });
  await done;
  expect(ui.api).toHaveBeenCalledOnce();
  expect(ui.cur.att).toHaveLength(7);
  expect(ui.ACT.run).toHaveLength(0);
  expect(ui.ACT.done[0][3]).toBe("incomplete");
  expect(ui.ACT.done[0][0]).toMatch(/stopped/i);
});

test("Activity and the brand announce progress, then release the busy state", async () => {
  document.body.innerHTML =
    '<div id="drawingStatus" role="status" hidden></div>';
  const ui = drawing();
  const status = document.querySelector("#drawingStatus");
  let finish;
  ui.api.mockReturnValueOnce(
    new Promise((resolve) => {
      finish = resolve;
    }),
  );
  const done = ui.generateIdeas(ui.cur, "Garden", 1);
  expect(status.hidden).toBe(false);
  await vi.waitFor(() => expect(status.textContent).toMatch(/Drawing locally/));
  await expect(ui.generateIdeas(ui.cur, "Garden", 1)).rejects.toThrow(
    /already running/,
  );
  finish({ candidates: [{ id: "c", assetId: "asset" }] });
  await done;
  expect(ui.api).toHaveBeenCalledOnce();
  expect(status.hidden).toBe(true);
  expect(ui.ACT.run).toHaveLength(0);
  document.body.replaceChildren();
});

test("a site result is invalidated as soon as the address changes", async () => {
  const ui = studio();
  let finish;
  Object.assign(ui, {
    AbortController,
    I: String,
    esc: String,
    icon: () => "",
    paint: vi.fn(),
    api: vi.fn().mockReturnValueOnce(
      new Promise((resolve) => {
        finish = resolve;
      }),
    ),
  });
  ui.A.door("site");
  ui.V.new(document.body);
  const address = document.querySelector("#ns");
  address.value = "https://first.example";
  const result = ui.A.readSite();
  expect(document.querySelector('[role="status"]').textContent).toContain(
    "Reading",
  );
  address.value = "https://second.example";
  address.dispatchEvent(new Event("input"));
  expect(ui.api.mock.calls[0][1].signal.aborted).toBe(true);
  finish({ name: "First", url: "https://first.example" });
  await result;
  expect(document.querySelector("#so2").textContent).toBe("");
  expect(() => ui.A.startSite()).toThrow(/Read the website/);
  ui.api.mockRejectedValueOnce(Error("Site unavailable"));
  await ui.A.readSite();
  expect(document.querySelector('[role="alert"]').textContent).toBe(
    "Site unavailable",
  );
  document.body.replaceChildren();
});

test("invalid cost data prevents a paid request or a misleading confirmation", async () => {
  const ui = drawing();
  ui.SV.maker = "paid";
  ui.api.mockResolvedValueOnce({
    perImageCents: -1,
    committedCents: 0,
    spentMicros: 0,
    limitCents: 1000,
  });
  ui.dlg = vi.fn();
  await ui.generateIdeas(ui.cur, "Garden", 1);
  expect(ui.api).toHaveBeenCalledOnce();
  expect(ui.dlg).not.toHaveBeenCalled();
  expect(ui.ACT.done[0][0]).toMatch(/verify the drawing budget/);
  expect(ui.ACT.run).toHaveLength(0);
});

test("failed layer analysis keeps the logo usable and shows the incomplete comparison", async () => {
  const ui = drawing();
  ui.SV.clean = ui.SV.alike = true;
  ui.wholeModel.mockRejectedValueOnce(Error("Split failed"));
  ui.Engine.load = async () => {
    throw Error("Comparison failed");
  };
  await ui.generateIdeas(ui.cur, "Garden", 1);
  const idea = ui.cur.att.at(-1);
  expect(idea).toMatchObject({ splitFailed: true, comparisonIncomplete: true });
  await ui.A.useA(idea.k);
  expect(ui.cur.m).toEqual({ src: idea.src, whole: 1 });
  expect(ui.wholeModel).toHaveBeenCalledOnce();
});

test("name screening keeps local results and flags unavailable checks on the brand", async () => {
  const ui = studio();
  ui.SV.conflicts = [];
  Object.assign(ui, {
    esc: String,
    ck: String,
    Dg: () => ({ open: true }),
    dlg: (_, { body }) => {
      document.body.innerHTML = body;
    },
    api: vi.fn().mockRejectedValueOnce(Error("Lookup offline")),
  });
  await ui.A.nameChk(ui.cur);
  expect(ui.cur.nm.ok).toBe(false);
  expect(ui.cur.nm.t).toMatch(/could not finish/);
  expect(document.body.textContent).toContain("No other exact match");
  expect(document.body.textContent).toContain("Lookup offline");
  document.body.replaceChildren();
});

test("a layer requested for an old model stays in Ideas and leaves its replacement alone", async () => {
  const ui = drawing();
  ui.addLayer = vi.fn();
  const done = ui.generateIdeas(ui.cur, "Garden", 1, null, null, true);
  ui.cur.m = { src: "replacement" };
  await done;
  expect(ui.cur.att.at(-1).assetId).toBe("a0");
  expect(ui.addLayer).not.toHaveBeenCalled();
  expect(ui.cur.m.src).toBe("replacement");
});

test("a round cannot continue into an undone brand or a replacement with the same ID", async () => {
  const ui = drawing();
  const original = ui.cur;
  ui.api.mockImplementationOnce(async () => {
    ui.B[0] = structuredClone(original);
    return { candidates: [{ id: "new", assetId: "new-file" }] };
  });
  await ui.generateIdeas(original, "Garden", 6);
  expect(ui.api).toHaveBeenCalledOnce();
  expect(ui.B[0].att).toHaveLength(3);
  expect(original.att).toHaveLength(3);
  expect(ui.ACT.done[0][3]).toBe("incomplete");
  expect(ui.ACT.done[0][0]).toContain("brand changed");
});

test("a newly typed instruction survives the completion of a drawing round", async () => {
  document.body.innerHTML = '<textarea id="ch"></textarea>';
  const ui = drawing();
  ui.R.pick = "next";
  const result = ui.generateIdeas(ui.cur, "Garden", 1);
  document.querySelector("#ch").value = "Please keep this note";
  await result;
  expect(ui.cur.att.at(-1).assetId).toBe("a0");
  expect(ui.R.pick).toBe("next");
  expect(ui.draw).not.toHaveBeenCalled();
  document.body.replaceChildren();
});
