import { fields, questions, readThreads, type Thread } from './records'
import type { Document } from '../model'

// Keep the palette and Understanding on one set of readable records. Index once
// per immutable snapshot without building release or provider graphs on a keypress.
const memo = new WeakMap<Document[], Map<string, Thread>>()
export function searchableThreads(docs: Document[]) {
  let threads = memo.get(docs)
  if (!threads) {
    threads = readThreads(docs).threads
    memo.set(docs,threads)
  }
  return threads.values()
}

function* passages(thread: Thread): Generator<[string,string]> {
  const { thought, beliefs, decisions, outcomes, evidence } = thread
  yield ['Thought',thought.body]
  for (const [index,item] of decisions.entries()) {
    const when = index ? 'Earlier ' : ''
    yield [when+'Decision',item.choice]
    yield [when+'Reason',item.reason]
    yield [when+'Reconsider when',item.trigger]
  }
  for (const item of outcomes) {
    yield ['Outcome',item.finding]
    yield ['Outcome source',item.source]
  }
  for (const item of evidence) {
    yield ['Evidence · '+item.at.slice(0,10),item.finding]
    yield ['Evidence source',item.source]
  }
  for (const [index,item] of beliefs.entries()) {
    for (const field of fields) {
      const text = item.structure[field]
      if (text) yield [(index ? 'Earlier ' : '')+questions[field],text]
    }
  }
  yield ['Source',thought.reference]
  yield ['Author',thought.by]
}

export function findPassage(thread: Thread, query: string) {
  const needle = query.trim().replace(/\s+/g,' ').toLowerCase()
  if (!needle) return
  let best: {score:number; field:string; excerpt:string} | undefined
  for (const [field,raw] of passages(thread)) {
    const text = raw.trim().replace(/\s+/g,' ')
    const index = text.toLowerCase().indexOf(needle)
    if (index < 0) continue
    const score = index ? 2 : text.length===needle.length ? 5 : 4
    if (best && best.score >= score) continue
    const start = Math.max(0,index-32)
    const end = start+120
    const excerpt = (start ? '…' : '')+text.slice(start,end)+(end < text.length ? '…' : '')
    best = {score,field,excerpt}
  }
  return best
}
