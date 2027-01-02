import { strict as assert } from 'node:assert'
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { test } from 'node:test'
import {
  LOCK_SCHEMA,
  artifactFor,
  declaredTools,
  diskName,
  freezeHostTools,
  hostToolComponents,
  loadCatalog,
  loadLock,
  normalizeTarget,
  stageHostTools,
  verifyHostTools,
  verifyLock,
} from './stage-host-tools.mjs'

const catalog = loadCatalog()
const scenarioRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..')

// provisionedSource builds a source directory holding exactly the files the
// catalog declares for one target platform, as an operator would provision.
function provisionedSource(platform) {
  const target = normalizeTarget(platform)
  const dir = mkdtempSync(join(tmpdir(), 'device-control-tools-src-'))
  for (const component of hostToolComponents(catalog)) {
    const artifact = artifactFor(component, target)
    assert.ok(artifact, `catalog declares no artifact for ${component.name} on ${platform}`)
    for (const file of artifact.files) {
      const name = diskName(file, target)
      writeFileSync(join(dir, name), `#!/bin/sh\necho ${name}\n`, { mode: 0o755 })
    }
  }
  return dir
}

function destination() {
  return join(mkdtempSync(join(tmpdir(), 'device-control-tools-')), 'resources/host-tools')
}

test('the declared tools are the component catalog host tools', () => {
  assert.deepEqual(declaredTools(), ['adb', 'ffmpeg', 'ffprobe'])
  assert.equal(loadCatalog().schema, 'device-control.strategy.components/v1')
})

// The catalog the stager reads and the operator declaration must name the same
// tools, so a new host binary is declared in one place or this fails.
test('the catalog host tools match the service manifest declaration', () => {
  const manifest = JSON.parse(readFileSync(join(scenarioRoot, '.vrooli', 'service.json'), 'utf8'))
  assert.deepEqual(declaredTools(), (manifest.hostTools ?? []).map((tool) => tool.name))
})

test('every declared host tool has at least one artifact', () => {
  for (const component of hostToolComponents(catalog)) {
    assert.ok((component.artifacts ?? []).length > 0, `${component.name} declares no artifact`)
  }
})

test('normalizeTarget accepts OS aliases and the host default', () => {
  assert.deepEqual(normalizeTarget('darwin-arm64'), { os: 'macos', arch: 'arm64' })
  assert.deepEqual(normalizeTarget('macos-amd64'), { os: 'macos', arch: 'amd64' })
  assert.deepEqual(normalizeTarget('windows'), { os: 'windows', arch: normalizeTarget(undefined).arch })
  assert.throws(() => normalizeTarget('plan9-amd64'), /unknown platform/)
  assert.throws(() => normalizeTarget('linux-mips'), /unknown platform architecture/)
})

test('staging linux copies the declared set and verifies', (t) => {
  const src = provisionedSource('linux-amd64')
  t.after(() => rmSync(src, { recursive: true, force: true }))
  const dest = destination()
  const staged = stageHostTools({ source: src, destination: dest, platform: 'linux-amd64' })
  assert.equal(staged, dest)
  const release = verifyHostTools(dest, { platform: 'linux-amd64' })
  assert.deepEqual(release.platform, { os: 'linux', arch: 'amd64' })
  assert.equal(release.release, false)
  assert.ok(release.tools.adb.files.some((file) => file.name === 'adb'))
})

test('staging windows carries the adb executable and its sidecar DLLs', (t) => {
  const src = provisionedSource('windows-amd64')
  t.after(() => rmSync(src, { recursive: true, force: true }))
  const dest = destination()
  stageHostTools({ source: src, destination: dest, platform: 'windows-amd64' })
  const release = verifyHostTools(dest, { platform: 'windows-amd64' })
  const names = release.tools.adb.files.map((file) => file.name).sort()
  assert.deepEqual(names, ['AdbWinApi.dll', 'AdbWinUsbApi.dll', 'adb.exe'])
  assert.equal(release.tools.adb.executable, 'adb.exe')
  // The platform-agnostic media tools gain the Windows executable suffix.
  assert.ok(release.tools.ffmpeg.files.some((file) => file.name === 'ffmpeg.exe'))
})

test('staging refuses an undeclared platform so it cannot ship a guessed binary', (t) => {
  const src = mkdtempSync(join(tmpdir(), 'device-control-tools-src-'))
  t.after(() => rmSync(src, { recursive: true, force: true }))
  assert.throws(() => stageHostTools({ source: src, destination: destination(), platform: 'linux-arm64' }), /adb has no artifact/)
})

test('staging refuses a windows source missing the adb sidecar DLLs', (t) => {
  const src = mkdtempSync(join(tmpdir(), 'device-control-tools-src-'))
  t.after(() => rmSync(src, { recursive: true, force: true }))
  for (const name of ['adb.exe', 'ffmpeg.exe', 'ffprobe.exe']) writeFileSync(join(src, name), `#!/bin/sh\necho ${name}\n`, { mode: 0o755 })
  assert.throws(() => stageHostTools({ source: src, destination: destination(), platform: 'windows-amd64' }), /missing AdbWinApi.dll/)
})

test('verification rejects a tampered staged tool', (t) => {
  const src = provisionedSource('linux-amd64')
  t.after(() => rmSync(src, { recursive: true, force: true }))
  const dest = destination()
  stageHostTools({ source: src, destination: dest, platform: 'linux-amd64' })
  writeFileSync(join(dest, 'adb'), '#!/bin/sh\necho tampered\n', { mode: 0o755 })
  assert.throws(() => verifyHostTools(dest, { platform: 'linux-amd64' }), /digest mismatch for adb/)
})

