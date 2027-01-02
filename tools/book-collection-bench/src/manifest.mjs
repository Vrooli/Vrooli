import { createHash } from 'node:crypto';
import { readFile, realpath } from 'node:fs/promises';
import path from 'node:path';

export const MANIFEST_SCHEMA = 'vrooli.book-collection-bench/v1';
export const FIXTURE_SCHEMA = 'vrooli.book-collection-bench-fixture/v1';
const verifiedReleaseManifests = new WeakSet();
const verifiedLoadDatasets = new WeakSet();

export function isValidatedReleaseManifest(manifest) {
  return Boolean(manifest && verifiedReleaseManifests.has(manifest));
}

export function isValidatedLoadDataset(dataset) {
  return Boolean(dataset && verifiedLoadDatasets.has(dataset));
}

export function sha256(bytes) {
  return createHash('sha256').update(bytes).digest('hex');
}

function fail(message) {
  throw new Error(`collection manifest: ${message}`);
}

function unique(values, label) {
  const seen = new Set();
  for (const value of values) {
    if (seen.has(value)) fail(`duplicate ${label}: ${value}`);
    seen.add(value);
  }
}

export function resolveIndexPointer(root, pointer, label = 'value') {
  if (typeof pointer !== 'string' || !pointer.startsWith('/')) fail(`${label} must be a JSON pointer into the NB7 release index`);
  const parts = pointer.slice(1).split('/').map((part) => part.replaceAll('~1', '/').replaceAll('~0', '~'));
  let value = root;
  for (const part of parts) {
    if (value === null || typeof value !== 'object' || !Object.hasOwn(value, part)) fail(`${label} does not resolve in NB7 release index`);
    value = value[part];
  }
  return value;
}

export async function validateFixture(fixture) {
  if (fixture?.schema !== FIXTURE_SCHEMA) fail(`expected fixture schema ${FIXTURE_SCHEMA}`);
  if (fixture.fixtureOnly !== true) fail('metadata fixture must be marked fixtureOnly=true');
  if (fixture.visualEvidence !== false || fixture.assets !== undefined) {
    fail('metadata fixture must explicitly have visualEvidence=false and no asset references');
  }
  if (!Array.isArray(fixture.items) || fixture.items.length < 1) fail('fixture items must be a non-empty array');
  const ids = [];
  for (const [i, item] of fixture.items.entries()) {
    if (!item || typeof item.id !== 'string' || !item.id.trim()) fail(`item ${i} has no id`);
    if (typeof item.title !== 'string' || !item.title.trim()) fail(`item ${i} has no title`);
    if (Object.keys(item).some((key) => !['id', 'title'].includes(key))) fail(`metadata fixture item ${i} contains non-metadata fields`);
    ids.push(item.id);
  }
  unique(ids, 'item id');
  return { schema: fixture.schema, count: fixture.items.length, visualEvidence: false };
}

/**
 * Validate an NB8 normalized manifest against the source NB7 index and every
 * released cover. This strict step is deliberately impossible for metadata
 * fixtures, which have a different schema and no image path fields.
 */
