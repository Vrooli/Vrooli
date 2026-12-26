// Usage: node proofs/check.mjs /path/to/signal/quality.js
import assert from 'node:assert/strict'
import {execFileSync} from 'node:child_process'
import {readFileSync} from 'node:fs'
import {fileURLToPath} from 'node:url'
import {dirname, join} from 'node:path'
import vm from 'node:vm'

const source = process.argv[2]
assert(source, 'Pass the path to Signal quality.js')
const browser = vm.createContext({})
for (const name of ['audio.js', 'data.js']) {
  vm.runInContext(readFileSync(join(dirname(source), name), 'utf8'), browser)
}
const inputs = vm.runInContext('works.flatMap(w => w.cuts.map(c => levels[c.id]))', browser)
const args = inputs.map(row => (row ?? ['', '']).map(value => {
  if (!value || !Number.isFinite(Number(value))) return ''
  assert(Number.isInteger(Number(value)*10), 'Expected tenths')
  return Number(value)*10
}).join(','))
browser.window = browser
vm.runInContext(readFileSync(source, 'utf8'), browser, {filename: source})
const cases = execFileSync('lean', ['--run', fileURLToPath(new URL('Trust.lean', import.meta.url)), ...args],
  {encoding: 'utf8'}).trim().split('\n').map(line => JSON.parse(line))
const tenths = value => value === null ? null : value / 10
for (const [kind, a, b, result] of cases) {
  if (kind === 'latest') {
    const history = [{scores:{Story:a}}, {scores:{Overall:10}}, {}, {scores:{Story:b}}]
    assert.equal(browser.Q.latest(history, 'Story'), result ?? undefined, JSON.stringify(history))
    assert.equal(browser.Q.latest(history, 'Overall'), 10)
    assert.equal(browser.Q.latest(history, 'Sound'), undefined)
  } else {
    assert.equal(kind, 'peakFlag')
    const reading = [tenths(a), tenths(b)]
    assert.equal(browser.Q.peakFlag(reading), result, JSON.stringify(reading))
  }
}
assert.equal(cases.length, 162 + inputs.length)
console.log(`${cases.length} Lean cases passed against ${source}`)
