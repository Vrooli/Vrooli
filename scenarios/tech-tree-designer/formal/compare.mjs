// Pipe one complete world (or an array of its pages) through the UI model.
// This command is read-only. Output is the same input that verify.py accepts.
import { readFileSync } from 'node:fs'
import { parseArgs } from 'node:util'
import { docKey, project } from '../ui/src/atlas/projection.ts'
import { defaults, isSettings, portfolio, record, settingsFor } from '../ui/src/atlas/strategy/model.ts'
import { capture } from '../ui/src/atlas/strategy/snapshot.ts'
import { solve } from '../ui/src/atlas/strategy/solver.ts'

function compare(pages, changes) {
  const world = pages[0]?.world
  if (!world?.id || !Number.isInteger(world.revision)) throw Error('Expected JSON from world load.')
  const docs = new Map()
  for (const page of pages) {
    if (page.world?.id !== world.id || page.world?.revision !== world.revision)
      throw Error('All pages must describe one world at the same revision.')
    for (const d of page.documents ?? []) {
      const key = docKey(d)
      if (docs.has(key)) throw Error('Overlapping pages. Check the world cursor.')
      docs.set(key, { kind: d.kind, id: d.id, revision: d.revision, data: JSON.parse(d.json) })
    }
  }
  if (docs.size !== (world.document_count ?? world.documentCount ?? 0))
    throw Error('Incomplete world. Include all pages without filters.')
  const records = [...docs.values()]
  const book = portfolio(project(records).tiles, records)
  if (book.errors.length) throw Error(book.errors.join(' '))
  if (!book.items.length) throw Error('No active shortlist. Estimate at least one release.')
  if (!record(changes) || Object.keys(changes).some(k => !Object.hasOwn(defaults, k)))
    throw Error('Use a JSON object containing forecast settings.')
  const options = { ...settingsFor(records), first: '', require: '', ...changes }
  if (!isSettings(options)) throw Error('Invalid forecast settings.')
  const { best } = solve(book.items, options)
  if (!best) throw Error('Infeasible path. Check the budget, dates and prerequisites.')
  return capture(world, book.items, options, best)
}

try {
  const { values } = parseArgs({ options: { settings: { type: 'string', default: '{}' } } })
  const data = JSON.parse(readFileSync(0, 'utf8'))
  const path = compare(Array.isArray(data) ? data : [data], JSON.parse(values.settings))
  process.stdout.write(JSON.stringify(path) + '\n')
} catch (error) {
  console.error(error instanceof SyntaxError ? 'Invalid JSON.' : error.message)
  process.exitCode = 1
}
