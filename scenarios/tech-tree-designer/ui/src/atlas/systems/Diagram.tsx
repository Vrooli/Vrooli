import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { Box, Search, SlidersHorizontal, SquareTerminal } from 'lucide-react'
import { useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore, type CSSProperties } from 'react'
import type { Release } from '../strategy/model'
import { appKey, price, supplierKey, topology, type Estimate } from './graph'
import { route } from './paths'

export interface BoardProps {
  list: Release[]
  selected: Release
  draft: boolean
  preview: boolean
  summary: Estimate
  name: (id: string) => string
  supplier: (id: string) => string
  inspect: (id: string) => void
  select: (id: string) => void
  edit: (id: string) => void
}

const compact = '(max-width: 730px)'
function subscribe(update: () => void) {
  const media = window.matchMedia(compact)
  media.addEventListener('change', update)
  return () => media.removeEventListener('change', update)
}
const small = () => window.matchMedia(compact).matches

export function Diagram({list, selected, draft, preview, summary, name, supplier, inspect, select, edit}: BoardProps) {
  const vertical = useSyncExternalStore(subscribe, small)
  const canvas = useRef<HTMLDivElement>(null)
  const graph = useMemo(() => topology(list), [list])
  const current = appKey(selected.id)
  const [hover, setHover] = useState('')
  const [wires, setWires] = useState<ReturnType<typeof route>>([])
  const {columns, lines, vertices} = graph
  const visible = useMemo(() => vertical ? lines.filter(l => l.from === current || l.to === current) : lines, [current, vertical, lines])
  const active = new Set(summary.items.map(a => appKey(a.id)))
  const lit = new Set([...active, ...summary.items.flatMap(a => a.providers.map(supplierKey)),
    ...lines.filter(line => line.from === current).map(line => line.to)])
  const groups = vertical ? [
    {label:'Required apps & possible providers', items:vertices.filter(v => visible.some(l => l.from === v.key) && v.key !== current)},
    {label:'Selected proposal', items:vertices.filter(v => v.key === current)},
    {label:'Needs this app', items:vertices.filter(v => visible.some(l => l.to === v.key) && v.key !== current).sort((a,b) => a.level-b.level)},
  ] : columns.map(items => ({label:items[0]?.level ? `Stage ${items[0].level}` : 'Inventory', items}))

  useLayoutEffect(() => {
    const el = canvas.current
    if (!el) return
    const draw = () => setWires(route(el, visible, vertical))
    draw()
    if (!vertical) {
      const parent = el.parentElement
      const selected = el.querySelector<HTMLElement>('[aria-current=true]')
      if (parent && selected) {
        parent.scrollLeft = selected.offsetLeft + (selected.offsetWidth - parent.clientWidth) / 2
        parent.scrollTop = selected.offsetTop + (selected.offsetHeight - parent.clientHeight) / 2
      }
    }
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(draw)
    observer.observe(el)
    for (const node of el.querySelectorAll('[data-vertex]')) observer.observe(node)
    return () => observer.disconnect()
  }, [visible, vertical, current])

  return <div className="sys-graph" role="group" aria-label={i18n.t(strings.atlas.systems.proposedDependencyGraph)}>
    <div ref={canvas} className="sys-canvas" style={{'--columns':groups.length} as CSSProperties}>
      <svg className="sys-wires" aria-hidden>
        {wires.map(({from, to, provider, x, y, arrow, d}) =>
          <g key={from + ':' + to} data-from={from} data-to={to}
            data-lit={active.has(to) || from === current} data-provider={provider}
            data-over={hover === from || hover === to}>
            <path className="sys-line" d={d}/><circle cx={x} cy={y} r={3}/>
            <path transform={arrow} d="M-9 -5 L0 0 L-9 5Z"/>
          </g>)}
      </svg>
      {groups.map(({label, items}, i) => <div key={label} className="sys-column">
        <span>{label}</span>
        <div className={'sys-nodes' + (items.length > 3 ? ' tall' : '')}>
          {items.map(({key, id, app}) => {
            const focused = key === current
            const title = app ? name(id) : supplier(id)
            const detail = !app ? 'Inventory ↗' : focused && preview ? 'Read-only study' : focused && draft ? 'Add to shortlist' : `${app.weeks} wk · ${price(app)}`
            const Icon = !app ? SquareTerminal : focused ? preview ? Search : SlidersHorizontal : Box
            return <button key={key} className="sys-node" data-vertex={key} data-provider={!app} data-lit={lit.has(key)}
              aria-current={focused || undefined} onPointerEnter={() => setHover(key)} onPointerLeave={() => setHover('')}
              onFocus={() => setHover(key)} onBlur={() => setHover('')}
              title={title + ' · ' + (preview ? i18n.t(strings.atlas.systems.searchPlannedApps) : focused ? 'Edit dependencies' : app ? 'Trace dependencies' : 'Inspect inventory')}
              onClick={() => !app ? inspect(id) : focused ? edit(id) : select(id)}>
              <Icon size={18}/><span>{title}<em>{detail}</em></span>
            </button>
          })}
          {!items.length && (i === 0 && !preview ? <button className="btn" onClick={() => edit(selected.id)}>{i18n.t(strings.atlas.systems.chooseDependencies)}</button>
            : <em>{i18n.t(i === 0 ? strings.atlas.systems.independent : strings.atlas.systems.noDependents)}</em>)}
        </div>
      </div>)}
    </div>
  </div>
}

export function Register({list, selected, draft, preview, name, supplier, inspect, select, edit}: BoardProps) {
  const active = useRef<HTMLElement>(null)
  useLayoutEffect(() => { active.current?.scrollIntoView({block:'nearest'}) }, [selected.id])
  return <div className="sys-register" role="list" aria-label={i18n.t(strings.atlas.systems.dependencyList)}>
    {list.map(a => <section key={a.id} role="listitem" ref={a.id === selected.id ? active : undefined} aria-current={a.id === selected.id}>
      <button onClick={() => select(a.id)}>{name(a.id)}
        <em>{preview ? 'Read-only study' : draft && a.id === selected.id ? 'Outside shortlist' : `${a.weeks} wk · ${price(a)}`}</em>
      </button>
      <div><em>{i18n.t(strings.atlas.systems.requires)}</em>{a.deps.length ? a.deps.map(id =>
        <button key={id} onClick={() => select(id)}>{name(id)}</button>) : <em>{i18n.t(strings.atlas.systems.independent)}</em>}</div>
      <div><em>{i18n.t(strings.atlas.systems.candidateProviders)}</em>{a.providers.length ? a.providers.map(id =>
        <button key={id} onClick={() => inspect(id)}>{supplier(id)} ↗</button>) : <em>{i18n.t(strings.atlas.systems.noneProposed)}</em>}</div>
      <button aria-label={preview ? i18n.t(strings.atlas.systems.searchPlannedApps) : 'Edit dependencies for ' + name(a.id)} onClick={() => edit(a.id)}>
        {preview ? <Search size={16}/> : <SlidersHorizontal size={16}/>}
      </button>
    </section>)}
  </div>
}
