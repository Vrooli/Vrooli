import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { test } from 'node:test';
import {
  createPrivateEvidenceDirectory,
  restrictEvidenceFileMode,
  writePrivateEvidenceFile,
} from './private-output.mjs';

test('capture evidence is owner-only and a run cannot overwrite an existing directory', async t => {
  if (process.platform === 'win32') {
    t.skip('POSIX permission bits are not enforced by Windows filesystems');
    return;
  }

  const root = await fs.mkdtemp(path.join(tmpdir(), 'system-monitor-private-output-'));
  const directory = path.join(root, 'capture');
  const previousUmask = process.umask();
  try {
    restrictEvidenceFileMode();
    await createPrivateEvidenceDirectory(directory);
    await writePrivateEvidenceFile(path.join(directory, 'report.json'), '{}');
    await fs.writeFile(path.join(directory, 'child-output.mp4'), 'fixture');

    assert.equal((await fs.stat(directory)).mode & 0o777, 0o700);
    assert.equal((await fs.stat(path.join(directory, 'report.json'))).mode & 0o777, 0o600);
    assert.equal((await fs.stat(path.join(directory, 'child-output.mp4'))).mode & 0o777, 0o600);
    await assert.rejects(createPrivateEvidenceDirectory(directory), { code: 'EEXIST' });
  } finally {
    process.umask(previousUmask);
    await fs.rm(root, { recursive: true, force: true });
  }
});
