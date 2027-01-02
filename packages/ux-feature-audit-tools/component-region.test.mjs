import {test} from 'node:test'
import assert from 'node:assert/strict'
import {mkdtempSync, writeFileSync, rmSync} from 'node:fs'
import {tmpdir} from 'node:os'
import {join} from 'node:path'
import {spawnSync} from 'node:child_process'
import {fileURLToPath} from 'node:url'
import {componentRegion, listRegions, previewModule} from './component-region.mjs'

function fixture(t, source) {
  const dir = mkdtempSync(join(tmpdir(), 'component-region-'))
  t.after(() => rmSync(dir, {recursive:true, force:true}))
  const consumer = join(dir, 'View.tsx')
  writeFileSync(consumer, source)
  return {consumer, entry:join(dir,'test','preview.tsx')}
}

function extract(t, source, options = {}) {
  return componentRegion({...fixture(t, source), component:'Reader', ...options})
}

test('preserves nested content, named imports and props, ignoring comments', t => {
  const jsx = '<Reader readOnly icon={<Icon />}><Body /></Reader>'
  const result = extract(t, "import { Pane as Reader } from './Pane'\n// <Reader />\nconst view = " + jsx)
  assert.equal(result.jsx, jsx)
  assert.equal(result.importSource, 'import { Pane as Reader } from "../Pane"')
  assert.equal(result.props.readOnly, 'true')
})

test('rejects substitutions, lost props, ambiguous instances and shadowed imports', t => {
  assert.throws(() => extract(t, "import { Mock as Reader } from './Reader'; const view = <Reader/>", {exported:'default'}), /Expected export/)
  assert.throws(() => extract(t, "import type Reader from './Reader'; const view = <Reader/>"), /type-only/)
  const head = "import Reader from './Reader'; "
  assert.throws(() => extract(t, head + 'const view = <Mock/>'), /found 0/)
  assert.throws(() => extract(t, head + 'const view = <Reader/>', {from:'./Original'}), /Expected .\/Original/)
  assert.throws(() => extract(t, head + 'const view = <Reader/>', {required:['focusEventId']}), /focusEventId/)
  assert.throws(() => extract(t, head + 'const view = <><Reader/><Reader/></>'), /found 2/)
  assert.throws(() => extract(t, head + 'function view(Reader) {return <Reader/>}'), /imported component/)
})

test('protects explicit bindings and enabled flags from ambiguous overrides', t => {
  const render = attrs => extract(t, "import Reader from './Pane'; const view = <Reader " + attrs + " />",
    {required:['id'], enabled:['readOnly']})
  render('{...defaults} id={session.id} readOnly={true}')
  render('id={id} readOnly')
  for (const flag of ['', 'readOnly={false}', 'readOnly="true"', 'readOnly={flag}', 'readOnly readOnly']) {
    assert.throws(() => render('id={id} ' + flag), /readOnly/)
  }
  assert.throws(() => render('id={id} {...defaults} readOnly'), /override id/)
  assert.throws(() => render('readOnly {...defaults} id={id}'), /override readOnly/)
  for (const id of ['null', 'undefined']) assert.throws(() => render('readOnly id={' + id + '}'), /value for id/)
})

test('discovers imported regions and identifies the bindings needed for an isolated preview', t => {
  const files = fixture(t, `import {Pane as Reader} from './Pane'
import {Button} from '@ui/shared'
import type Preview from './Preview'
function View({session, select, enabled}) {
  const target = session.id
  return <Button><Reader id={target} options={{enabled}} onSelect={(event) => {
    const value = event.id
    select(value, session.id)
  }}/><Preview /></Button>
}
function Other(Reader) { return <Reader/> }`)
  const [region] = listRegions(files.consumer)
  assert.deepEqual(region, {component:'Reader', lines:[6], from:'./Pane', exported:'Pane',
    inputs:['target','enabled','select','session']})
  assert.deepEqual(listRegions(files.consumer, {all:true}).map(r => r.component), ['Button','Reader'])
  assert.equal(listRegions(files.consumer).length, 1)
  assert.throws(() => componentRegion({...files, component:'Reader'}), /found 2/)
})

