// Run the scenario's TypeScript against either the API fixture or an exported comparison.
// Nothing in a snapshot is interpreted as a program.
import { readFileSync } from 'node:fs'
import { deepStrictEqual, ok } from 'node:assert'
import { defaults, isSettings, portfolio } from '../ui/src/atlas/strategy/model.ts'
import { rate, solve } from '../ui/src/atlas/strategy/solver.ts'
import { example, run } from '../ui/src/atlas/systems/simulation.ts'

function snapshot(items, options, path) {
  const { best, series, states, edges } = solve(items, options, path)
  if (!best) throw Error('Infeasible path')
  const rates = items.map(a => Array.from({ length: options.horizon }, (_, w) => rate(a, w, options)))
  return { items, options, ...best, series, rates, states, edges }
}

function checkExport(data) {
  ok(data.schema === 'atlas.path/1' && isSettings(data.settings), 'Invalid comparison')
  ok(Array.isArray(data.path) && data.path.every(id => typeof id === 'string'))
  ok(Array.isArray(data.lost) && data.lost.every(id => typeof id === 'string'))
  const items = data.items.map(a => data.lost.includes(a.pool) ? { ...a, win: 0 } : a)
  const result = snapshot(items, data.settings)
  const fixed = snapshot(items, data.settings, data.path)
  for (const field of ['cost', 'score', 'series']) deepStrictEqual(fixed[field], data[field], field + ' disagrees with the forecast')
  deepStrictEqual(result.score, fixed.score, 'A better route exists under these settings')
  return { ...fixed, states: result.states, edges: result.edges }
}

function sample() {
  const read = file => JSON.parse(readFileSync(new URL('../api/internal/atlas/' + file + '.json', import.meta.url)))
  const book = portfolio(read('learning'), read('portfolio'))
  deepStrictEqual(book.errors, [])
  const { items } = book
  const seat = ['lease-broker', 'turn-queue', 'handoff-log', 'instructor-desk']
  deepStrictEqual(solve(items, defaults, seat.filter(id => id !== 'handoff-log')).best, null)
  const auto = snapshot(items, defaults)
  const low = { ...defaults, ignore: true }
  const runs = []
  for (const mode of ['handoff', 'review']) {
    for (const guard of [true, false]) for (const missing of [true, false]) {
      const { result, writes } = run({ ...example('app', mode), guard }, missing ? 'missing' : 'normal')
      runs.push({ mode, guard, missing, result, writes })
    }
  }
  const views = ['seat-handoff', 'bench-diagnostics', 'reference-checks'].map(id => {
    const { markets, paid, time, tam, revenue } = book.summary(id)
    return { markets: markets.map(m => m.name), paid, time, tam, revenue }
  })
  return { runs, views, paths: { seat: snapshot(items, defaults, seat), auto,
    lowFixed: snapshot(items, low, auto.ids), lowReplan: snapshot(items, low) } }
}

const source = process.argv[2]
const result = source ? { paths: { exported: checkExport(JSON.parse(readFileSync(source === '-' ? 0 : source, 'utf8'))) } } : sample()
process.stdout.write(JSON.stringify(result))