export async function validateReleaseManifest(manifest, { manifestPath, assetsRoot }) {
  if (manifest?.schema !== MANIFEST_SCHEMA) fail(`expected ${MANIFEST_SCHEMA}`);
  if (!manifest.releaseIndex || typeof manifest.releaseIndex.path !== 'string' || typeof manifest.releaseIndex.sha256 !== 'string') {
    fail('releaseIndex.path and releaseIndex.sha256 are required');
  }
  if (!Array.isArray(manifest.items) || manifest.items.length < 1) fail('items must be a non-empty array');
  const indexPath = await realpath(path.resolve(path.dirname(manifestPath), manifest.releaseIndex.path));
  const rootRealPath = await realpath(assetsRoot);
  const indexBytes = await readFile(indexPath);
  if (sha256(indexBytes) !== manifest.releaseIndex.sha256) fail('release index SHA-256 mismatch');
  let sourceIndex;
  try { sourceIndex = JSON.parse(indexBytes.toString('utf8')); }
  catch { fail('NB7 release index is not JSON; an explicit format adapter is required'); }
  const ids = [];
  const resolvedAssets = [];
  for (const [i, item] of manifest.items.entries()) {
    if (!item || typeof item.id !== 'string' || !item.id.trim()) fail(`item ${i} has no id`);
    if (typeof item.title !== 'string' || !item.title.trim()) fail(`item ${i} has no title`);
    if (typeof item.releaseId !== 'string' || !item.releaseId.trim()) fail(`item ${i} has no NB7 releaseId`);
    const record = {
      id: resolveIndexPointer(sourceIndex, item.sourcePointers?.id, `item ${item.id} id pointer`),
      title: resolveIndexPointer(sourceIndex, item.sourcePointers?.title, `item ${item.id} title pointer`),
      releaseId: resolveIndexPointer(sourceIndex, item.sourcePointers?.releaseId, `item ${item.id} releaseId pointer`),
      coverPath: resolveIndexPointer(sourceIndex, item.sourcePointers?.coverPath, `item ${item.id} coverPath pointer`),
      coverSha256: resolveIndexPointer(sourceIndex, item.sourcePointers?.coverSha256, `item ${item.id} coverSha256 pointer`),
    };
    if (record.id !== item.id || record.title !== item.title || record.releaseId !== item.releaseId || record.coverPath !== item.cover.path || record.coverSha256 !== item.cover.sha256) {
      fail(`item ${item.id} normalized metadata does not match its NB7 release-index record`);
    }
    if (typeof item.cover?.path !== 'string' || !/^[a-f0-9]{64}$/.test(item.cover.sha256 ?? '')) {
      fail(`item ${item.id} needs cover.path and SHA-256`);
    }
    ids.push(item.id);
    const coverPath = await realpath(path.resolve(path.dirname(manifestPath), item.cover.path));
    const relative = path.relative(rootRealPath, coverPath);
    if (relative.startsWith('..') || path.isAbsolute(relative)) fail(`cover path escapes assets root for ${item.id}`);
    const coverBytes = await readFile(coverPath);
    if (sha256(coverBytes) !== item.cover.sha256) fail(`cover SHA-256 mismatch for ${item.id}`);
    const isSVG = coverBytes.toString('utf8', 0, 4096).includes('<svg');
    const isPNG = coverBytes.subarray(0, 8).equals(Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]));
    const isJPEG = coverBytes[0] === 0xff && coverBytes[1] === 0xd8 && coverBytes[2] === 0xff;
    const isWebP = coverBytes.toString('ascii', 0, 4) === 'RIFF' && coverBytes.toString('ascii', 8, 12) === 'WEBP';
    if (!(isSVG || isPNG || isJPEG || isWebP)) fail(`cover bytes are not a supported image format for ${item.id}`);
    resolvedAssets.push({ id: item.id, path: coverPath, sha256: item.cover.sha256, bytes: coverBytes.length });
  }
  unique(ids, 'item id');
  const itemByReleaseId = new Map(manifest.items.map((item, index) => [item.releaseId, { ...item, asset: resolvedAssets[index] }]));
  if (!Array.isArray(sourceIndex.books) || sourceIndex.books.length < 1) fail('NB7 source index has no book records');
  const bookIds = [];
  const books = sourceIndex.books.map((book, bookIndex) => {
    if (typeof book.id !== 'string' || !book.id.trim() || typeof book.title !== 'string' || !book.title.trim()) {
      fail(`NB7 book record ${bookIndex} requires a source id and printed title`);
    }
    if (!Array.isArray(book.coverFamilies) || book.coverFamilies.length < 1) fail(`NB7 book ${book.id} has no cover family candidates`);
    bookIds.push(book.id);
    const candidateFamilies = book.coverFamilies.map((family, familyIndex) => {
      const normalized = itemByReleaseId.get(family.releaseId);
      if (!normalized) fail(`NB7 family ${family.id} for ${book.id} is missing from the normalized manifest`);
      if (family.book?.id !== book.id || family.book?.title !== book.title) fail(`NB7 family ${family.id} does not bind to its exact source book`);
      if (normalized.id !== family.id || normalized.title !== family.title || normalized.cover.path !== family.cover.path || normalized.cover.sha256 !== family.cover.sha256) {
        fail(`normalized family ${family.id} diverges from its source book and cover metadata`);
      }
      const asset = normalized.asset;
      return {
        id: family.id,
        title: family.title,
        releaseId: family.releaseId,
        familyId: family.candidateFamily?.id ?? family.id,
        familyLabel: family.candidateFamily?.label ?? family.id,
        familyRevision: family.candidateFamily?.revision ?? null,
        status: family.status ?? 'candidate-unselected',
        operatorSelected: false,
        cover: { path: asset.path, sha256: asset.sha256, bytes: asset.bytes },
        indexOrder: familyIndex,
      };
    });
    return { id: book.id, title: book.title, candidateFamilies };
  });
  unique(bookIds, 'source book id');
  const validated = {
    schema: manifest.schema,
    indexId: sourceIndex.indexId ?? null,
    releaseIndex: { path: indexPath, sha256: manifest.releaseIndex.sha256 },
    items: manifest.items.map(({ id, title, releaseId }) => ({ id, title, releaseId })),
    assets: resolvedAssets,
    count: manifest.items.length,
    bookCount: books.length,
    books,
    visualEvidence: true,
  };
  verifiedReleaseManifests.add(validated);
  return validated;
}