test('carries nested production imports into the preview without unrelated or shadowed bindings', t => {
  const files = fixture(t, `import Layout, {Unused} from './Layout'
import {MessagePane as Reader, Debug} from './reader'
import * as Icons from '@ui/icons'
import label from '../copy'
import type {Session} from './state'
import Button from './Button'
function Page({row, onOpen}) {
  return <Layout title={label(row)}><Reader session={row as Session} icon={<Icons.Chat/>}/>
    {row.items.map(Button => <Button onClick={onOpen}/>)}
  </Layout>
}`)
  const region = componentRegion({...files, component:'Layout'})
  assert.deepEqual(region.inputs, ['row', 'onOpen'])
  assert.deepEqual(region.importSource.split('\n'), [
    'import Layout from "../Layout"',
    'import label from "../../copy"',
    'import { MessagePane as Reader } from "../reader"',
    'import type { Session } from "../state"',
    'import * as Icons from "@ui/icons"',
  ])
  const [layout] = listRegions(files.consumer)
  assert.deepEqual(layout.inputs, region.inputs)
  assert.deepEqual(layout.imports, ['label', 'Reader', 'Session', 'Icons'])
})

test('wires only the required fixture values without executing browser code', t => {
  const files = fixture(t, `import Reader from './Pane'
import {Icon} from './Icons'
function Page({row, select}) { return <Reader icon={<Icon/>} row={row} onSelect={select}/> }`)
  const region = componentRegion({...files, component:'Reader'})
  const sample = join(files.consumer, '..', 'sample.ts')
  writeFileSync(sample, 'export const row = window.sample; export function select() {} export const unused = 0')
  const source = previewModule(region, files.entry, sample)
  assert.ok(source.includes('import { row, select } from "../sample.ts"'))
  assert.ok(source.includes('import { Icon } from "../Icons"'))
  assert.ok(source.includes('return (' + region.jsx + ')'))
  assert.ok(!source.includes('unused'))
  writeFileSync(sample, 'export interface row {} export declare function select(): void')
  assert.throws(() => previewModule(region, files.entry, sample), /Missing fixture exports .*row, select/)
})

test('preview CLI rejects a disabled preservation flag before emitting source', t => {
  const {consumer, entry} = fixture(t, "import Reader from './Pane'; const pane = <Reader readOnly={false}/>")
  const script = fileURLToPath(new URL('./component-region.mjs', import.meta.url))
  const run = spawnSync(process.execPath, [script, consumer, 'Reader', entry, 'readOnly=true'], {encoding:'utf8'})
  assert.equal(run.status, 1)
  assert.equal(run.stdout, '')
  assert.match(run.stderr, /Expected literal true for readOnly/)
})

test('repeated invocations retain line locations without guessing which inputs to use', t => {
  const {consumer} = fixture(t, "import Reader from './Pane'\nconst one = <Reader/>\nconst two = <Reader/>")
  assert.deepEqual(listRegions(consumer), [{component:'Reader', lines:[2,3], from:'./Pane', exported:'default'}])
})

test('selects one opening line and checks only its own bindings and protected props', t => {
  const files = fixture(t, `import Reader from './Pane'
const first = (active) => <Reader data={active} />
const second = (saved) => <Reader
  data={saved} readOnly />`)
  const select = line => componentRegion({...files, component:'Reader', line, enabled:['readOnly']})
  const [active, saved] = listRegions(files.consumer)[0].lines
  assert.deepEqual(select(saved).inputs, ['saved'])
  assert.throws(() => select(active), /Missing explicit Reader prop readOnly/)
  assert.throws(() => select(saved + 1), /found 0.*2, 3/)
  assert.throws(() => select(undefined), /found 2.*--line=N/)
})

test('an opening line cannot resolve same-line duplicates or shadowed components', t => {
  const head = "import Reader from './Pane'\n"
  assert.throws(() => extract(t, head + 'const x = <><Reader/><Reader/></>', {line:2}), /found 2/)
  assert.throws(() => extract(t, head + 'function view(Reader) {return <Reader/>}', {line:2}), /imported component/)
})

test('keeps the original fallback and prefill handler connected', t => {
  const render = jsx => extract(t, "import Reader from './Pane'; const view = " + jsx,
    {bindings: {children:'brief', onPrefill:'onPrefill'}})
  render('<Reader onPrefill={onPrefill}>\n {/* text fallback */} {brief}\n</Reader>')
  render('<Reader onPrefill={onPrefill} children={brief}/>')
  for (const children of ['', 'placeholder', '{null}', '{preview}', '{brief}<span/>']) {
    assert.throws(() => render('<Reader onPrefill={onPrefill}>' + children + '</Reader>'), /children/)
  }
  for (const handler of ['onPrefill', 'onPrefill="onPrefill"', 'onPrefill={() => {}}', 'onPrefill={noop}']) {
    assert.throws(() => render('<Reader ' + handler + '>{brief}</Reader>'), /onPrefill/)
  }
  assert.throws(() => render('<Reader onPrefill={onPrefill} children={brief}>{preview}</Reader>'), /children/)
  assert.throws(() => render('<Reader onPrefill={onPrefill} {...rest}>{brief}</Reader>'), /onPrefill/)
})
