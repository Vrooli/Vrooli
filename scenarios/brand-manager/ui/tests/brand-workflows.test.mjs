import { test } from "vitest";
import assert from "node:assert/strict";
import { featureSource } from "../scripts/editor-module.mjs";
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
    saved: new Map(),
    managed: new Set(["studio"]),
    serialize: JSON.stringify,
    flushWorkspace: noop,
    refreshCatalog: noop,
    pl: noop,
    shell: noop,
    look: (b) => b.m,
    ...overrides,
  });
  context.by = (id) => context.B.find((b) => b.id === id);
  runInContext(
    featureSource([
      "brand/overview",
      "brand/guide-formats",
      "brand/guide",
      "brand/places",
      "brand/versions",
      "delivery/install",
      "delivery/recovery",
      "library/alerts",
      "ideas/ideas",
      "ideas/jobs",
      "ideas/preparation",
      "ideas/generation",
      "artwork/controls",
      "artwork/bench",
      "artwork/handles",
      "artwork/analysis",
      "artwork/layers",
      "artwork/presentation",
      "checks/outcomes",
      "checks/overview",
    ]),
    context,
  );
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
          assetId: "asset" + n,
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
      return { ...body, files: ["ui/icon.png"] };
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
  await ui.A.useGo(null, { isConnected: true });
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
      return { ...options.body, files: ["app.html"] };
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
      if (!params.body.allowByok)
        return { warnings: ["local model unavailable"] };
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

function releaseStudio(apply, overrides = {}) {
  const messages = [];
  const apps = ["first", "second", "last"];
  const ui = studio({
    APP: Object.fromEntries(apps.map((s) => [s, { s, n: s, t: ["web"] }])),
    api: async (_, { body }) => {
      const receipt = { ...body, files: ["ui/icon.png"] };
      return body.preview ? receipt : apply(receipt);
    },
    dlg(title, { body }) {
      messages.push(title + " " + body);
    },
    say(message) {
      messages.push(message);
    },
    $: () => ({ isConnected: true }),
    Dg: () => ({ open: true }),
    esc: String,
    cap: String,
    icon: () => "<canvas></canvas>",
    ...overrides,
  });
  Object.assign(ui.cur, { st: "approved", ver: 1, approvedIcon: "approved" });
  return {
    ui,
    messages,
    preview: () =>
      ui.deliverBrands(apps.map((scenario) => ({ b: ui.cur, scenario }))),
  };
}

test("a partial release preserves the failed target and refresh errors without touching later apps", async () => {
  const attempts = [];
  const { ui, messages, preview } = releaseStudio(
    (receipt) => {
      attempts.push(receipt.scenario);
      if (receipt.scenario === "second") throw Error("Destination changed");
      return receipt;
    },
    {
      refreshCatalog: async () => {
        throw Error("Catalog unavailable");
      },
    },
  );
  await preview();
  await ui.A.useGo(null, { isConnected: true });
  assert.deepEqual(attempts, ["first", "second"]);
  assert.deepEqual(ui.cur.apps, ["first"]);
  assert.match(
    messages.at(-1),
    /1 of 3 apps updated.*first.*second.*Destination changed.*Catalog unavailable/,
  );
});

test("a mismatched receipt cannot create a workspace assignment", async () => {
  const { ui, messages, preview } = releaseStudio((receipt) => ({
    ...receipt,
    version: 99,
  }));
  await preview();
  await ui.A.useGo(null, { isConnected: true });
  assert.deepEqual(ui.cur.apps, []);
  assert.match(messages.at(-1), /0 of 3 apps updated.*receipt/);
});

test("closing delivery during an install records its receipt and stops the next app", async () => {
  const button = { isConnected: true };
  const { ui, messages, preview } = releaseStudio((receipt) => {
    button.isConnected = false;
    return receipt;
  });
  await preview();
  await ui.A.useGo(null, button);
  assert.deepEqual(ui.cur.apps, ["first"]);
  assert.match(messages.at(-1), /Stopped before second/);
});

test("a workspace write failure after publishing keeps the assignment and names the applied app", async () => {
  const { ui, messages, preview } = releaseStudio((receipt) => receipt, {
    flushWorkspace: async () => {
      throw Error("Save conflict");
    },
  });
  await preview();
  await ui.A.useGo(null, { isConnected: true });
  assert.deepEqual(ui.cur.apps, ["first"]);
  assert.match(
    messages.at(-1),
    /1 of 3 apps updated.*first.*unsaved.*Save conflict/,
  );
});

test("a settings failure does not roll back an acknowledged approval", async () => {
  const ui = studio({
    flushWorkspace: async () => {
      ui.saved.set(ui.cur.id, ui.serialize(ui.cur));
      throw Error("Settings unavailable");
    },
  });
  await assert.rejects(
    ui.approveBrand(ui.cur, "Initial", { approvedIcon: "flat" }),
    /Version 1 approved.*Settings unavailable/,
  );
  assert.equal(ui.cur.ver, 1);
  assert.equal(ui.cur.st, "approved");
  assert.equal(ui.cur.hist.length, 1);
});

test("closing history during restore leaves the draft intact", async () => {
  const button = { isConnected: true, textContent: "Restore" };
  const ui = studio({
    api: async () => {
      assert.equal(button.disabled, true);
      button.isConnected = false;
      return { name: "Earlier" };
    },
  });
  await ui.A.rest("1", button);
  assert.equal(ui.cur.name, "Studio");
  assert.equal(button.textContent, "Restore");
  assert.equal(button.disabled, false);
});

