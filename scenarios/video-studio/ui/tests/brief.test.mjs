import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { webcrypto } from "node:crypto";
import vm from "node:vm";

function setup() {
  const context = {
    crypto: webcrypto,
    localStorage: {},
    registry: { Formats: [], Styles: [], Skills: [] },
    captionRecipes: {},
    works: [
      {
        title: "Sample",
        cuts: [{ id: "first" }, { id: "second", sha: "abcdef" }],
      },
    ],
    $: () => ({}),
    icon: () => "",
    esc: String,
    toast() {},
    page() {},
    loadCatalog() {},
  };
  context.window = context;
  vm.runInNewContext(
    readFileSync(new URL("../public/library.js", import.meta.url), "utf8"),
    context,
  );
  context.VL.input("goal", "Drive through the storm");
  return context;
}
test("saved study uses the selected version and identifies its own work in the prompt", async () => {
  const app = setup();
  app.VL.pick("Studies", 0, 0, 1);
  app.fetch = async (path, options) => {
    app.request = { path, ...options };
    return { ok: true, json: () => JSON.parse(options.body) };
  };
  await app.VL.create({ isConnected: true });
  assert.equal(app.request.path, "/api/v1/works");
  assert.equal(app.request.method, "POST");
  const work = JSON.parse(app.request.body);
  assert.equal(work.purpose, "supporting");
  assert.ok(work.summary.includes("WORK=" + work.id));
  assert.match(work.summary, /version second · SHA-256 prefix abcdef/);
  assert.doesNotMatch(work.summary, /video-studio create-work/);
  app.briefWorks = [work];
  assert.ok(app.briefCards("storm").includes(work.summary));
  assert.equal(app.briefCards("unrelated"), "");
  assert.equal(JSON.parse(app.localStorage.vsBrief2).goal, "");
});
test("creation failure leaves the draft ready to retry", async () => {
  const app = setup();
  app.fetch = async () => ({ ok: false, status: 503 });
  const button = {};
  await app.VL.create(button);
  assert.equal(button.disabled, false);
  assert.match(app.currentPrompt(), /Drive through the storm/);
});

test("game format joins kit reviews, references and current skill in a research brief", async () => {
  const app = setup();
  app.registry.Formats.push([
    "In This Town Roblox Skit",
    "in-this-town-roblox",
  ]);
  app.store = {
    "refs:Formats/In This Town Roblox Skit": [
      {
        url: "https://example.com/movie",
        title: "Acting",
        note: "Check gesture",
      },
    ],
  };
  app.evidenceRows = () => [
    { name: "Roblox", kind: "Kits", score: 1, note: "Rebuild" },
  ];
  for (const file of ["games", "entry"])
    vm.runInNewContext(
      readFileSync(
        new URL("../public/" + file + ".js", import.meta.url),
        "utf8",
      ),
      app,
    );
  const targets = JSON.parse(
    readFileSync(
      new URL("../../api/internal/server/targets.json", import.meta.url),
    ),
  );
  app.fetch = async () => ({ ok: true, json: async () => ({ targets }) });
  await app.Entry.load();
  app.VL.pick("Formats", 0);
  const actual = app.currentPrompt();
  assert.match(actual, /1\/5.*Rebuild/);
  assert.match(actual, /skill read video-studio-roblox/);
  assert.match(actual, /Check gesture/);
  for (const t of targets)
    assert.equal(
      actual.split(t.url).length,
      t.items.includes("Kits/Roblox") ? 2 : 1,
    );
  app.VL.input("Research", "Skip discovery");
  assert.doesNotMatch(app.currentPrompt(), /Check gesture|youtube\.com/);
});
