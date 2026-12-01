import test from 'node:test';
import assert from 'node:assert/strict';
import { createMetadataFixture } from '../src/generate-fixture.mjs';
import { buildMechanicalLoadDataset, findUniqueTarget, resolveIndexPointer, sha256, validateFixture, validateReleaseManifest } from '../src/manifest.mjs';
import { mkdtemp, mkdir, readFile, writeFile } from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { createRunReceipt, hasViewportChanges, summarizeFrames, percentileSummary } from '../src/metrics.mjs';
import { buildRequiredFindTasks, runFindOpenTasks } from '../src/tasks.mjs';
import { createContextOptions, DEVICE_PROFILES, getDeviceProfile } from '../src/profiles.mjs';
import { REQUIRED_PRESENTATIONS, rotatePresentationOrder, runComparisonMatrix } from '../src/run-comparison.mjs';
import { buildPresentationBooks } from '../src/runtime-dataset.mjs';
import { readPageEnvironment } from '../src/environment.mjs';

test('500-item metadata fixture is explicit and cannot masquerade as visual evidence', async () => {
  const fixture = createMetadataFixture(500);
  assert.equal((await validateFixture(fixture)).count, 500);
  assert.equal(fixture.visualEvidence, false);
  assert.equal('assets' in fixture, false);
  assert.equal(findUniqueTarget(fixture.items, 'token-0500').id, 'fixture-0500');
  assert.equal(resolveIndexPointer(fixture, '/items/499/title'), 'Fixture Item 0500 — token-0500');
  assert.throws(() => resolveIndexPointer(fixture, '/items/500/title'), /does not resolve/);
  assert.deepEqual(buildRequiredFindTasks(fixture.items), [
    { id: 'exact-title-find-open', targetId: 'fixture-0001', query: 'Fixture Item 0001 — token-0001' },
    { id: 'non-leading-token-find-open', targetId: 'fixture-0002', query: '0002' },
  ]);
  assert.throws(() => findUniqueTarget(fixture.items, 'Fixture Item'), /matched 500 items/);
  await assert.rejects(() => validateFixture({ ...fixture, visualEvidence: true }), /visualEvidence=false/);
  await assert.rejects(() => validateFixture({ ...fixture, assets: [] }), /no asset references/);
  await assert.rejects(() => validateReleaseManifest(fixture, { manifestPath: '/tmp/metadata-fixture.json', assetsRoot: '/tmp' }), /expected vrooli.book-collection-bench\/v1/);
  assert.throws(() => createRunReceipt({ buildSha256: '0'.repeat(64), manifestValidation: { visualEvidence: false }, raw: { intervals: [] }, presentation: 'fixture' }), /metadata fixtures cannot be used/);
});

test('fixture generator rejects unreasonable or fractional scales', () => {
  for (const count of [0, -1, 1.5, 10_001]) assert.throws(() => createMetadataFixture(count));
});

test('validated release groups exact candidate families by book and isolates synthetic scale data', async () => {
  const root = await mkdtemp(path.join(os.tmpdir(), 'nb8-release-'));
  const covers = path.join(root, 'covers');
  await mkdir(covers);
  const coverBytes = Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]);
  await writeFile(path.join(covers, 'cover.png'), coverBytes);
  const book = { id: 'BKX', title: 'A Real Test Book', coverFamilies: [{
    id: 'BKX-F1', title: 'A Real Test Book — Test Family (candidate)', releaseId: 'release-1',
    book: { id: 'BKX', title: 'A Real Test Book' },
    candidateFamily: { id: 'family-one', label: 'Test Family', revision: 'r1' },
    cover: { path: 'covers/cover.png', sha256: sha256(coverBytes) },
    status: 'candidate-unselected',
  }] };
  const sourceIndex = { indexId: 'test-index', books: [book] };
  const indexBytes = Buffer.from(JSON.stringify(sourceIndex));
  await writeFile(path.join(root, 'index.json'), indexBytes);
  const manifest = {
    schema: 'vrooli.book-collection-bench/v1',
    releaseIndex: { path: './index.json', sha256: sha256(indexBytes) },
    items: [{
      id: 'BKX-F1', title: book.coverFamilies[0].title, releaseId: 'release-1',
      sourcePointers: {
        id: '/books/0/coverFamilies/0/id', title: '/books/0/coverFamilies/0/title',
        releaseId: '/books/0/coverFamilies/0/releaseId', coverPath: '/books/0/coverFamilies/0/cover/path',
        coverSha256: '/books/0/coverFamilies/0/cover/sha256',
      }, cover: { path: 'covers/cover.png', sha256: sha256(coverBytes) },
    }],
  };
  const manifestPath = path.join(root, 'normalized.json');
  await writeFile(manifestPath, JSON.stringify(manifest));
  const validated = await validateReleaseManifest(manifest, { manifestPath, assetsRoot: root });
  const load = buildMechanicalLoadDataset(validated, 8);
  assert.equal(validated.bookCount, 1);
  assert.equal(validated.count, 1);
  assert.equal(validated.books[0].title, 'A Real Test Book');
  assert.equal(validated.books[0].candidateFamilies[0].operatorSelected, false);
  assert.equal(load.realBookCount, 1);
  assert.equal(load.itemCount, 8);
  assert.equal(load.operatorReviewEligible, false);
  assert.ok(load.items.every((item) => item.synthetic && item.detailId === item.id && item.sourceBookId === 'BKX' && item.cover.sha256 === sha256(coverBytes)));
  for (const presentation of ['plain-library', 'horizontal-carousel', 'vertical-bookstand', 'room-bookshelf', 'hybrid']) {
    const views = buildPresentationBooks(validated, load, presentation);
    assert.equal(views.length, 8);
    assert.ok(views.every((book) => book.id.startsWith('load-fixture-') && book.candidates.length === 1 && book.candidateFamilies[0].status === 'synthetic-repeated-candidate'));
    if (presentation === 'horizontal-carousel' || presentation === 'room-bookshelf' || presentation === 'hybrid') {
      assert.match(views[0].candidates[0].cover, /^assets\//);
    }
  }
  assert.equal(load.items[0].title, 'Mechanical fixture 1 — A Real Test Book — Test Family');
  await readFile(path.join(covers, 'cover.png'));
});

