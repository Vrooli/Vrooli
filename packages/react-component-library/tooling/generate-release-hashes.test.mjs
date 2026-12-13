import test from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdtemp, mkdir, writeFile, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { generateReleaseHashes, isReleasedVersionDir, isTrackedReleaseFile } from "./generate-release-hashes.mjs";
import { authoredRoot } from "./catalog-source.mjs";

const sha256 = (text) => createHash("sha256").update(text).digest("hex");

async function fixture() {
  const root = await mkdtemp(join(tmpdir(), "rcl-release-hashes-"));
  for (const version of ["1.0.0", "1.0.1-draft.1", "0.9.0.retired"]) {
    const dir = join(root, "components", "Card", "versions", version);
    await mkdir(dir, { recursive: true });
    await writeFile(join(dir, "Card.tsx"), `export const Card = "${version}";`);
  }
  await writeFile(join(root, "released-version-hashes.json"), `${JSON.stringify({ schemaVersion: 1, entries: [] })}\n`);
  return root;
}

const ledgerPaths = async (root) =>
  JSON.parse(await readFile(join(root, "released-version-hashes.json"), "utf8")).entries.map((entry) => entry.path);

test("only plain X.Y.Z folders are released versions", () => {
  assert.equal(isReleasedVersionDir("1.3.1"), true);
  assert.equal(isReleasedVersionDir("1.3.2-draft.1"), false);
  assert.equal(isReleasedVersionDir("1.0.0.retired"), false);
});

test("open drafts never enter the release hash oracle, so draft edits stay legal", async () => {
  const root = await fixture();
  try {
    await generateReleaseHashes({ root });
    assert.deepEqual(await ledgerPaths(root), ["components/Card/versions/1.0.0/Card.tsx"]);

    // A governed draft edit after a catalog build must not read as drift.
    await writeFile(join(root, "components", "Card", "versions", "1.0.1-draft.1", "Card.tsx"), "export const Card = 2;");
    const checked = await generateReleaseHashes({ root, check: true });
    assert.equal(checked.stale, false);
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});

test("draft entries recorded by the old generator are pruned, released drift is still caught", async () => {
  const root = await fixture();
  try {
    const released = "components/Card/versions/1.0.0/Card.tsx";
    const draft = "components/Card/versions/1.0.1-draft.1/Card.tsx";
    await writeFile(
      join(root, "released-version-hashes.json"),
      `${JSON.stringify({
        schemaVersion: 1,
        entries: [
          { path: released, sha256: sha256('export const Card = "1.0.0";') },
          { path: draft, sha256: "0".repeat(64) },
        ],
      })}\n`,
    );
    const pruned = await generateReleaseHashes({ root });
    assert.equal(pruned.removed, 1);
    assert.deepEqual(await ledgerPaths(root), [released]);

    await writeFile(join(root, released), "export const Card = 'edited in place';");
    const drift = await generateReleaseHashes({ root, check: true });
    assert.equal(drift.stale, true);
    assert.deepEqual(drift.drifted.map((item) => item.path), [released]);
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});

test("a repair recorded against a draft path is rejected with its own reason", async () => {
  const root = await fixture();
  try {
    await generateReleaseHashes({ root });
    await writeFile(
      join(root, "release-repairs.json"),
      JSON.stringify({
        repairs: [{ path: "components/Card/versions/1.0.1-draft.1/Card.tsx", publishedSha256: "a", repairedSha256: "b", reason: "x" }],
      }),
    );
    await assert.rejects(generateReleaseHashes({ root, check: true }), /drafts are mutable and take no repair/);
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});

test("every shipped release file is immutable, except the lock and preview the build re-derives", async () => {
  const root = await fixture();
  try {
    const release = join(root, "components", "Card", "versions", "1.0.0");
    await writeFile(join(release, "story.json"), "{\"stories\":[]}\n");
    await writeFile(join(release, "Card.css"), ".card{}\n");
    await writeFile(join(release, "dependencies.json"), "{}\n");
    await writeFile(join(release, "preview.png"), "png");
    await generateReleaseHashes({ root });
    assert.deepEqual(await ledgerPaths(root), [
      "components/Card/versions/1.0.0/Card.css",
      "components/Card/versions/1.0.0/Card.tsx",
      "components/Card/versions/1.0.0/story.json",
    ]);

    // Re-derived files may change; a released contract may not.
    await writeFile(join(release, "dependencies.json"), "{\"pins\":[]}\n");
    assert.equal((await generateReleaseHashes({ root, check: true })).stale, false);
    await writeFile(join(release, "story.json"), "{\"stories\":[{\"id\":\"edited\"}]}\n");
    const drift = await generateReleaseHashes({ root, check: true });
    assert.deepEqual(drift.drifted.map((item) => item.path), ["components/Card/versions/1.0.0/story.json"]);
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});

test("a file deleted from a present release is drift; an evicted release leaves the oracle", async () => {
  const root = await fixture();
  try {
    const release = join(root, "components", "Card", "versions", "1.0.0");
    await writeFile(join(release, "usage-contract.json"), "{}\n");
    await generateReleaseHashes({ root });

    await rm(join(release, "usage-contract.json"));
    const removed = await generateReleaseHashes({ root, check: true });
    assert.equal(removed.stale, true);
    assert.deepEqual(removed.drifted, [
      { path: "components/Card/versions/1.0.0/usage-contract.json", published: sha256("{}\n"), current: null },
    ]);

    await rm(release, { recursive: true, force: true });
    const evicted = await generateReleaseHashes({ root });
    assert.equal(evicted.removed, 2);
    assert.deepEqual(await ledgerPaths(root), []);
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});

test("the tracked-file rule is the one the Go recorder tests against", async () => {
  const table = JSON.parse(await readFile(join(authoredRoot, "release-file-cases.json"), "utf8"));
  assert.ok(table.cases.length > 0);
  for (const { name, tracked } of table.cases) {
    assert.equal(isTrackedReleaseFile(name), tracked, name);
  }
});

test("eviction leaves the repair as history and does not authorize a restored file", async (t) => {
  const root = await fixture();
  t.after(() => rm(root, { recursive: true, force: true }));
  const path = "components/Card/versions/0.9.1/Card.tsx";
  await writeFile(join(root, "release-repairs.json"), JSON.stringify({
    repairs: [{ path, publishedSha256: "old", repairedSha256: "new", reason: "reviewed" }],
  }));
  await assert.rejects(generateReleaseHashes({ root }), /does not match/);
  await writeFile(join(root, "components/Card/component.json"), '{"evictedVersions":["0.9.1"]}');
  await generateReleaseHashes({ root });
  assert.ok(!(await ledgerPaths(root)).includes(path));
  await mkdir(join(root, "components/Card/versions/0.9.1"));
  await assert.rejects(generateReleaseHashes({ root }), /does not match/);
});