test("an unreadable app cannot be detached as a local draft", async () => {
  const ui = studio({ APP: { site: { unavailable: "Catalog unavailable" } } });
  ui.cur.apps = ["site"];
  const button = { textContent: "Detach" };
  await assert.rejects(ui.A.takeGo("site", button), /Catalog unavailable/);
  assert.deepEqual(ui.cur.apps, ["site"]);
  assert.equal(button.disabled, false);
});

test("one review covers approval and delivery of the same proposal", async () => {
  const calls = [];
  const { ui } = releaseStudio(null, {
    api: async (path, { body }) => {
      calls.push(path);
      if (path.endsWith("/review")) return { text: "Clear brief" };
      return { ...body, files: ["app.html"] };
    },
    SV: { second: true },
    $: () => ({ isConnected: true, getAttribute: () => "true" }),
    bic: () => "",
  });
  Object.assign(ui.cur, { st: "draft", apps: ["first"] });
  ui.approvedArtwork = async () => ({ approvedIcon: "flat" });
  await ui.A.approve();
  await ui.A.approveGo(null, { isConnected: true });
  await ui.A.useGo(null, { isConnected: true });
  assert.deepEqual(calls, [
    "/workspace/brands/studio/review",
    "/delivery",
    "/delivery",
  ]);
  assert.equal(ui.cur.ver, 2);
});

test("lock evidence projects divergent assignments without mutating draft state", () => {
  const app = {
    s: "reader",
    n: "Reader",
    brand: "studio",
    version: 2,
    verifiedLock: true,
  };
  const ui = studio({ APP: { reader: app } });
  Object.assign(ui.cur, { apps: ["reader"], ver: 3, applied: { reader: 1 } });
  const before = JSON.stringify(ui.cur);
  const [gap] = ui.releaseGapsFor(ui.cur);
  assert.match(gap.text, /Reader has Studio version 2.*Studio version 1/);
  assert.equal(JSON.stringify(ui.cur), before);
  assert.equal(ui.releaseGap({ ...app, verifiedLock: false }), undefined);
  assert.equal(ui.releaseGap({ ...app, unavailable: "No access" }), undefined);
  assert.equal(ui.releaseGap({ ...app, version: 4 }), undefined);
  assert.equal(ui.releaseGap({ ...app, version: 1 }), undefined);
});

test("updating the library pin keeps a newer draft and every other app", async () => {
  const app = {
    s: "reader",
    n: "Reader",
    brand: "studio",
    version: 2,
    verifiedLock: true,
  };
  const requests = [];
  let writes = 0;
  const ui = studio({
    APP: { reader: app },
    api: async (path, params) => {
      assert.equal(params, undefined);
      requests.push(path);
      return path.startsWith("/catalog/") ? app : { id: "studio", ver: 2 };
    },
    Dg: () => ({ open: true }),
    go() {},
    flushWorkspace: async () => {
      writes++;
    },
  });
  Object.assign(ui.cur, {
    ver: 3,
    apps: ["elsewhere"],
    applied: { elsewhere: 3 },
    line: "New draft",
  });
  const old = {
    id: "other",
    name: "Other",
    st: "draft",
    apps: ["reader", "site"],
    applied: { reader: 1, site: 5 },
  };
  ui.B.push(old);
  ui.managed.add("other");
  await ui.A.repairLink("reader", {
    isConnected: true,
    dataset: { brand: "studio", version: "2" },
  });
  assert.deepEqual(requests, [
    "/catalog/reader",
    "/workspace/brands/studio/versions/2",
  ]);
  assert.equal(writes, 1);
  assert.equal(ui.cur.line, "New draft");
  assert.equal(ui.cur.st, "draft");
  assert.equal(ui.cur.inApp, 2);
  assert.deepEqual(ui.cur.applied, { elsewhere: 3, reader: 2 });
  assert.deepEqual(old.apps, ["site"]);
  assert.equal(old.inApp, 5);
  assert.equal(ui.releaseGap(app), undefined);
});

test("a changed release during confirmation leaves the library untouched", async () => {
  let warnings = [];
  let writes = 0;
  const ui = studio({
    api: async (path) =>
      path.startsWith("/catalog/")
        ? {
            s: "reader",
            n: "Reader",
            brand: "studio",
            version: 1,
            verifiedLock: true,
          }
        : { id: "studio", ver: 2 },
    flushWorkspace: async () => {
      writes++;
    },
    Dg: () => ({ open: true }),
    esc: String,
    dlg: (_, opts) => warnings.push(opts.body),
  });
  ui.cur.ver = 2;
  await ui.A.repairLink("reader", {
    isConnected: true,
    dataset: { brand: "studio", version: "2" },
  });
  assert.equal(writes, 0);
  assert.deepEqual(ui.cur.apps, []);
  assert.match(warnings[0], /changed/);
});

test("retrying a batch skips verified updates but includes a damaged receipt", async () => {
  const attempts = [];
  const { ui } = releaseStudio((receipt) => {
    attempts.push(receipt.scenario);
    return receipt;
  });
  Object.assign(ui.cur, {
    apps: ["first", "second", "last"],
    st: "live",
    applied: { first: 1, second: 0, last: 1 },
    inApp: 0,
  });
  Object.assign(ui.APP.first, {
    brand: "studio",
    version: 1,
    verifiedLock: true,
  });
  Object.assign(ui.APP.last, {
    brand: "studio",
    version: 1,
    verifiedLock: false,
  });
  await ui.A.updApp();
  await ui.A.useGo(null, { isConnected: true });
  assert.deepEqual(attempts, ["second", "last"]);
  assert.equal(ui.cur.inApp, 1);
});
