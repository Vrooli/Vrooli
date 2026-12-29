import { useMemo, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { useWorldGraph } from '../data/useWorldGraph'
import { Bot, Users, BookOpen, Terminal, Zap, ChevronRight, ChevronLeft } from 'lucide-react'
import { graphPath, detailPath, agentProfilePath } from '@/app/routes/route-paths'
import type { GraphNode, GraphData } from '@/lib/schemas/graph.schema'
import { connections } from './graphLinks'
import './connections.css'

const icons = { team: Users, agent: Bot, skill: BookOpen, action: Zap, cli: Terminal }
const names = { team: 'Team', agent: 'Agent', skill: 'Skill', action: 'Action', cli: 'CLI' }
const rank = ['agent', 'team', 'skill', 'action', 'cli']
const size = 5
type Props = { query: string, clear: () => void }

export default function Connections(props: Props) {
  const result = useWorldGraph()
  if (result.isError) return <p role="alert">Couldn’t load connections. <button onClick={() => void result.refetch()}>Retry</button></p>
  if (!result.data) return <p role="status">Loading connections…</p>
  return <Explorer {...props} graph={result.data.graph} />
}

function Badge({ node }: { node: GraphNode }) {
  const Icon = icons[node.type]
  return <span className={'cg-icon cg-' + node.type}><Icon aria-label={names[node.type]} /></span>
}

function Explorer({ graph, query, clear }: Props & { graph: GraphData }) {
  const [params] = useSearchParams()
  const [filter, setFilter] = useState('')
  const links = useMemo(() => connections(graph), [graph])
  const nodes = useMemo(() => [...graph.nodes].sort((a,b) => rank.indexOf(a.type) - rank.indexOf(b.type) || a.label.localeCompare(b.label)), [graph])
  const focus = params.get('focus')
  const type = params.get('type')
  const node = focus ? nodes.find(n => n.id === focus && (!type || n.type === type))
    : nodes.find(n => n.type === 'agent' && [...links.get(n)?.keys() ?? []].some(o => o.type === 'team') &&
      [...links.get(n)?.keys() ?? []].some(o => o.type === 'skill')) ?? nodes[0]
  const neighbors = node ? [...links.get(node) ?? []].sort(([a],[b]) => rank.indexOf(a.type) - rank.indexOf(b.type) || a.label.localeCompare(b.label)) : []
  const start = Math.max(0, Math.min(Math.ceil(neighbors.length / size) - 1, Math.floor(Number(params.get('page'))) || 0)) * size
  const visible = neighbors.slice(start, start + size)
  const term = query.trim().toLowerCase()
  const matches = nodes.filter(n => (!filter || filter === n.type) && (n.label + ' ' + n.id).toLowerCase().includes(term))
  function path(n: GraphNode, page = 0) {
    return graphPath({ focus: n.id, type: n.type, page: page || undefined })
  }
  return <section className="cg" aria-label="Graph">
    <aside className={term ? 'cg-searching' : ''}>
      <div className="cg-roster-heading"><div><small>EXPLORE THE GRAPH</small><strong>People & capabilities</strong></div><span>{nodes.length}</span></div>
      <select aria-label="Filter graph" value={filter} onChange={e => setFilter(e.target.value)}>
        <option value="">All types ({nodes.length})</option>
        {Object.entries(names).map(([key,name]) => <option key={key} value={key}>{name}s</option>)}
      </select>
      <div className="cg-roster">{matches.map(n => <Link key={path(n)} to={path(n)} onClick={clear} aria-current={node === n ? 'true' : undefined}>
        <Badge node={n} /><span>{n.label}</span><small>{links.get(n)?.size}</small>
      </Link>)}
      {!matches.length && <p>No matches. Try another name or type.</p>}</div>
    </aside>
    <div className="cg-canvas" key={node && path(node)}>
      <header><div><small>YOUR OPERATING NETWORK</small><h1>Connections</h1><p>Explore how your people and capabilities fit together.</p></div><Link to={graphPath({ mode: 'advanced', focus: node?.id })}>Advanced graph <ChevronRight size={16}/></Link></header>
      {!node ? <p>{focus ? 'This item is no longer in the graph.' : 'No items connected yet.'}</p> :
      <><div className="cg-map">
        <article>
          <div className="cg-focus-label">SELECTED {names[node.type].toUpperCase()}</div><Badge node={node} /><small>{names[node.type]}</small>
          <h2>{node.label}</h2>
          {node.description && <p>{node.description}</p>}
          {node.type !== 'cli' && <Link to={node.type === 'agent' ? agentProfilePath(node.id) : detailPath({ entityType: node.type, id: node.id.replace(/^action:/, '') })}>Open {names[node.type].toLowerCase()} <ChevronRight size={17}/></Link>}
        </article>
        <svg viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true">
          {visible.map(([n],i) => {
            const y = (i + .5) * 100 / visible.length
            return <path key={path(n)} d={`M0 50 C55 50 45 ${y} 100 ${y}`} vectorEffect="non-scaling-stroke" />
          })}
        </svg>
        <div className="cg-branches"><div className="cg-branch-heading"><span>DIRECT CONNECTIONS</span><strong>{neighbors.length}</strong></div>
          {visible.map(([n,verbs]) => <Link key={path(n)} to={path(n)} onClick={clear}>
            <Badge node={n}/><span><small>{[...verbs].join(' · ')} · {names[n.type]}</small>{n.label}</span><ChevronRight/>
          </Link>)}
          {!visible.length && <p>No direct connections.</p>}
        </div>
      </div>
      <footer aria-live="polite">
        {start > 0 && <Link aria-label="Previous connections" to={path(node, start / size - 1)}><ChevronLeft/></Link>}
        {neighbors.length > size && `${start + 1}–${start + visible.length} of `}{neighbors.length} {neighbors.length === 1 ? 'connection' : 'connections'}
        {start + size < neighbors.length && <Link aria-label="Next connections" to={path(node, start / size + 1)}><ChevronRight/></Link>}
      </footer></>}
    </div>
  </section>
}
