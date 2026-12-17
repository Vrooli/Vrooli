import { strict as assert } from 'node:assert'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join, relative } from 'node:path'
import test from 'node:test'
import { copyProductionModules, stageSettings } from './retain-runtime.mjs'

test('includes a peer omitted by pnpm list and refuses external links', t => {
  const root = mkdtempSync(join(tmpdir(), 'device-retain-'))
  t.after(() => rmSync(root, { recursive: true, force: true }))
  const source = join(root, 'source')
  const modules = join(source, 'ui/node_modules')
  const slot = name => join(modules, '.pnpm', name, 'node_modules')
  const connect = join(slot('connect'), 'connect')
  const peer = join(slot('protobuf'), '@bufbuild/protobuf')
  for (const dir of [connect, peer, join(slot('connect'), '@bufbuild'), slot('unrelated')]) {
    mkdirSync(dir, { recursive: true })
  }
  const link = (path, dest) => symlinkSync(relative(dirname(path), dest), path)
  link(join(modules, 'connect'), connect)
  link(join(slot('connect'), '@bufbuild/protobuf'), peer)
  writeFileSync(join(peer, 'index.js'), 'peer')
  const stage = join(root, 'stage')
  copyProductionModules(source, stage, modules, ['connect'])
  assert.equal(readFileSync(join(stage, relative(source, slot('connect')), '@bufbuild/protobuf/index.js'), 'utf8'), 'peer')
  assert.equal(existsSync(join(stage, relative(source, slot('unrelated')))), false)
  link(join(connect, 'outside'), root)
  assert.throws(() => copyProductionModules(source, join(root, 'invalid'), modules, ['connect']), /escapes/)
})

test('stages reviewed policy only, without other scenario metadata or host paths', t => {
  const root = mkdtempSync(join(tmpdir(), 'device-settings-'))
  t.after(() => rmSync(root, { recursive: true, force: true }))
  const source = join(root, '.vrooli')
  const stage = join(root, 'release')
  mkdirSync(source)
  const config = join(source, 'config.json')
  const schema = readFileSync(new URL('../.vrooli/config.schema.json', import.meta.url))
  writeFileSync(join(source, 'config.schema.json'), schema)
  writeFileSync(join(source, 'service.json'), '{}')
  const settings = { verification_require_lease: true, verification_local_slots: 2 }
  writeFileSync(config, JSON.stringify({ settings }))
  stageSettings(root, stage)
  assert.equal(existsSync(join(stage, '.vrooli')), false)
  assert.deepEqual(JSON.parse(readFileSync(join(stage, 'settings/config.json'))), { settings })
  assert.deepEqual(readFileSync(join(stage, 'settings/config.schema.json')), schema)
  settings.sidecar_driver_dir = '/local/path'
  writeFileSync(config, JSON.stringify({ settings }))
  assert.throws(() => stageSettings(root, join(root, 'invalid')), /unsupported retained setting/)
  writeFileSync(join(source, 'config.schema.json'), '{}')
  assert.throws(() => stageSettings(root, join(root, 'wrong')), /unreviewed/)
})
