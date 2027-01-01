import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { webcrypto } from "node:crypto";
import vm from "node:vm";

function setup(localStorage = {}) {
  const craft = (name) => JSON.parse(readFileSync(
    new URL("../../../../templates/video/craft/" + name + ".json", import.meta.url),
  ));
  const nodes = {};
  const context = {
    crypto: webcrypto,
    localStorage,
    filmIdeas: {
      stories: craft("pipeline/style-dimensions").story_devices,
      joins: craft("reference/shots").joins.filter((item) => item.needs === "any"),
    },
    registry: { Formats: [], Styles: [], Skills: [] },
    captionRecipes: {},
    works: [
      {
        title: "Sample",
        cuts: [{ id: "first" }, { id: "second", sha: "abcdef" }],
      },
    ],
    $: (id) => (nodes[id] ??= { focus() {} }),
    icon: () => "",
    menu: () => "",
    rec: () => ({}),
    self: undefined, top: undefined,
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

test("a draw replays through reload and save without displacing choices", async () => {
  const app = setup();
  app.VL.input("Direction", "Strict");
  app.VL.input("Exploration", "Reinvent");
  app.VL.input("refs", "Keep the original pencil lines.");
  app.VL.input("Captions", "None");
  app.VL.input("Research", "Skip discovery");
  const before = app.currentPrompt();
  assert.doesNotMatch(before, /Optional library idea|discovers the decisive fact/);
  app.VL.seed({ value: "29" });
  const preview = app.currentPrompt();
  assert.match(preview, /Reinvent —/);
  assert.match(preview, /Optional library idea — Quiet observation/);
  assert.match(preview, /Optional library idea — Shape match/);
  assert.match(preview, /--summary "\$NOTES".*--posture strict --seed 29 --ambition "\$AMBITION" --research none/);
  app.VL.roll();
  const changed = app.currentPrompt();
  assert.doesNotMatch(changed, /Quiet observation/);
  assert.match(changed, /Keep the original pencil lines/);
  assert.match(changed, /Captions — None/);
  app.VL.roll(true);
  assert.equal(app.currentPrompt(), before);
  app.VL.seed({ value: "29" });
  const restored = setup(app.localStorage);
  assert.equal(restored.currentPrompt(), preview);
  restored.fetch = async (_, options) => {
    restored.work = JSON.parse(options.body);
    return { ok: true, json: () => restored.work };
  };
  await restored.VL.create({});
  assert.equal(restored.work.purpose, "concept");
  const notes = (prompt) => prompt.split("DIRECTING NOTES\n")[1].split("\n\nBUILD AND SCREEN")[0];
  assert.equal(notes(restored.work.summary), notes(preview));
  assert.match(restored.work.summary, /--seed 29 /);
  assert.doesNotMatch(restored.currentPrompt(), /Quiet observation/);
});

test("creative range is independent from posture and controlled comparisons", () => {
  const app = setup();
  app.VL.input("Direction", "Open");
  app.VL.seed({ value: "29" });
  for (const choice of ["Refine", "Contrast", "Reinvent"]) {
    app.VL.input("Exploration", choice);
    const prompt = app.currentPrompt();
    assert.ok(prompt.includes(choice + " — "));
    assert.match(prompt, /--posture open --seed 29/);
  }
  const film = app.currentPrompt();
  app.VL.input("Compare", "Voice");
  const study = app.currentPrompt();
  assert.match(study, /Change only the selected comparison variable — Voice/);
  assert.doesNotMatch(study, /Reinvent|Quiet observation|Shape match/);
  app.VL.input("Compare", "No comparison");
  assert.equal(app.currentPrompt(), film);
});

test("a borrowed version keeps its selected bytes across reloads and quotes the shell payload", () => {
  const app = setup();
  const sha256 = "b".repeat(64);
  const version = { sha256 };
  app.works[0].cuts[1].version = version;
  app.vbAdd("1");
  const persisted = app.localStorage.vsBrief2;
  assert.ok(app.currentPrompt().includes("--guidance '" + JSON.stringify({
    references: [{ version_id: "second", sha256 }],
  }) + "'"));
  const restored = setup({vsBrief2: persisted});
  restored.works[0].cuts[1].version = {sha256:"d".repeat(64)};
  assert.match(restored.currentPrompt(), /changed|unverified/);
  assert.ok(restored.currentPrompt().includes(sha256));
  restored.vbRemove("1");
  assert.doesNotMatch(restored.currentPrompt(), /--guidance/);
  restored.works[0].cuts[1].id = "one's";
  restored.vbAdd("1");
  assert.doesNotMatch(restored.currentPrompt(), /"one's"/);
});
