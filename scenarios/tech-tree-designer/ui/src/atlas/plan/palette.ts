import type { Atlas, Measure, Metric, Tile } from '../model'
import { definitions } from '../strategy/model'
import { fmt, Hierarchy } from './hierarchy'
import { clamp } from './layout'

export const metrics: Record<Metric, readonly [string, string, ...string[]]> = {
  ...definitions,
  links: ['Provider links', 'Inventory candidates and connection decisions'],
  count: ['App count', 'All active applications'],
  gaps: ['Knowledge gaps', 'Scopes with missing knowledge'],
  contradictions: ['Contradictions', 'Evidence in conflict'],
  stale: ['Staleness', 'Evidence due for review'],
  importance: ['Strategic importance', 'Priority assigned to questions'],
  uncertainty: ['Uncertainty', 'Open assumptions and evidence'],
  research: ['Research value', 'Important questions to investigate'],
  formal: ['Formalization coverage', 'Apps with an executable contract model'],
}
export const metricKeys = Object.keys(metrics).filter((key): key is Metric => Object.hasOwnProperty.call(metrics, key))
const heat = ['#5398ac', '#83bda8', '#f4cd79', '#f29662', '#ee706c']
const green = ['#375082', '#347aae', '#28a690', '#71d48e', '#c4f18a']
export const ramps: Record<Metric, string[]> = {
  tam: ['#383374', '#8958c4', '#497eea', '#18bea7', '#c6f478'],
  earn: green, paid: ['#44447f', '#655caa', '#9076e8', '#c084ef', '#efb8f5'],
  pressure: heat, time: ['#4d4f9b', '#617edc', '#8095ea', '#b897ed', '#efb2e3'],
  links: ['#425067', '#b698eb', '#fac973', '#48d7b6', '#a3f490'],
  count: ['#29dbab', '#46aaff', '#ffac38', '#a387ff', '#87d652'],
  gaps: heat, contradictions: heat, stale: heat, importance: green, uncertainty: heat, research: green, formal: green,
}
export const gradient = (key: Metric) => 'linear-gradient(90deg,' + ramps[key].join(',') + ')'
const missing = '#384255'

function interpolate(ramp: string[], scale: number) {
  const i = Math.min(ramp.length - 2, Math.floor(scale))
  const a = ramp[i] ?? missing, b = ramp[i+1] ?? missing
  return '#' + [1, 3, 5].map(offset => {
    const low = parseInt(a.slice(offset, offset+2), 16), high = parseInt(b.slice(offset, offset+2), 16)
    return Math.round(low + (high - low) * (scale - i)).toString(16).padStart(2, '0')
  }).join('')
}

export type Tint = 'Sector'|'Planned %'|'Mapping'|'Work'
export const tints: Tint[] = ['Sector','Planned %','Mapping','Work']

export class Palette {
  private readonly work = new Map<string, number>()
  private readonly visible = new Map<string, Measure & { color: string }>()
  readonly scale: Measure
  readonly metric: Metric
  readonly active: boolean
  private readonly measure: Atlas['measure']
  constructor(readonly tree: Hierarchy, atlas: Pick<Atlas,'metric'|'measure'|'docs'>, readonly tint: Tint) {
    const { metric, measure } = atlas
    this.measure = measure
    this.metric = metric
    this.active = metric !== 'count'
    let scale: Measure = { value: null, label: '—' }
    // A fixed world-wide range keeps colors comparable when panning or drilling.
    if (metric === 'links') scale = {value:1,label:'100%'}
    else if (metric === 'formal') scale = {value:100,label:'100%'}
    else if (metric === 'importance') scale = {value:5,label:'5/5'}
    else if (this.active) {
      // Counts of gaps and current work can only increase up a branch.
      // The largest reading is at a sector. Avoid scanning every application.
      const cumulative = ['gaps','research','uncertainty','stale','contradictions'].includes(metric)
      for (const tile of cumulative ? tree.children() : tree.byId.values()) {
        if (!tree.has(tile.id) || (metric === 'tam' && tile.kind === 'sector')) continue
        const m = measure(tile.id, metric)
        if (m.value !== null && (scale.value === null || m.value > scale.value)) scale = m
      }
    } else if (tint === 'Work') {
      for (const entry of atlas.docs) {
        if (!['brief','decision','release','simulation','connection'].includes(entry.kind)) continue
        const data = entry.data
        if (!data || typeof data !== 'object') continue
        const id = 'target' in data && typeof data.target === 'string' ? data.target :
          'subject' in data && typeof data.subject === 'string' && entry.kind==='brief' ? data.subject : entry.id
        if (!tree.has(id)) continue
        for (const t of tree.path(id)) this.work.set(t.id, (this.work.get(t.id) ?? 0) + 1)
      }
    }
    this.scale = scale.value === 0 ? {value:null,label:'—'} : scale
  }

  get(tile: Tile): Measure & {color: string} {
    const item = this.visible.get(tile.id)
    if (item) return item
    const reading = this.read(tile)
    if (this.visible.size > 12000) this.visible.clear()
    this.visible.set(tile.id, reading)
    return reading
  }

  private read(tile: Tile): Measure & {color: string} {
    const { apps, mapped } = this.tree.summary(tile.id)
    const share = apps ? (apps - mapped) / apps : 0
    if (!this.active) {
      if (this.tint === 'Work') {
        const count = this.work.get(tile.id) ?? 0
        return { value: count, label: fmt(count), color: count ? '#8c9aff' : '#515b6d' }
      }
      const color = !apps && this.tint !== 'Sector' ? missing : this.tint === 'Planned %' ? interpolate(heat, 4 * share)
        : this.tint === 'Mapping' ? (share > .5 ? '#f68b55' : '#4cd6cc') : this.tree.color(tile)
      const status = tile.kind === 'app' ? (mapped ? 'Mapped' : 'Planned')
        : apps ? fmt(apps) : this.tree.childLabel(tile.id)
      const label = this.tint === 'Sector' ? status : apps ? String(Math.round(share * 100)) + '%' : '—'
      return { value: apps, label, color }
    }
    const metric = this.metric, m = this.measure(tile.id, metric)
    const ratio = m.value !== null ? m.value / (this.scale.value || 1) : 0
    const color = m.value === null ? missing : interpolate(ramps[metric], 4 * Math.pow(clamp(ratio, 0, 1), metric === 'tam' ? .62 : .75))
    return { ...m, color }
  }
}
