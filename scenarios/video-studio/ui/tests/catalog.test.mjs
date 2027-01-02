import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";

test("API owns the catalog, including new cuts, removals and uncut commissions", () => {
  const app = vm.createContext({ window: {} });
  for (const file of ["data", "catalog"])
    vm.runInContext(
      readFileSync(
        new URL("../public/" + file + ".js", import.meta.url),
        "utf8",
      ),
      app,
    );
  const works = vm.runInContext("works", app);
  const cut = (id, date) => ({ id, created_at: date });
  const items = [
    {
      id: "unknown",
      purpose: "concept",
      versions: [cut("older", "2026-01-01"), cut("newer", "2026-01-02")],
    },
    { id: "brief", versions: [] },
  ];
  app.mergeCatalog(items);
  app.mergeCatalog(items);
  assert.equal(works.length, 1);
  assert.equal(works[0].cuts[0].file, "/api/v1/versions/newer/content");
  assert.equal(app.window.briefWorks[0].id, "brief");
  app.mergeCatalog([]);
  assert.equal(works.length, 0);
});

test("only featured showcase cuts enter a kit and ratings stay on their own cut", () => {
  const app = vm.createContext({ store: { studies: {} } });
  app.window = app;
  for (const file of ["data", "catalog", "games", "evidence"])
    vm.runInContext(
      readFileSync(
        new URL("../public/" + file + ".js", import.meta.url),
        "utf8",
      ),
      app,
    );
  const kit = app.gameKits[0],
    legacy = kit.example;
  const version = (id) => ({
    id,
    sha256: "abc",
    media: [
      { role: "kit-cover", locations: [{ id: "cover", available: true }] },
    ],
  });
  const work = (id, purpose) => ({
    id,
    purpose,
    tags: ["library:kit:minecraft"],
    versions: [version(id)],
  });
  app.mergeCatalog([
    work("new", "showcase"),
    work("other", "concept"),
    { id: "prior", purpose: "concept", versions: [{ id: legacy }] },
  ]);
  app.store.studies[JSON.stringify(["signal.1", "Kits", kit.name])] = {
    score: 3,
    clip: legacy,
  };
  assert.deepEqual(Array.from(app.EV.samples(kit)), ["new", legacy]);
  assert.equal(app.EV.lookup("Kits", 0), undefined);
  assert.equal(app.EV.lookup("Kits", 0, legacy).score, 3);
});

test("delivery measurements belong to the exact master", async () => {
  const receipt = {sha256: "old", audio: {integrated_lufs: -15, true_peak_dbtp: -2}};
  const app = vm.createContext({ window: {}, AbortSignal,
    fetch: async () => ({ok: true, json: async () => receipt}) });
  vm.runInContext(readFileSync(new URL("../public/catalog.js", import.meta.url), "utf8"), app);
  const cut = {version: {sha256: "new", media: [{role: "delivery-checks",
    locations: [{id: "file", available: true}]}]}};
  await app.loadMix(cut);
  assert.equal(cut.mix, undefined);
  receipt.sha256 = "new";
  await app.loadMix(cut);
  assert.deepEqual([...cut.mix], [-15, -2]);
});
