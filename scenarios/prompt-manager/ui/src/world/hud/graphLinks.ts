import type { GraphData, GraphNode, EdgeKind } from '@/lib/schemas/graph.schema'

const verbs: Record<EdgeKind, [string, string]> = {
  membership: ['Has member', 'Member of'],
  'cli-read': ['Reads', 'Read by'],
  'bold-listed': ['Lists', 'Listed by'],
  'default-scope': ['Includes', 'Included by'],
  'path-ref': ['References', 'Referenced by'],
  'declared-skill': ['Declares', 'Declared by'],
  'code-usage': ['Uses', 'Used by'],
  'action-use': ['Uses', 'Used by'],
  'action-command': ['Runs', 'Run by'],
}

export function connections({ nodes, edges }: GraphData) {
  const groups = new Map<string, GraphNode[]>()
  const links = new Map<GraphNode, Map<GraphNode, Set<string>>>()
  for (const node of nodes) {
    groups.set(node.id, [...groups.get(node.id) ?? [], node])
    links.set(node, new Map())
  }
  function resolve(id: string, hint: string) {
    const group = groups.get(id)
    return group?.length === 1 ? group[0] : group?.find(n => n.type === hint)
  }
  function add(node: GraphNode, other: GraphNode, verb: string) {
    const neighbors = links.get(node)
    if (!neighbors) return
    const verbs = neighbors.get(other) ?? new Set<string>()
    neighbors.set(other, verbs.add(verb))
  }
  for (const edge of edges) {
    const membership = edge.kind === 'membership'
    const from = resolve(edge.from, membership ? 'team' : edge.sourceFile.endsWith('SKILL.md') ? 'skill'
      : edge.sourceFile.endsWith('AGENT.md') || edge.sourceFile === 'generated-prompt' ? 'agent' : '')
    const to = resolve(edge.to, membership ? 'agent' : 'skill')
    if (!from || !to || from === to) continue
    const [forward, reverse] = verbs[edge.kind]
    add(from, to, forward)
    add(to, from, reverse)
  }
  return links
}