/** Create a separately labeled stress-only collection with real, repeated index assets. */
export function buildMechanicalLoadDataset(validatedRelease, count) {
  if (!isValidatedReleaseManifest(validatedRelease)) fail('load expansion requires a validated NB7 release manifest');
  if (!Number.isInteger(count) || count < validatedRelease.bookCount || count > 10_000) {
    fail(`mechanical load count must be from ${validatedRelease.bookCount} through 10000`);
  }
  const candidates = validatedRelease.books.flatMap((book) => book.candidateFamilies.map((family) => ({ book, family })));
  const items = Array.from({ length: count }, (_, index) => {
    const source = candidates[index % candidates.length];
    const ordinal = String(index + 1).padStart(String(count).length, '0');
    return {
      id: `load-fixture-${ordinal}`,
      title: `Mechanical fixture ${ordinal} — ${source.book.title} — ${source.family.familyLabel}`,
      detailId: `load-fixture-${ordinal}`,
      sourceBookId: source.book.id,
      sourceReleaseId: source.family.releaseId,
      printedTitle: source.book.title,
      repeatedCandidateId: source.family.id,
      familyId: source.family.familyId,
      familyLabel: source.family.familyLabel,
      familyRevision: source.family.familyRevision,
      cover: source.family.cover,
      synthetic: true,
    };
  });
  const dataset = {
    schema: 'vrooli.book-collection-bench-load/v1',
    indexId: validatedRelease.indexId ?? null,
    releaseIndexSha256: validatedRelease.releaseIndex.sha256,
    candidateCount: validatedRelease.count,
    realBookCount: validatedRelease.bookCount,
    itemCount: items.length,
    uniqueCoverAssetCount: candidates.length,
    operatorReviewEligible: false,
    intendedUse: 'mechanical performance/search stress only; repeated exact NB7 images and explicit synthetic row labels; never use for candidate taste review or as a claim of that many distinct real books',
    items,
  };
  verifiedLoadDatasets.add(dataset);
  return dataset;
}

export function findUniqueTarget(items, query) {
  const needle = String(query ?? '').trim().toLocaleLowerCase();
  if (!needle) throw new Error('find/open task query must not be empty');
  const matches = items.filter((item) => item.title.toLocaleLowerCase().includes(needle));
  if (matches.length !== 1) {
    throw new Error(`find/open query "${query}" matched ${matches.length} items; task must resolve to exactly one book`);
  }
  return matches[0];
}
