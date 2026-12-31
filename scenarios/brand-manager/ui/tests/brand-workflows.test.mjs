import { test } from "vitest";
import { URL } from "node:url";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createContext, runInContext } from "node:vm";

// Load the actual classic scripts together, as main.ts does in the browser.
function studio(overrides = {}) {
  const brand = {
    id: "studio",
    name: "Studio",
    apps: [],
    st: "draft",
    ver: 0,
    hist: [],
    att: [],
    m: { src: "data:image/png;base64,...", whole: 1 },
  };
  const noop = () => {};
  const context = createContext({
    document: { addEventListener: noop },
    serializableModel: (x) => x,
    SV: { maker: "local" },
    scheduleSave: noop,
    A: {},
    V: {},
    B: [brand],
    cur: brand,
    R: { p: "library" },
    APP: {},
    ACT: { run: [], done: [] },
    structuredClone,
    keep: noop,
    closeD: noop,
    draw: noop,
    say: noop,
    doneNeed: noop,
    flushWorkspace: noop,
    refreshCatalog: noop,
    pl: noop,
    shell: noop,
    look: (b) => b.m,
    ...overrides,
  });
  context.by = (id) => context.B.find((b) => b.id === id);
  for (const file of ["brand", "guide", "places", "versions", "delivery", "alerts", "ideas", "generation", "controls", "bench", "handles", "layers", "presentation", "checks"]) {
    runInContext(
      readFileSync(
        new URL("../public/manual/" + file + ".js", import.meta.url),
        "utf8",
      ),
      context,
      { filename: file + ".js" },
    );
  }
  return context;
}

test("a failed workspace write leaves the draft and version number intact", async () => {
  const ui = studio({
    flushWorkspace() {
      throw Error("Conflict");
    },
  });
  await assert.rejects(
    ui.approveBrand(ui.cur, "Initial", { approvedIcon: "png" }),
    /Conflict/,
  );
  assert.equal(ui.cur.st, "draft");
  assert.equal(ui.cur.ver, 0);
  assert.equal(ui.cur.hist.length, 0);
  assert.equal(ui.cur.approvedIcon, undefined);
});

test("restore loads the requested version without losing later ideas or app associations", async () => {
  const ui = studio({
    api: async (path) => {
      assert.equal(path, "/workspace/brands/studio/versions/1");
      return {
        name: "Earlier",
        m: { src: "earlier" },
        att: [{ k: "one", s: "P" }],
      };
    },
  });
  const b = ui.cur;
  Object.assign(b, {
    ver: 3,
    st: "approved",
    apps: ["site"],
    att: [
      { k: "one", s: "S" },
      { k: "three", s: "P" },
    ],
  });
  await ui.A.rest("1");
  assert.equal(b.m.src, "earlier");
  assert.equal(b.name, "Earlier");
  assert.equal(b.ver, 3);
  assert.equal(b.st, "draft");
  assert.deepEqual(b.apps, ["site"]);
  assert.deepEqual(
    b.att.map((x) => x.s),
    ["P", "S"],
  );
});

test("checks reflect scanned files even with an approved version in the library", () => {
  const ui = studio();
  ui.cur.ver = 9;
  ui.cur.apps = ["site"];
  const app = {
    s: "site",
    answers: {
      icon: { k: "b", t: "Icon missing" },
      name: { k: "w", t: "Wrong name" },
    },
  };
  assert.deepEqual([...runInContext("issues", ui)(app)], ["icon", "name"]);
  assert.equal(ui.ans(app, "tab").k, "q");
});

test("fix confirmation refuses to overwrite a changed preview", async () => {
  const calls = [];
  const ui = studio({
    api: async (path, { body }) => {
      calls.push([path, body.apply]);
      return {
        candidates: [
          { path: "index.html", before: "v" + calls.length, after: "correct" },
        ],
      };
    },
    dlg() {},
    $: () => ({ isConnected: true }),
    Dg: () => ({ open: true }),
    esc: String,
  });
  await ui.previewFix(
    [{ s: "site", n: "Site", answers: { name: { k: "w", fixable: true } } }],
    ["name"],
  );
  await ui.A.acceptFix(null, {});
  assert.deepEqual(calls, [
    ["/catalog/site/fix", false],
    ["/catalog/site/fix", false],
  ]);
});

test("logo generation batches locally and keeps every returned direction and its model", async () => {
  let n = 0;
  const ui = studio({
    api: async (path, options) => {
      assert.equal(
        path,
        "/vrooli.brand_manager.v1.candidates.CandidatesService/ExploreCandidates",
      );
      const body = options.body;
      assert.equal(body.brandId, "legacy");
      assert.equal(body.fallbackPolicy, "local_only");
      assert.equal(body.styleReferenceAssetId, "ref");
      assert.ok(body.variations <= 4);
      return {
        candidates: Array.from({ length: body.variations }, () => ({
          id: "idea" + ++n,
          model: "local",
        })),
      };
    },
  });
  ui.cur.legacyId = "legacy";
  await ui.generateIdeas(ui.cur, "Tide pools", 6, { assetId: "ref" });
  assert.equal(ui.cur.att.length, 6);
  assert.ok(ui.cur.att.every((x) => x.model === "local"));
  assert.equal(ui.ACT.run.length, 0);
  assert.equal(ui.ACT.done[0][3], "round");
});

