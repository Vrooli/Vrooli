import { affected } from './measures'
import { fields, questions, type ContextIndex, type Field, type Structure, type Thread, type Understanding } from './records'

const normalized = (text: string) => text.normalize('NFKC').toLowerCase().replace(/[^\p{L}\p{N}]+/gu,' ').trim()
export interface Mention {
  id: string; name: string; system: boolean; reason: string
}
function mention(index: ContextIndex, id: string, system: boolean, reason: string): Mention {
  const item = system ? index.bySystem.get(id) : index.tree.byId.get(id)
  return {id, name:item?.name ?? id, system, reason}
}

export function findTopics(index: ContextIndex, query: string, limit = 12) {
  const text = normalized(query)
  if (!text) return []
  const result: Mention[] = []
  for (const item of index.bySystem.values()) {
    if (normalized(item.name + ' ' + item.id).includes(text)) result.push(mention(index, item.id, true, 'System'))
    if (result.length >= limit/2) break
  }
  for (const tile of index.tree.byId.values()) {
    if (normalized([tile.name,...(tile.aliases ?? [])].join(' ')).includes(text) && index.tree.has(tile.id)) {
      result.push(mention(index, tile.id, false, index.tree.byId.get(tile.parent)?.name ?? 'Sector'))
    }
    if (result.length >= limit) break
  }
  return result
}

function mentions(index: ContextIndex, body: string) {
  const text = ' ' + normalized(body) + ' '
  const tokens = new Set(text.split(' '))
  const matches = (name: string) => {
    const value = normalized(name)
    return value.length > 2 && tokens.has(value.split(' ')[0] ?? '') && text.includes(' '+value+' ')
  }
  const candidates: Mention[] = []
  for (const item of index.bySystem.values()) {
    if (matches(item.name) || matches(item.id)) candidates.push(mention(index, item.id, true, 'Named system'))
    if (candidates.length >= 5) break
  }
  for (const tile of index.tree.byId.values()) {
    if ((matches(tile.name) || tile.aliases?.some(matches)) && index.tree.has(tile.id)) {
      candidates.push(mention(index, tile.id, false, index.tree.byId.get(tile.parent)?.name ?? 'Named sector'))
    }
    if (candidates.length >= 10) break
  }
  const named = new Set(candidates.filter(c => c.system).map(c => c.id))
  const extra = new Map<string,Mention>()
  for (const id of named) {
    const system = index.bySystem.get(id)
    if (!system) continue
    for (const other of index.bySystem.values()) {
      if (named.has(other.id)) continue
      if (other.dependencies.includes(id)) extra.set(other.id,mention(index,other.id,true,'Uses '+system.name))
      else if (system.dependencies.includes(other.id)) extra.set(other.id,mention(index,other.id,true,'Used by '+system.name))
    }
  }
  return {candidates, neighbors:[...extra.values()].slice(0,5)}
}

const cue: Record<Field, RegExp> = {
  hypothesis: /\b(maybe|might|should|could|believe|hypothesis|propose|what if)\b/i,
  alternative: /\b(alternative|retain|instead|another option|or keep)\b/i,
  assumption: /\b(assuming|assume|assumption|provided that|depends on)\b/i,
  benefit: /\b(benefit|improve|save|reduce|faster|cheaper|simplify)\b/i,
  risk: /\b(risk|however|counterargument|concern|unless|could fail)\b/i,
  unknown: /\?|\b(unknown|unclear|open question|unsure|whether)\b/i,
  investigation: /\b(test|examine|investigate|check|compare|research|measure)\b/i,
  trigger: /\b(revisit|reconsider|once|as soon as|trigger)\b/i,
}

/** A transparent, offline draft. Prefer exact quotes and make unsupported inferences
 * questions or proposals. A candidate does not become evidence by being suggested. */
export function suggest(index: ContextIndex, body: string) {
  const {candidates,neighbors} = mentions(index,body)
  const quotes = body.split(/(?<=[.?!])\s+|\n+/).map(s => s.trim()).filter(Boolean)
  const shape: Structure = {}
  for (const field of fields) {
    const label = questions[field].toLowerCase()
    const line = quotes.find(s => s.toLowerCase().startsWith(label)) ?? quotes.find(s => cue[field].test(s))
    if (line) shape[field] = line.slice(0,700)
  }
  shape.hypothesis ??= quotes[0]?.slice(0,700) ?? ''
  const topic = candidates[0]?.name
  const object = topic ? ' for ' + topic : ''
  shape.alternative ??= 'Keep the current approach' + object + ' and compare its costs.'
  shape.assumption ??= 'Existing users can still complete the same tasks' + object + '.'
  shape.unknown ??= 'Which workflows' + object + ' would the change affect?'
  shape.risk ??= 'A shared dependency could introduce a new point of failure.'
  shape.benefit ??= 'Less duplicated work' + object + '.'
  shape.investigation ??= 'Trace one current workflow' + object + ' and test the alternative on the same inputs.'
  shape.trigger ??= 'A comparison identifies a regression or a measurable improvement.'
  return {structure:shape, candidates, neighbors}
}
export function related(data: Understanding, current: Thread) {
  const topics = affected(data.index,current)
  const words = (text: string) => new Set(normalized(text.slice(0,4000)).split(' ').filter(t => t.length > 4))
  const known = words(current.thought.body)
  return [...data.threads.values()].flatMap(other => {
    if (other === current) return []
    const overlap = [...words(other.thought.body)].filter(t => known.has(t)).length
    const shared = [...affected(data.index,other)].some(id => topics.has(id))
      || other.belief.systems.some(id => current.belief.systems.includes(id))
    return shared || overlap >= 2 ? [{other, score:overlap + (shared ? 5 : 0)}] : []
  }).sort((a,b) => b.score-a.score).slice(0,4)
}
