import { afterEach, describe, expect, it } from 'vitest';
import { execFileSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const scriptsDir = path.dirname(fileURLToPath(import.meta.url));
const uiDir = path.resolve(scriptsDir, '..');
const buildScript = path.join(scriptsDir, 'build.js');
const temporaryDirs = [];
const expectedAssets = ['app.js', 'index.html', 'styles.css'];

function temporaryDir() {
  const dir = mkdtempSync(path.join(uiDir, '.build-test-'));
  temporaryDirs.push(dir);
  return dir;
}

function expectBuildFailure(args) {
  expect(() => execFileSync(process.execPath, [buildScript, ...args], { cwd: uiDir, stdio: 'pipe' })).toThrow();
}

afterEach(() => {
  for (const dir of temporaryDirs.splice(0)) {
    rmSync(dir, { recursive: true, force: true });
  }
});

describe('static UI build output', () => {
  it.each([
    ['separate argument', (dir) => ['--outDir', dir]],
    ['equals argument', (dir) => [`--outDir=${dir}`]],
  ])('writes the declared assets to the %s stage', (_label, argsFor) => {
    const stage = path.join(temporaryDir(), 'stage');
    mkdirSync(stage);

    execFileSync(process.execPath, [buildScript, ...argsFor(stage)], { cwd: uiDir });

    expect(readdirSync(stage).sort()).toEqual(expectedAssets);
    for (const asset of expectedAssets) {
      expect(readFileSync(path.join(stage, asset))).toEqual(readFileSync(path.join(uiDir, asset)));
    }
  });

  it('rejects paths outside the UI tree', () => {
    const outside = path.resolve(uiDir, '..', '..', '.build-test-outside');

    expectBuildFailure(['--outDir', outside]);
  });

  it('preserves a non-empty custom destination on refusal', () => {
    const stage = temporaryDir();
    const sentinel = path.join(stage, 'keep.txt');
    writeFileSync(sentinel, 'keep');

    expectBuildFailure(['--outDir', stage]);
    expect(readFileSync(sentinel, 'utf8')).toBe('keep');
    expect(readdirSync(stage)).toEqual(['keep.txt']);
  });
});