test('desktop and phone profiles keep dimensions, scale factor, and touch capabilities explicit', () => {
  assert.deepEqual(createContextOptions(DEVICE_PROFILES.desktop), {
    viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1, hasTouch: false, isMobile: false, reducedMotion: 'no-preference',
  });
  assert.deepEqual(createContextOptions(DEVICE_PROFILES.phone), {
    viewport: { width: 390, height: 844 }, deviceScaleFactor: 3, hasTouch: true, isMobile: true, reducedMotion: 'no-preference',
  });
  assert.throws(() => getDeviceProfile('tablet'), /expected desktop or phone/);
});

test('five presentation comparison rotates order and retains exactly one plain baseline', async () => {
  const orders = [];
  const runs = await runComparisonMatrix({ samples: 5, runOne: async ({ presentation, sampleIndex, order }) => {
    if (presentation.id === order[0]) orders.push(order);
    return { sampleIndex, id: presentation.id, baseline: presentation.baseline };
  } });
  assert.equal(REQUIRED_PRESENTATIONS.length, 5);
  assert.equal(runs.length, 25);
  assert.equal(new Set(orders.map((order) => order[0])).size, 5);
  assert.equal(runs.filter((run) => run.baseline).length, 5);
  assert.deepEqual(rotatePresentationOrder(REQUIRED_PRESENTATIONS, 1).map((item) => item.id), [
    'horizontal-carousel', 'vertical-bookstand', 'room-bookshelf', 'hybrid', 'plain-library',
  ]);
});

test('frame summary reports tail intervals and threshold shares', () => {
  assert.deepEqual(summarizeFrames([10, 16, 20, 40]), {
    sampleCount: 4,
    p50Ms: 18,
    p95Ms: 37,
    p99Ms: 39.4,
    over16_7msShare: 0.5,
    over33_3msShare: 0.25,
    maxMs: 40,
  });
  assert.equal(percentileSummary([]).maxP95Ms, null);
  assert.throws(() => summarizeFrames([0, 4]), /positive/);
});

test('same-size resize notifications do not invalidate a sample, but real viewport changes do', () => {
  const raw = { initial: {
    width: 390, height: 844, devicePixelRatio: 3,
    layoutViewport: { width: 539, height: 1165 },
    visualViewport: { width: 390, height: 844, scale: 1 },
    resizes: [{ width: 390, height: 844, dpr: 3, layoutViewport: { width: 539, height: 1165 }, visualViewport: { width: 390, height: 844, scale: 1 } }],
  } };
  assert.equal(hasViewportChanges(raw), false);
  raw.initial.resizes.push({ width: 390, height: 780, dpr: 3, layoutViewport: { width: 539, height: 1078 }, visualViewport: { width: 390, height: 780, scale: 1 } });
  assert.equal(hasViewportChanges(raw), true);
});

test('environment receipt uses visible dimensions and retains a wider layout viewport', async () => {
  const page = {
    async evaluate() {
      return {
        userAgent: 'test',
        viewport: { width: 390, height: 844 },
        layoutViewport: { width: 539, height: 1165 },
        visualViewport: { width: 390, height: 844, scale: 1 },
        screen: { width: 390, height: 844 },
        deviceScaleFactor: 3,
        touchPoints: 1,
        reducedMotion: false,
        language: 'en-US',
        visibilityState: 'visible',
      };
    },
    context: () => ({ browser: () => ({ browserType: () => ({ name: () => 'chromium' }), version: () => 'test' }) }),
  };
  const environment = await readPageEnvironment(page);
  assert.deepEqual(environment.viewport, { width: 390, height: 844 });
  assert.deepEqual(environment.layoutViewport, { width: 539, height: 1165 });
  assert.deepEqual(environment.visualViewport, { width: 390, height: 844, scale: 1 });
});

