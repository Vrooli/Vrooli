import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { spawnSync } from "node:child_process";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const packageRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const repoRoot = path.resolve(packageRoot, "../..");
const cli = path.join(packageRoot, "bin/rules.mjs");

function run(args, input) {
  let file;
  if (input) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "video-floors-"));
    file = path.join(dir, "input.json");
    fs.writeFileSync(file, JSON.stringify(input));
  }
  const result = spawnSync(process.execPath, [cli, ...args, ...(file ? ["--input", file] : [])], {
    cwd: repoRoot,
    encoding: "utf8",
  });
  if (file) fs.rmSync(path.dirname(file), { recursive: true, force: true });
  return result;
}

test("catalog validates all rules, calibrations, kits and judgments", () => {
  const result = run(["validate"]);
  assert.equal(result.status, 0, result.stderr);
  assert.match(result.stdout, /29 video-floor rules across audio, film, package, poster, script, text/);
  assert.match(result.stdout, /6 judgments/);
  assert.match(result.stdout, /6 text kits/);
});

test("list exposes every domain and rule", () => {
  const result = run(["list"]);
  assert.equal(result.status, 0, result.stderr);
  for (const id of ["film-legal-charset", "caption-reading-speed", "text-safe-zone", "audio-loudness", "script-declared-joins", "package-before-production", "poster-one-peak", "poster-no-split-headline", "poster-safe-margin", "poster-text-contrast", "poster-no-text-overlap"]) {
    assert.match(result.stdout, new RegExp(id));
  }
});

test("text evaluation passes a clean layer record and fails planted defects", () => {
  const clean = {
    text: {
      duration_seconds: 45,
      profile: "shorts",
      fps: 24,
      captions: [
        { id: "c1", family: "word-rise-fade", text: "A clean caption", start: 0, end: 1.2 },
        { id: "c2", family: "broadcast-subtitle", text: "Second line.", start: 1.25, end: 2.5 },
      ],
      layers: [
        { id: "cap1", role: "caption", start: 0, end: 1.2, bbox: { x: 200, y: 1200, width: 400, height: 90 } },
        { id: "cap2", role: "lower-third", start: 3, end: 5, bbox: { x: 200, y: 900, width: 400, height: 90 } },
      ],
      animations: [{ id: "a1", role: "caption", ease: "ease-out-cubic" }],
      contrast_samples: [{ id: "cap1", fg: "#ffffff", bg: "#101010" }],
      families: [{ id: "word-rise-fade", class: "word" }, { id: "broadcast-subtitle", class: "sentence" }],
    },
  };
  const cleanRun = run(["evaluate", "--domain", "text", "--json"], clean);
  assert.equal(cleanRun.status, 0, cleanRun.stderr);
  const cleanReport = JSON.parse(cleanRun.stdout);
  assert.equal(cleanReport.summary.fail, 0, cleanRun.stdout);

  const broken = JSON.parse(JSON.stringify(clean));
  broken.text.captions[1] = { id: "c2", family: "broadcast-subtitle", text: "This second caption is far too long for one second of reading.", start: 1.25, end: 2.0 };
  broken.text.captions.push({ id: "c3", family: "broadcast-subtitle", text: "Tiny", start: 2.05, end: 2.3 });
  broken.text.layers[0].bbox = { x: 900, y: 120, width: 300, height: 100 };
  broken.text.layers[1] = { id: "cap2", role: "lower-third", start: 0.5, end: 2, bbox: { x: 910, y: 130, width: 300, height: 90 } };
  broken.text.animations = [{ id: "a1", role: "caption", ease: "linear" }];
  broken.text.families = [{ id: "word-rise-fade", class: "word" }];
  broken.text.contrast_samples = [{ id: "cap1", fg: "#777777", bg: "#888888" }];
  const brokenRun = run(["evaluate", "--domain", "text", "--json", "--no-fail"], broken);
  assert.equal(brokenRun.status, 0, brokenRun.stderr);
  const report = JSON.parse(brokenRun.stdout);
  const failed = report.results.filter((entry) => entry.verdict === "fail").map((entry) => entry.rule_id);
  for (const id of ["caption-reading-speed", "caption-min-duration", "text-safe-zone", "overlay-caption-clash", "overlay-linear-ease", "text-contrast", "caption-family-variety"]) {
    assert.ok(failed.includes(id), `expected ${id} to fail, got ${failed.join(", ")}`);
  }
  const strict = run(["evaluate", "--domain", "text"], broken);
  assert.equal(strict.status, 1);
});