test('verification rejects a tree staged for another platform', (t) => {
  const src = provisionedSource('linux-amd64')
  t.after(() => rmSync(src, { recursive: true, force: true }))
  const dest = destination()
  stageHostTools({ source: src, destination: dest, platform: 'linux-amd64' })
  assert.throws(() => verifyHostTools(dest, { platform: 'macos-amd64' }), /is for linux-amd64/)
})

test('restaging over a prior valid tree replaces it', (t) => {
  const src = provisionedSource('linux-amd64')
  t.after(() => rmSync(src, { recursive: true, force: true }))
  const dest = destination()
  stageHostTools({ source: src, destination: dest, platform: 'linux-amd64' })
  assert.doesNotThrow(() => stageHostTools({ source: src, destination: dest, platform: 'linux-amd64' }))
  assert.doesNotThrow(() => verifyHostTools(dest, { platform: 'linux-amd64' }))
})

test('freeze pins the reviewed bytes and a release staging enforces the pin', (t) => {
  const src = provisionedSource('linux-amd64')
  t.after(() => rmSync(src, { recursive: true, force: true }))
  const lockPath = join(mkdtempSync(join(tmpdir(), 'device-control-lock-')), 'host-tools.lock.json')
  const lock = freezeHostTools({ source: src, platform: 'linux-amd64', lockPath })
  assert.equal(lock.schema, LOCK_SCHEMA)
  assert.match(lock.platforms['linux-amd64'].tools.adb.files.adb, /^[0-9a-f]{64}$/)

  const dest = destination()
  stageHostTools({ source: src, destination: dest, platform: 'linux-amd64', lock, requirePin: true })
  const release = verifyHostTools(dest, { platform: 'linux-amd64' })
  assert.equal(release.release, true)
  assert.doesNotThrow(() => verifyLock(dest, { platform: 'linux-amd64', lock }))

  // A swapped byte no longer matches the reviewed pin.
  writeFileSync(join(src, 'adb'), '#!/bin/sh\necho swapped\n', { mode: 0o755 })
  assert.throws(
    () => stageHostTools({ source: src, destination: destination(), platform: 'linux-amd64', lock, requirePin: true }),
    /is not the reviewed pin/,
  )
})

test('a release staging ships only the reviewed tools and leaves the rest host-provided', (t) => {
  const src = mkdtempSync(join(tmpdir(), 'device-control-tools-src-'))
  t.after(() => rmSync(src, { recursive: true, force: true }))
  // The operator provisions and reviews only adb.
  writeFileSync(join(src, 'adb'), '#!/bin/sh\necho adb\n', { mode: 0o755 })
  const lockPath = join(mkdtempSync(join(tmpdir(), 'device-control-lock-')), 'host-tools.lock.json')
  const lock = freezeHostTools({ source: src, platform: 'linux-amd64', lockPath })
  assert.deepEqual(Object.keys(lock.platforms['linux-amd64'].tools), ['adb'])

  const dest = destination()
  stageHostTools({ source: src, destination: dest, platform: 'linux-amd64', lock, requirePin: true })
  const release = verifyHostTools(dest, { platform: 'linux-amd64' })
  assert.deepEqual(Object.keys(release.tools), ['adb'])
  assert.deepEqual(release.host_provided, ['ffmpeg', 'ffprobe'])
  assert.ok(existsSync(join(dest, 'adb')))
  assert.ok(!existsSync(join(dest, 'ffmpeg')), 'an unreviewed tool is never shipped')
  assert.doesNotThrow(() => verifyLock(dest, { platform: 'linux-amd64', lock }))
})

test('a release staging refuses a platform with no reviewed pin', (t) => {
  const src = provisionedSource('linux-amd64')
  t.after(() => rmSync(src, { recursive: true, force: true }))
  const lock = { schema: LOCK_SCHEMA, platforms: {} }
  assert.throws(
    () => stageHostTools({ source: src, destination: destination(), platform: 'linux-amd64', lock, requirePin: true }),
    /no reviewed pin for linux-amd64/,
  )
})

test('loadLock returns an empty lock when the file is absent', () => {
  const lock = loadLock(join(tmpdir(), 'device-control-does-not-exist', 'lock.json'))
  assert.equal(lock.schema, LOCK_SCHEMA)
  assert.deepEqual(lock.platforms, {})
})

// The committed lock is a reviewed pin; it must stay well-formed and name only
// declared host tools so a release staging can trust it.
test('the committed reviewed lock is well-formed against the catalog', () => {
  const lock = loadLock()
  assert.equal(lock.schema, LOCK_SCHEMA)
  const names = new Set(declaredTools())
  for (const [platform, entry] of Object.entries(lock.platforms)) {
    assert.match(platform, /^(linux|macos|windows)-(amd64|arm64)$/, `unexpected platform ${platform}`)
    for (const [tool, record] of Object.entries(entry.tools ?? {})) {
      assert.ok(names.has(tool), `${tool} is not a declared host tool`)
      assert.ok(Object.keys(record.files ?? {}).length > 0, `${tool} pins no files`)
    }
  }
})

// adb is pinned for every platform the catalog declares it for, from the
// official Platform-Tools r37.0.3 archive.
test('the committed pin covers adb on every declared platform', () => {
  const lock = loadLock()
  for (const platform of ['linux-amd64', 'macos-amd64', 'macos-arm64', 'windows-amd64']) {
    const record = lock.platforms[platform]?.tools?.adb
    assert.ok(record, `${platform} adb must be reviewed and pinned`)
    for (const digest of Object.values(record.files)) assert.match(digest, /^[0-9a-f]{64}$/)
  }
})
