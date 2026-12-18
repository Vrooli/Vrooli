import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { dirname, join, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const scenarioRoot = resolve(dirname(fileURLToPath(import.meta.url)), '../..');
const manifestPath = join(scenarioRoot, 'ui/src/consts/selectors.manifest.json');
const manifest = JSON.parse(readFileSync(manifestPath, 'utf8'));
const sourceRoot = join(scenarioRoot, 'ui/src');
const sourceFiles = [];
function collect(directory) {
  for (const entry of readdirSync(directory, { withFileTypes: true })) {
    const path = join(directory, entry.name);
    if (entry.isDirectory()) collect(path);
    else if (/\.[cm]?tsx?$/.test(entry.name) && !/\.test\.[cm]?tsx?$/.test(entry.name)) sourceFiles.push(path);
  }
}
collect(sourceRoot);
const source = sourceFiles.map(path => readFileSync(path, 'utf8')).join('\n');
const flowFiles = [];
function collectFlows(directory) {
  for (const entry of readdirSync(directory, { withFileTypes: true })) {
    const path = join(directory, entry.name);
    if (entry.isDirectory()) collectFlows(path);
    else if (entry.name.endsWith('.json')) flowFiles.push(path);
  }
}
collectFlows(join(scenarioRoot, 'bas'));

function referencedSelectors() {
  const found = new Map();
  for (const path of flowFiles) {
    const text = readFileSync(path, 'utf8');
    for (const match of text.matchAll(/@selector\/([A-Za-z0-9._-]+)/g)) {
      found.set(match[1], [...(found.get(match[1]) ?? []), relative(scenarioRoot, path)]);
    }
  }
  return found;
}

test('every BAS selector resolves to a current, route-owned UI anchor', () => {
  const selectors = referencedSelectors();
  assert.ok(selectors.size > 0, 'BAS sources must reference application selectors');
  for (const [key, flows] of selectors) {
    const target = manifest.selectors[key];
    assert.ok(target, `${key} is missing from the generated manifest (used by ${flows.join(', ')})`);
    assert.equal(target.selector, `[data-testid="${target.testId}"]`, `${key} must resolve by its stable test id`);

    if (/^system-monitor-(cpu|memory|disk|network|gpu)$/.test(target.testId)) {
      // The detail layout passes its generated route anchor to RCL PageHeader,
      // which owns the rendered h1 and applies titleTestId to that heading.
      assert.ok(source.includes('titleTestId={`system-monitor-${layoutId}`}'), `${key} must use the detail route's RCL-owned heading`);
      const metric = target.testId.slice('system-monitor-'.length);
      assert.ok(source.includes(`layoutId="${metric}"`), `${key} has no current ${metric} detail route`);
      continue;
    }

    if (target.testId === 'system-monitor-dashboard') {
      const ownerPath = join(sourceRoot, 'features/monitoring/components/OverviewAssessment.tsx');
      const owner = readFileSync(ownerPath, 'utf8');
      assert.match(owner, /import\s*\{\s*PageHeader\s*\}\s*from\s*['"]@vrooli\/react-component-library\/PageHeader\//,
        'dashboard selector must be owned by the shared route heading');
      assert.match(owner, /<PageHeader[\s\S]*?titleTestId="system-monitor-dashboard"/,
        'dashboard selector must be passed to the rendered RCL heading');
      continue;
    }

    if (target.testId.startsWith('system-monitor-')) {
      const owner = sourceFiles.find(path => {
        const page = readFileSync(path, 'utf8');
        return page.includes(`titleTestId="${target.testId}"`)
          && /import\s*\{\s*PageHeader\s*\}\s*from\s*['"]@vrooli\/react-component-library\/PageHeader\//.test(page);
      });
      assert.ok(owner, `${key} must be passed to the RCL PageHeader in its route owner`);
      continue;
    }

    if (target.testId.startsWith('detail-section-')) {
      assert.ok(source.includes('detail-section-${'), `${key} must resolve to an owned detail-section control or section`);
      continue;
    }

    const anchors = [...source.matchAll(new RegExp(`data-testid="${target.testId}"`, 'g'))];
    // Phone and desktop share the same header component; their responsive
    // branches are mutually exclusive, so the owner anchor appears once.
    assert.equal(anchors.length, 1, `${key} must have one route-owned data-testid in UI source`);
  }
});

test('presentation checkpoints use generated route and diagnosis anchors', () => {
  const capture = readFileSync(join(scenarioRoot, 'bas/presentation/capture.mjs'), 'utf8');
  const metricViews = readFileSync(join(sourceRoot, 'features/metrics/components/MetricDetailViews.tsx'), 'utf8');
  const cpu = readFileSync(join(sourceRoot, 'features/metrics/components/CpuDetailView.tsx'), 'utf8');
  const gpu = readFileSync(join(sourceRoot, 'features/metrics/components/GpuDetailView.tsx'), 'utf8');
  const metricActions = readFileSync(join(sourceRoot, 'features/metrics/components/MetricCard.tsx'), 'utf8');

  for (const key of ['dashboard', 'cpu', 'cpu-detail-action', 'gpu', 'gpu-detail-action']) {
    assert.ok(manifest.selectors[key], `${key} must resolve from the generated selector manifest`);
  }
  for (const key of ['dashboard', 'cpu', 'cpu-detail-action', 'gpu', 'gpu-detail-action']) {
    assert.ok(capture.includes(`selectorFor('${key}')`), `capture must resolve ${key} from the generated manifest`);
  }
  assert.match(capture, /path\.dirname\(dist\).*src\/consts\/selectors\.manifest\.json/,
    'capture must use the selector manifest copied with the exact built UI');
  assert.match(metricActions, /data-testid=\{`metric-\$\{type\}-detail`\}/);
  assert.match(metricViews, /titleTestId=\{`system-monitor-\$\{layoutId\}`\}/);
  assert.match(metricViews, /data-testid="metric-chart-window-controls"/);
  assert.match(metricViews, /testId="metric-chart-sample-slider"/);
  assert.match(cpu, /data-testid="cpu-attribution-panel"/);
  assert.match(gpu, /seriesLabel="GPU"/);
  assert.match(capture, /aria-label="GPU history chart"/);
  assert.doesNotMatch(capture, /#overview-title|Open CPU detail|Open GPU detail|metric-detail-title|CPU PERFORMANCE|GPU UTILIZATION|metric-chart-controls/);
  assert.match(capture, /details\.open/);
});