test("film and audio evaluation catch planted production defects", () => {
  const broken = {
    film: {
      paths: ["10_source/video/my clip.mp4"],
      top_level: ["00_brief", "10_source"],
      stems: [{ role: "dia" }],
      residual_dbfs: -12,
      picture_duration_seconds: 2.0,
      audio_duration_seconds: 2.4,
      probe: { r_frame_rate: "24/1", avg_frame_rate: "24000/1001", width: 322, height: 180, field_order: "progressive" },
    },
    audio: { destination: "short_form", integrated_lufs: -9, true_peak_dbtp: 0.8 },
  };
  const result = run(["evaluate", "--domain", "film,audio", "--json", "--no-fail"], broken);
  assert.equal(result.status, 0, result.stderr);
  const report = JSON.parse(result.stdout);
  assert.equal(report.summary.fail, 7, result.stdout);
  assert.deepEqual(
    report.results.filter((entry) => entry.verdict === "fail").map((entry) => entry.rule_id).sort(),
    [
      "audio-loudness", "film-legal-charset", "film-picture-audio-length", "film-picture-gate",
      "film-reference-tree", "film-required-stems", "film-stem-sum-residual",
    ].filter((id) => id !== "film-stem-sum-residual" || true).sort(),
  );
});

test("script and package evaluation catch weak hook, joins and missing package", () => {
  const broken = {
    script: {
      subject: "chicken",
      first_words: "Welcome back everyone, today we talk about things.",
      device: "",
      beats: [{ join: "and-then" }, { join: "and-then" }, { join: "and-then" }],
      runtime_seconds: 60,
      words: 90,
    },
    package: { titles: ["Only one"], thumbnail: {}, expectation: [] },
  };
  const result = run(["evaluate", "--domain", "script,package", "--json", "--no-fail"], broken);
  assert.equal(result.status, 0, result.stderr);
  const report = JSON.parse(result.stdout);
  const verdicts = Object.fromEntries(report.results.map((entry) => [entry.rule_id, entry.verdict]));
  assert.equal(verdicts["script-hook-names-subject"], "fail");
  assert.equal(verdicts["script-declared-joins"], "warn");
  assert.equal(verdicts["script-explainer-wpm-band"], "warn");
  assert.equal(verdicts["package-before-production"], "fail");
});

test("poster evaluation passes a clean sheet and fails planted packaging defects", () => {
  const clean = {
    poster: {
      headline_relation: "overprint",
      elements: [
        { id: "headline", role: "headline", text: "One bold promise", words: 3, size_share: 0.14, typeface: "archivo" },
        { id: "endline", role: "endline", text: "One fact", words: 2, size_share: 0.022, typeface: "archivo" },
        { id: "brand", role: "brand", text: "BRAND", words: 1, size_share: 0.02, typeface: "archivo" },
      ],
    },
  };
  const cleanRun = run(["evaluate", "--domain", "poster", "--json"], clean);
  assert.equal(cleanRun.status, 0, cleanRun.stderr);
  assert.equal(JSON.parse(cleanRun.stdout).summary.fail, 0);

  const broken = {
    poster: {
      headline_relation: "separate-band",
      headline_band_above_picture: true,
      elements: [
        { id: "headline", role: "headline", text: "This headline has far more than nine words in it", size_share: 0.09, typeface: "archivo" },
        { id: "endline", role: "endline", text: "Tiny", size_share: 0.008, typeface: "literata" },
        { id: "body", role: "body", text: "A long paragraph ".repeat(20), size_share: 0.02, typeface: "andika" },
        { id: "meta", role: "date", text: "2026", size_share: 0.06, typeface: "mono" },
      ],
    },
  };
  const brokenRun = run(["evaluate", "--domain", "poster", "--json", "--no-fail"], broken);
  assert.equal(brokenRun.status, 0, brokenRun.stderr);
  const failed = JSON.parse(brokenRun.stdout).results.filter((entry) => entry.verdict === "fail").map((entry) => entry.rule_id);
  for (const id of ["poster-one-peak", "poster-small-type-floor", "poster-headline-words", "poster-no-split-headline", "poster-typefaces-max", "poster-no-body-in-hero"]) {
    assert.ok(failed.includes(id), `expected ${id} to fail, got ${failed.join(", ")}`);
  }
});

test("unknown rules and kits fail with clear errors", () => {
  const badRule = run(["evaluate", "--rules", "does-not-exist", "--json"], { text: {} });
  assert.notEqual(badRule.status, 0);
  assert.match(badRule.stderr, /unknown rule id/);
  const badKit = run(["kit", "does-not-exist"]);
  assert.notEqual(badKit.status, 0);
  assert.match(badKit.stderr, /unknown kit/);
  const goodKit = run(["kit", "clean-explainer"]);
  assert.equal(goodKit.status, 0, goodKit.stderr);
  assert.match(goodKit.stdout, /"caption_family": "word-rise-fade"/);
});