test('find/open runner resolves exact-title and non-leading-token tasks on a 500-item metadata fixture', async () => {
  const fixture = createMetadataFixture(500);
  const selected = [fixture.items[0], fixture.items.at(-1)];
  const tasks = selected.map((item, index) => ({ id: `task-${index}`, targetId: item.id, query: index ? item.title.slice(item.title.indexOf('token-')) : item.title }));
  const records = [];
  const current = { query: '', opened: '', list: false, reducedMotion: false };
  const page = {
    async emulateMedia({ reducedMotion }) { current.reducedMotion = reducedMotion; },
    async evaluate(fn) { return fn.toString().includes('getAnimations') ? [] : null; },
    async goto() { current.query = ''; current.opened = ''; current.list = false; current.focusedElement = 'body'; },
    keyboard: { async press(key) {
      if (key === 'Tab') {
        if (current.focusedElement === 'body') current.focusedElement = 'list-toggle';
        else if (current.focusedElement === 'search') current.focusedElement = fixture.items.find((item) => item.title.toLocaleLowerCase().includes(current.query))?.id;
      }
      if (key === 'Enter' && current.focusedElement === 'list-toggle') current.list = true;
      if (key === 'Enter' && fixture.items.some((item) => item.id === current.focusedElement)) current.opened = current.focusedElement;
    } },
    locator(selector) {
      const search = selector === '[data-bench-search]';
      const listToggle = selector === '[data-bench-list-toggle]';
      const listMode = selector === '[data-bench-list-mode="true"]';
      const ready = selector === '[data-bench-ready="true"]';
      const visibleResults = selector === '[data-book-result]:visible';
      const open = selector.includes('[data-book-open]');
      const detail = selector.includes('[data-book-detail-id]');
      const queryMatches = fixture.items.filter((candidate) => candidate.title.toLocaleLowerCase().includes(current.query));
      const itemId = open ? queryMatches[0]?.id : detail ? current.opened : undefined;
      const item = fixture.items.find((candidate) => candidate.id === itemId);
      return {
        async count() { return search ? 1 : visibleResults ? queryMatches.length : open ? queryMatches.length : detail && current.opened ? 1 : 0; },
        async fill(value) { current.query = value.toLocaleLowerCase(); current.focusedElement = 'search'; },
        async press() {},
        async click() { if (listToggle) current.list = true; else if (open) current.opened = item.id; },
        async tap() { if (open) current.opened = item.id; },
        async evaluate(fn) {
          const source = fn.toString();
          if (source.includes('tagName.toLowerCase')) return search ? 'input' : 'button';
          if (source.includes('getAnimations')) return [];
          return (ready && current.focusedElement === 'body') || (listToggle && current.focusedElement === 'list-toggle') || (search && current.focusedElement === 'search') || (open && current.focusedElement === item.id);
        },
        async waitFor({ state }) {
          if (ready || (listToggle && state === 'visible') || (listMode && current.list) || (detail && current.opened === itemId && state === 'visible')) return;
          if (open && state === 'visible' && item.title.toLocaleLowerCase().includes(current.query)) return;
          throw new Error(`mock locator not visible: ${selector}`);
        },
        async getAttribute(name) {
          if (detail && name === 'data-book-detail-id' && current.opened === itemId) return itemId;
          if (visibleResults && name === 'data-book-id') return queryMatches[0]?.id ?? null;
          if (search && name === 'type') return 'search';
          if (search && name === 'aria-label') return 'Search library';
          if (open && name === 'aria-label') return item.title;
          if (open && name === 'role') return null;
          if (open && name === 'tabindex') return null;
          return null;
        },
        async innerText() { return item?.title ?? ''; },
      };
    },
  };
  const result = await runFindOpenTasks(page, { collectionUrl: 'metadata-fixture-only://collection', items: fixture.items, tasks, mode: 'keyboard', listFallback: true, reducedMotion: true, record: (value) => records.push(value) });
  assert.equal(result.length, 2);
  assert.ok(result.every((row) => row.pass));
  assert.deepEqual(records.map((row) => row.targetId), ['fixture-0001', 'fixture-0500']);
  assert.equal(current.reducedMotion, 'reduce');
  assert.ok(result.every((row) => row.listFallback && row.reducedMotion));
  const touchResult = await runFindOpenTasks(page, { collectionUrl: 'metadata-fixture-only://collection', items: fixture.items, tasks: [tasks[1]], mode: 'touch' });
  assert.equal(touchResult[0].pass, true);
  assert.equal(touchResult[0].mode, 'touch');
});