test("applying a draft previews without approving, then saves a flat version before delivery", async () => {
  const calls = [];
  const ui = studio({
    APP: { site: { s: "site", n: "Site", t: ["web"] } },
    api: async (path, { body }) => {
      assert.equal(path, "/delivery");
      calls.push(body.preview ? "preview" : "apply");
      assert.equal(body.version, 1);
      assert.equal(body.icon, "flat");
      return { files: ["ui/icon.png"] };
    },
    flushWorkspace: async () => calls.push("save"),
    refreshCatalog: async () => calls.push("refresh"),
    Engine: { mk: () => ({ toDataURL: () => "flat" }) },
    drawAny: async () => {},
    dlg() {},
    $: () => ({ isConnected: true }),
    Dg: () => ({ open: true }),
    esc: String,
    cap: String,
    icon: () => "<canvas></canvas>",
  });
  await ui.deliverBrands([{ b: ui.cur, scenario: "site" }]);
  assert.deepEqual(calls, ["preview"]);
  assert.equal(ui.cur.ver, 0);
  await ui.A.useGo(null, {});
  assert.deepEqual(calls, ["preview", "save", "apply", "save", "refresh"]);
  assert.equal(ui.cur.approvedIcon, "flat");
  assert.equal(ui.cur.st, "live");
  assert.deepEqual(ui.cur.apps, ["site"]);
});

test("editing an approved guide replaces the update action without losing focus", () => {
  const primary = { dataset: { a: "updApp" } };
  const ui = studio({
    $: (selector) => (selector.includes(".go") ? primary : {}),
  });
  ui.cur.st = "live";
  runInContext("mark(cur)", ui);
  assert.equal(ui.cur.st, "draft");
  assert.equal(primary.dataset.a, "approve");
  assert.equal(primary.textContent, "Approve");
});
test("review blocks app delivery if the reviewer is offline", async () => {
  const calls = [];
  const ui = studio({
    SV: { second: true },
    APP: { site: { s: "site", n: "Site", t: ["web"] } },
    api: async (path, options) => {
      calls.push(path);
      if (path.endsWith("/review")) throw Error("offline");
      return { files: ["app.html"] };
    },
    serialize: JSON.stringify,
    Engine: { mk: () => ({ toDataURL: () => "flat" }) },
    drawAny: async () => {},
    dlg() {},
    $: () => ({ isConnected: true }),
    Dg: () => ({ open: true }),
    esc: String,
  });
  await ui.deliverBrands([{ b: ui.cur, scenario: "site" }]);
  assert.deepEqual(calls, ["/delivery", "/workspace/brands/studio/review"]);
  assert.equal(ui.cur.ver, 0);
  assert.equal(ui.cur.st, "draft");
});

function drawingStudio(maker, limitCents = 1000) {
  const calls = [];
  const dialog = document.createElement("dialog");
  document.body.replaceChildren(dialog);
  const ui = studio({
    SV: { maker, wait: "5", ask: "0", letters: true, round: "4" },
    esc: String,
    Dg: () => dialog,
    $: (query, d) => d.querySelector(query),
    closeD() {
      dialog.open = false;
      dialog.dispatchEvent(new Event("close"));
    },
    dlg(title, opts) {
      dialog.open = true;
      dialog.innerHTML = opts.body;
      opts.after(dialog);
    },
    api: async (path, params) => {
      if (path === "/workspace/drawing")
        return {
          month: "2026-12",
          limitCents,
          perImageCents: 25,
          spentMicros: 0,
          committedCents: 0,
        };
      calls.push(params);
      if (!params.body.allowByok) throw Error("local model unavailable");
      return {
        candidates: Array.from({ length: params.body.variations }, (_, i) => ({
          id: String(i),
          assetId: "asset" + i,
          model: "mock",
        })),
      };
    },
  });
  return { ui, dialog, calls };
}
test("fallback asks for the actual remaining ceiling and only sends a paid request after consent", async () => {
  const { ui, dialog, calls } = drawingStudio("local");
  const done = ui.generateIdeas(ui.cur, "Clouds");
  await new Promise((resolve) => setTimeout(resolve, 0));
  assert.equal(calls.length, 1);
  assert.equal(calls[0].body.allowByok, false);
  assert.equal(calls[0].headers["X-Brand-Allow-Letters"], "0");
  const pay = dialog.querySelector("#paid-draw");
  assert.match(pay.textContent, /\$1\.00/);
  assert.ok(pay.disabled);
  dialog.querySelector("#cost-ok").click();
  pay.click();
  await done;
  assert.equal(calls.length, 2);
  assert.equal(calls[1].body.allowByok, true);
  assert.equal(calls[1].body.fallbackPolicy, "cloud_allowed");
  assert.equal(ui.cur.att.length, 4);
});
test("paid first cannot overspend or submit a cancelled round", async () => {
  for (const limit of [25, 100]) {
    const { ui, dialog, calls } = drawingStudio("paid", limit);
    const done = ui.generateIdeas(ui.cur, "Clouds");
    await new Promise((resolve) => setTimeout(resolve, 0));
    assert.equal(Boolean(dialog.querySelector("#paid-draw")), limit >= 100);
    ui.closeD();
    await done;
    assert.equal(calls.length, 0);
  }
});
test("local only never offers a paid fallback and records the incomplete round", async () => {
  const { ui, dialog, calls } = drawingStudio("only");
  ui.SV.letters = false;
  await ui.generateIdeas(ui.cur, "Clouds");
  assert.equal(calls.length, 1);
  assert.equal(calls[0].headers["X-Brand-Allow-Letters"], "1");
  assert.equal(dialog.open, false);
  assert.equal(ui.ACT.done[0][3], "incomplete");
});
