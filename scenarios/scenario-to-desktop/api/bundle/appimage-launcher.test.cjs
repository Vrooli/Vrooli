const { test } = require('node:test')
const assert = require('node:assert/strict')
const { existsSync, mkdtempSync, mkdirSync, rmSync, statSync, writeFileSync } = require('node:fs')
const { spawnSync } = require('node:child_process')
const { tmpdir } = require('node:os')
const { join } = require('node:path')
const afterPack = require('../../templates/vanilla/scripts/after-pack').default

function installer(t) {
  const root = mkdtempSync(join(tmpdir(), 'Device Control installer '))
  t.after(() => rmSync(root, { recursive: true, force: true }))
  const dir = join(root, 'resources/bundle/runtime', 'linux-' + process.arch)
  mkdirSync(dir, { recursive: true })
  writeFileSync(join(dir, 'runtime'), '#!/bin/sh\n[ "$1" = --browser-sandbox-helper ] || exit 3\necho /trusted/helper\n', { mode: 0o700 })
  writeFileSync(join(root, 'chrome-sandbox'), 'unprivileged copy')
  writeFileSync(join(root, 'control'), '#!/bin/sh\n[ -z "$NODE_OPTIONS" ] && [ -z "$ELECTRON_DISABLE_SANDBOX" ] || exit 4\nprintf "%s\\n" "$CHROME_DEVEL_SANDBOX" "$@"\n', { mode: 0o700 })
  const context = { appOutDir: root, electronPlatformName: 'linux', packager: { executableName: 'control', config: {} } }
  const descriptor = join(root, 'resources/bundle/bundle.json')
  writeFileSync(descriptor, JSON.stringify({ services: [{ env: { PLAYWRIGHT_BROWSERS_PATH: 'resources/managed-browser/runtime' } }] }))
  return { context, root, descriptor }
}

test('managed AppImage delegates sandbox selection and preserves argument boundaries', {
  skip: process.platform !== 'linux' || !['x64', 'arm64'].includes(process.arch),
}, async (t) => {
  const previous = process.umask(0o002)
  t.after(() => process.umask(previous))
  const { context, root } = installer(t)
  await afterPack(context)
  assert.equal(existsSync(join(root, 'chrome-sandbox')), false)
  // Simulate the fresh tree electron-builder creates after this hook.
  const stage = join(root, 'stage')
  mkdirSync(stage)
  assert.equal(statSync(stage).mode & 0o777, 0o700)
  const run = (...args) => spawnSync(join(root, 'AppRun'), args, {
    encoding: 'utf8',
    env: { PATH: '/usr/bin:/bin', CHROME_DEVEL_SANDBOX: '/unverified', ELECTRON_DISABLE_SANDBOX: '1', NODE_OPTIONS: 'override' },
  })
  const res = run('--smoke-test', 'first value', 'second value')
  assert.equal(res.status, 0, res.stderr)
  assert.equal(res.stdout, '/trusted/helper\n--smoke-test\nfirst value\nsecond value\n')
  for (const arg of ['--no-sandbox', '--disable-setuid-sandbox', '--renderer-cmd-prefix=cmd']) {
    assert.notEqual(run(arg).status, 0, arg)
  }
})

test('leave unrelated packages alone and preserve installer agreements', async t => {
  const { context, descriptor, root } = installer(t)
  context.packager.config.appImage = { license: 'terms.txt' }
  await assert.rejects(afterPack(context), /agreements/)
  writeFileSync(descriptor, JSON.stringify({ services: [{ id: 'api' }] }))
  await afterPack(context)
  assert.equal(existsSync(join(root, 'AppRun')), false)
  assert.equal(existsSync(join(root, 'chrome-sandbox')), true)
})
