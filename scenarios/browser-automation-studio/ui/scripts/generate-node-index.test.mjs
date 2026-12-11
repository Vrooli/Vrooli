import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { parseRegistry, renderNodeIndex, updateIndex } from './generate-node-index.mjs';

const registry = `
export const WORKFLOW_NODE_DEFINITIONS = {
  navigate: { type: 'navigate', label: 'Navigate', description: 'Open a page', icon: Globe, color: 'text-blue' },
};
export const NODE_CATEGORIES = [
  { id: 'navigation', label: 'Navigation & Context', icon: Compass, description: 'Navigate pages', defaultExpanded: true, nodes: ['navigate'] },
];
`;

test('parses categorized nodes from the TypeScript owner registry', () => {
  const result = parseRegistry(registry);
  assert.equal(result.categories[0].label, 'Navigation & Context');
  assert.deepEqual(result.categories[0].nodes, ['navigate']);
  assert.equal(result.definitions.get('navigate').description, 'Open a page');
});

test('renders a source-pinned index and replaces only the generated table', () => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'bas-node-index-'));
  try {
    fs.mkdirSync(path.join(root, 'docs/nodes'), { recursive: true });
    fs.writeFileSync(path.join(root, 'docs/nodes/navigate.md'), '# Navigate\n');
    const block = renderNodeIndex(registry, root);
    assert.match(block, /source_sha256=[a-f0-9]{64} block_sha256=[a-f0-9]{64}/);
    assert.match(block, /\| Navigation & Context \| Navigate \| Open a page \| \[Details\]\(\.\/nodes\/navigate\.md\) \|/);
    const updated = updateIndex(`# Node index\n\n| Category | Node | Description | Reference |\n| --- | --- | --- | --- |\n| old | copy | duplicate | link |\n\n## Usage\n`, block);
    assert.match(updated, /## Usage/);
    assert.doesNotMatch(updated, /\| old \| copy \|/);
    assert.match(updated, /END GENERATED NODE INDEX/);
  } finally {
    fs.rmSync(root, { recursive: true, force: true });
  }
});

test('rejects nodes that are missing a category', () => {
  const missingCategory = registry.replace("nodes: ['navigate']", 'nodes: []');
  assert.throws(() => parseRegistry(missingCategory), /uncategorized nodes: navigate/);
});
