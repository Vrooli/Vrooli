import test from 'node:test'
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { copyFileSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, symlinkSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'

test('a Vite failure after writing output leaves the served entry and chunks intact', t => {
  const root = mkdtempSync(join(tmpdir(),'pm-stage-'))
  t.after(() => rmSync(root,{recursive:true,force:true}))
  mkdirSync(join(root,'scripts'))
  copyFileSync(new URL('./build-ui.mjs',import.meta.url),join(root,'scripts/build-ui.mjs'))
  symlinkSync(fileURLToPath(new URL('../node_modules',import.meta.url)),join(root,'node_modules'),'dir')
  const build = (...args) => spawnSync(process.execPath,['scripts/build-ui.mjs',...args],{cwd:root,encoding:'utf8'})
  const read = path => readFileSync(join(root,'dist',path),'utf8')
  const put = (path,text) => writeFileSync(join(root,path),text)
  put('index.html','<script type="module" src="/main.js"></script>')
  put('main.js','console.log("first")')
  const first = build()
  assert.equal(first.status,0,first.stderr)
  const old = read('index.html')
  const asset = old.match(/src="\/(assets\/[^"]+)"/)[1]
  put('main.js','console.log("second")')
  put('fail.mjs',`export default {plugins:[{name:'late-failure',writeBundle(){throw new Error('after output')}}]}`)
  const failed = build('--config','fail.mjs')
  assert.notEqual(failed.status,0)
  assert.match(failed.stderr,/after output/)
  assert.equal(read('index.html'),old)
  assert.match(read(asset),/first/)
  assert.equal(build().status,0)
  assert.notEqual(read('index.html'),old)
  assert.match(read(asset),/first/)
  assert.ok(!readdirSync(root).some(name => name.startsWith('.vite-stage-')))
})
