import { existsSync, readdirSync, readFileSync, statSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';

const root = dirname(dirname(fileURLToPath(import.meta.url)));
const files = (dir: string): string[] =>
  readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    return statSync(path).isDirectory() ? files(path) : [path];
  });
const scenarios = join(root, '..', '..', 'scenarios');
const source = [...files(join(root, 'src')), ...files(join(root, 'demo'))].map((path) => ({ path, text: readFileSync(path, 'utf8') }));

describe('the source', () => {
  it.skipIf(!existsSync(scenarios))('names no app', () => {
    const names = readdirSync(scenarios).filter((n) => n.includes('-'));
    expect(names.length).toBeGreaterThan(50);
    const found = names.flatMap((name) => {
      const word = new RegExp(`(?<![\\w-])${name}(?![\\w-])`);
      return source.filter((f) => word.test(f.text)).map((f) => `${name} in ${f.path}`);
    });
    expect(found).toEqual([]);
  });

  it('makes no request of its own', () => {
    for (const f of source.filter((f) => f.path.includes('/src/')))
      expect(f.text, f.path).not.toMatch(/\bfetch\(|XMLHttpRequest|WebSocket|EventSource|sendBeacon|localStorage|indexedDB/);
  });
});
