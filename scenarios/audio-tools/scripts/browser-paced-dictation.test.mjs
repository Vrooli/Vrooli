import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdtemp, readdir, rm, writeFile } from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

const runner = fileURLToPath(new URL('./browser-paced-dictation.mjs', import.meta.url));

test('only edit delivery accepts and requires an original transcript file', () => {
  for (const mode of ['review', 'edit']) {
    const result = spawnSync(process.execPath, [runner, '--consumer', 'pan', '--delivery', mode,
      '--capture-at-least-ms', '1000', '--chrome', '/missing', '--expected-text', 'example',
      ...(mode === 'edit' ? [] : ['--original-text-file', runner])], {encoding: 'utf8'});
    assert.equal(result.status, 1);
    assert.match(result.stderr, /--original-text-file/);
  }
});

test('a signalled Chrome launch in a deep workspace reports the failure and releases the profile',
  { skip: process.platform !== 'linux' }, async (t) => {
    const dir = await mkdtemp(path.join(os.tmpdir(), 'chrome-' + 'x'.repeat(100)));
    t.after(() => rm(dir, { recursive: true, force: true }));
    const chrome = path.join(dir, 'chrome');
    await writeFile(chrome, `#!/bin/sh
if [ "$TMPDIR" = "$LONG_DIR" ]; then
  echo 'socket path too long' >&2
  exit 42
fi
echo 'launch interrupted' >&2
kill -TERM $$
`, { mode: 0o700 });
    const result = spawnSync(process.execPath, [runner, '--chrome', chrome, '--attempts', '1'], {
      env: { ...process.env, TMPDIR: dir, LONG_DIR: dir }, encoding: 'utf8', timeout: 5000,
    });
    assert.ifError(result.error);
    assert.equal(result.status, 1);
    assert.match(result.stderr, /SIGTERM.*launch interrupted/);
    assert.deepEqual(await readdir(dir), ['chrome']);
  });

test('speaker cause assertions require a known reason and review or rejection in Pan', () => {
  for (const [mode, cause] of [['review', 'private'], ['direct', 'speaker_mismatch'], ['rejected', 'separation_unavailable']]) {
    const result = spawnSync(process.execPath, [runner, '--consumer', 'pan', '--delivery', mode,
      '--expect-speaker-cause', cause, '--capture-at-least-ms', '1000', '--chrome', '/missing',
      ...(mode === 'rejected' ? [] : ['--expected-text', 'example'])], {encoding: 'utf8'});
    assert.equal(result.status, 1);
    assert.match(result.stderr, /Invalid --expect-speaker-cause/);
  }
});
