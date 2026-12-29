import { expect, it } from 'vitest'
import { GraphDataSchema } from '@/lib/schemas/graph.schema'
import { connections } from './graphLinks'

it('keeps same-name agents and skills distinct and groups repeated references', () => {
  const graph = GraphDataSchema.parse({
    nodes: ['agent','skill','cli','team'].map(type => ({type, id: ['agent','skill'].includes(type) ? 'brand' : type, label:type})),
    edges: [
      {from:'team',to:'brand',kind:'membership'},
      {from:'brand',to:'cli',kind:'code-usage',sourceFile:'SKILL.md'},
      {from:'brand',to:'cli',kind:'code-usage',sourceFile:'SKILL.md'},
      {from:'manifest:unknown',to:'brand',kind:'declared-skill'},
    ],
  })
  const [agent,skill,cli,team] = graph.nodes
  if (!agent || !skill || !cli || !team) throw new Error("Missing fixture")
  const links = connections(graph)
  expect([...links.get(agent) ?? []]).toEqual([[team,new Set(['Member of'])]])
  expect([...links.get(skill) ?? []]).toEqual([[cli,new Set(['Uses'])]])
  expect([...links.get(cli) ?? []]).toEqual([[skill,new Set(['Used by'])]])
})
