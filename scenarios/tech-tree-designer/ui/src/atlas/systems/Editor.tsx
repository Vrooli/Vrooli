import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import {ArrowUpRight, ChevronLeft, ChevronRight, GitCompare, Plus, Search} from 'lucide-react'
import {useMemo, useState, type FormEvent} from 'react'
import {useAtlas} from '../context'
import {uid, type Change, type Tile} from '../model'
import {Modal} from '../shared'
import {available, estimate, initialRelease, limit, money, price, trail} from './graph'
import {usePlan} from './usePlan'

const normalize = (text: string) => text.normalize('NFKC').trim().toLowerCase().replace(/[-\s]+/g,' ')
const toggle = (list: string[], key: string) => list.includes(key) ? list.filter(v => v !== key) : [...list,key]

export function Pager({total, page, size, label, setPage}: {
  total: number; page: number; size: number; label: string; setPage: (page: number) => void
}) {
  const start = size * page
  return <div className="sys-pager">
    <button className="btn" aria-label={'Previous ' + label} disabled={start === 0} onClick={() => setPage(page - 1)}>
      <ChevronLeft size={16}/>
    </button>
    <span>{total ? (start + 1).toLocaleString() + '–' + Math.min(total, start + size).toLocaleString() + ' of ' + total.toLocaleString() : 'No matches'}</span>
    <button className="btn" aria-label={'Next ' + label} disabled={start + size >= total} onClick={() => setPage(page + 1)}>
      <ChevronRight size={16}/>
    </button>
  </div>
}

export function Shortlist() {
  const {close, go, focus, open, tiles, world} = useAtlas()
  const preview = world.id === 'scale'
  const {list, active, index, supplier} = usePlan()
  const [query, setQuery] = useState('')
  const [page, setPage] = useState(0)
  const size = 20
  const shortlist = useMemo(() => new Set(active.map(v => v.id)), [active])
  const apps = useMemo(() => tiles.filter(t => t.kind === 'app' && available(index,t.id) &&
    (focus || !shortlist.has(t.id))), [tiles, index, focus, shortlist])
  const results = useMemo(() => {
    const q = normalize(query)
    if (q.startsWith('#')) {
      const tile = index.get(query.trim().slice(1))
      return tile && apps.includes(tile) ? [tile] : []
    }
    const names = q ? apps.filter(t => normalize(t.name).includes(q) || normalize(t.id) === q) : apps
    return focus ? [...names.filter(t => shortlist.has(t.id)), ...names.filter(t => !shortlist.has(t.id))] : names
  }, [apps, query, focus, shortlist, index])
  const add = (id:string) => go(preview ? {target:id,system:''} : {panel:'release', focus:id, system:focus}, true)
  if (!focus && list.length >= limit) return <Inactive/>
  return <Modal title={preview ? 'Preview an application' : focus ? 'Plan with ' + supplier(focus) : 'Add to shortlist'} onClose={close}>
    <div className="sys-picker stack">
      <p>{preview ? 'Read-only study · choose an example to explore.' : focus ? 'Propose this provider for a new or existing app. Reuse still needs review in Connect.' :
        'Choose an application from Plan or place a new one on the map.'}</p>
      {!preview && <button className="btn primary" onClick={() => open(list.length >= limit ? 'inactive' : 'new-system',focus)}><Plus size={17}/>{i18n.t(strings.atlas.systems.newApp)}</button>}
      <input type="search" autoComplete="off" aria-label={i18n.t(strings.atlas.systems.searchPlannedApps)} placeholder={i18n.t(strings.atlas.systems.findAnApplicationByNameOrID)}
        value={query} onChange={e => {setQuery(e.target.value); setPage(0)}}
        onKeyDown={e => {
          const first = results[page * size]
          if (e.key === 'Enter' && first) add(first.id)
        }}/>
      <Pager page={page} total={results.length} size={size} setPage={setPage} label={i18n.t(strings.atlas.systems.applications)}/>
      <div key={`${page}:${query}`} className="sys-results">
        {results.slice(page * size, (page + 1) * size).map(tile => <button key={tile.id} onClick={() => add(tile.id)}>
          {tile.name}{shortlist.has(tile.id) && ' · shortlisted'}
          <small>{trail(index,tile.id).slice(0,-1).map(t => t.name).join(' / ')} · #{tile.id}</small>
        </button>)}
      </div>
    </div>
  </Modal>
}

export function NewSystem() {
  const {close, go, commit, busy, target, focus, open, tiles, docs} = useAtlas()
  const {index, list, supplier} = usePlan()
  const path = trail(index,target)
  const [parent, setParent] = useState<string[]>(path.slice(0,3).map(t => t.id))
  const [error, setError] = useState('')
  if (list.length >= limit) return <Inactive/>
  const placement = parent[2]
  const options = tiles.filter(t => t.kind !== 'app' && available(index,t.id))
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const fields = new FormData(e.currentTarget)
    const read = (key:string) => { const value = fields.get(key); return typeof value === 'string' ? value.trim() : '' }
    const name = read('name')
    const description = read('description')
    if (!name || !placement || !available(index,placement)) return setError('Enter the application name and choose a capability.')
    const siblings = tiles.filter(t => t.parent === placement)
    if (siblings.some(t => normalize(t.name) === normalize(name))) return setError('An app with this name already exists under this capability.')
    const id = uid()
    const tile: Tile = {id, name, description, parent:placement, kind:'app', order:siblings.length}
    const changes: Change[] = [
      {kind:'tile',id,data:tile}, {kind:'release',id,data:initialRelease(id,docs,focus)},
    ]
    void commit('Planned ' + name,changes).then(() => go({view:'systems', system:'', target:id}, true))
      .catch((e:unknown) => setError(e instanceof Error ? e.message : 'Could not save the application.'))
  }
  return <Modal title={i18n.t(strings.atlas.systems.newApp)} onClose={close}>
    <form className="sys-form stack" onSubmit={submit}>
      <p>{focus ? supplier(focus) + ' will be a candidate provider. ' : ''}{i18n.t(strings.atlas.systems.addAPlacementInPlanAndAnUnpriced)}</p>
      <label className="field">{i18n.t(strings.atlas.systems.name)}<input name="name" required maxLength={120} placeholder={i18n.t(strings.atlas.systems.applicationName)}/></label>
      <label className="field">{i18n.t(strings.atlas.systems.whatShouldThisAppDo)}<textarea name="description" maxLength={2000} rows={3}/></label>
      {['Sector','Domain','Capability'].map((level,i) => {
        const choices = options.filter(t => t.parent === (i ? parent[i-1] : ''))
        return <label key={level} className="field">{level}
          <select value={parent[i] ?? ''} required disabled={!choices.length}
            onChange={e => setParent([...parent.slice(0,i),e.target.value])}>
            <option value="">{i18n.t(strings.atlas.systems.choose)} {level.toLowerCase()}</option>
            {choices.map(t => <option key={t.id} value={t.id}>{t.name}</option>)}
          </select>
          {(!i || parent[i-1]) && !choices.length &&
            <button type="button" className="btn" onClick={() => open('add', i ? parent[i-1] : '')}>{i18n.t(strings.atlas.systems.add)} {level.toLowerCase()} {i18n.t(strings.atlas.systems.inPlan)}</button>}
        </label>
      })}
      <div className="sys-submit">
        <span role="alert">{error}</span>
        <button type="button" className="btn" onClick={close}>{i18n.t(strings.atlas.systems.cancel)}</button>
        <button className="btn primary" disabled={busy || !placement}>{i18n.t(strings.atlas.systems.createApp)}</button>
      </div>
    </form>
  </Modal>
}

export function ReleaseEditor({id}: {id: string}) {
  const {docs, close, go, busy, commit, system, systems, view, world} = useAtlas()
  const {list, active, name, index, supplier, systemsById, settings} = usePlan()
  const saved = list.find(a => a.id === id)
  const app = saved ?? initialRelease(id,docs)
  const [deps, setDeps] = useState(app.deps)
  const [providers, setProviders] = useState(() =>
    [...new Set([...app.providers, ...(view === 'systems' && systemsById.has(system) ? [system] : [])])])
  const [query, setQuery] = useState('')
  const [error, setError] = useState('')
  if (index.get(id)?.kind !== 'app') return <Shortlist/>
  if ((!saved && list.length >= limit) || !available(index,id)) return <Inactive/>
  const options = active.filter(v => v.id !== id)
  const requiredBy = new Set(options.filter(v => estimate(list,index,v.id).items.some(a => a.id === id)).map(a => a.id))
  const priority = (key:string) => app.deps.includes(key) ? 0 : requiredBy.has(key) ? 1 : 2
  options.sort((a,b) => priority(a.id) - priority(b.id) || a.deps.length - b.deps.length)
  const archived = app.deps.filter(dep => !options.some(v => v.id === dep))
  const chosen = {...app, deps, providers}
  const before = estimate([...options, app],index,id)
  const after = estimate([...options, chosen],index,id)
  const change = (prior: string, next: string) => before.error || prior === next ? next : prior + ' → ' + next
  const over = after.cost - settings.budget
  const suggestions = [...new Set([...app.providers,...(systemsById.has(system) ? [system] : []),...systems.filter(s => !s.missing).map(s => s.id)])]
    .filter(key => normalize([key,supplier(key),systemsById.get(key)?.name].join(' ')).includes(normalize(query)))
  function save(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    if (after.error) return setError(after.error)
    const message = `Shortlist saved · ${deps.length} required · ${providers.length} providers`
    void commit(message,[{kind:'release',id,data:chosen}]).then(() => go({view:'systems', system:'', target:id}, true))
      .catch((e:unknown) => setError(e instanceof Error ? e.message : 'Could not save dependencies.'))
  }
  return <Modal title={(saved ? 'Dependencies · ' : 'Shortlist · ') + name(id)} onClose={close}>
    <form className="sys-form" onSubmit={save}>
      <h3>{i18n.t(strings.atlas.systems.requiredApps)}</h3>
      <p>{i18n.t(strings.atlas.systems.routesMustIncludeTheseProposalsFirstEachApp)}</p>
      <div className="sys-options">
        {[...archived,...options.map(a => a.id)].map(dep => {
          const cycle = requiredBy.has(dep), v = options.find(a => a.id === dep)
          return <label key={dep}>
            <input name="deps" type="checkbox" value={dep} checked={deps.includes(dep)} disabled={cycle}
              onChange={() => setDeps(toggle(deps,dep))}/>{name(dep)}
            <em>{!v ? 'Archived · uncheck to detach' : cycle ? 'Would create a cycle' : `${v.weeks} wk`}</em>
          </label>
        })}
        {!options.length && !archived.length && <p>{i18n.t(strings.atlas.systems.noOtherProposalsYetAddAnotherAppTo)}</p>}
      </div>
      <h3>{i18n.t(strings.atlas.systems.candidateProviders)} <span>· {providers.length} {i18n.t(strings.atlas.systems.selected)}</span></h3>
      <p>{i18n.t(strings.atlas.systems.checkReuseAgainstTheInventoryAddingAProvider)}</p>
      <input type="search" aria-label={i18n.t(strings.atlas.systems.findProvider)} placeholder={i18n.t(strings.atlas.systems.findProvider)} autoComplete="off" value={query}
        onChange={e => setQuery(e.target.value)} onKeyDown={e => {
          if (e.key === 'Enter') {
            e.preventDefault()
            const first = suggestions[0]
            if (first) setProviders(toggle(providers,first))
          }
        }}/>
      <div className="sys-options" key={query}>
        {suggestions.map(key => {
          const item = systemsById.get(key)
          return <label key={key}>
            <input name="providers" type="checkbox" value={key} checked={providers.includes(key)}
              onChange={() => setProviders(toggle(providers,key))}/><span>{supplier(key)}</span>
            <em>{!item || item.missing ? 'Unavailable' : item.name !== supplier(key) ? item.name : item.kind === 'resource' ? 'Resource' : ''}</em>
          </label>
        })}
        {!suggestions.length && <p>{i18n.t(strings.atlas.systems.noProvidersMatch)}</p>}
      </div>
      <div className="sys-submit">
        <output className={after.error || after.costUnknown || over > 0 ? 'sys-warning' : ''}>
          {after.error ?? ('With prerequisites · ' + change(price(before),price(after)) + ' · ' + change(`${before.weeks} wk`,`${after.weeks} wk`) +
            (over > 0 ? ' · ' + money(over) + ' over budget' : ''))}
        </output>
        <span role="alert">{error}</span>
        <button type="button" className="btn" onClick={close}>{i18n.t(strings.atlas.systems.cancel)}</button>
        {world.id === 'scale' ?
          <button type="button" className="btn primary" onClick={() => go({target:id, system:''},true)}>{i18n.t(strings.atlas.systems.previewOnGraph)}</button> :
          <button className="btn primary" disabled={busy || !!after.error}>{saved ? 'Save dependencies' : 'Add to shortlist'}</button>}
      </div>
    </form>
  </Modal>
}

export function Inactive() {
  const {close,open} = useAtlas()
  const {list,index,name} = usePlan()
  const full = list.length >= limit
  return <Modal title={full ? 'Shortlist full' : 'Inactive proposals'} onClose={close}>
    <p>{full ? 'Remove one of the twelve releases to add another. The app stays on the map.' :
      'Archived apps keep their estimates for recovery. Remove one to free its place.'}</p>
    {list.filter(a => full || !available(index,a.id)).map(a =>
      <button className="sys-action" key={a.id} onClick={() => open('unlist',a.id)}>{name(a.id)}
        <span className="push muted">{i18n.t(strings.atlas.systems.remove)}</span></button>)}
    <button className="btn" onClick={() => open('plan-archive')}>{i18n.t(strings.atlas.systems.reviewArchive)}</button>
  </Modal>
}

export function Remove({id}: {id: string}) {
  const {close,open,commit,busy,go,world} = useAtlas()
  const {list,name,index} = usePlan()
  const dependents = list.filter(a => a.deps.includes(id))
  if (dependents.length) return <Modal title={'Other apps need ' + name(id)} onClose={close}>
    <p>{i18n.t(strings.atlas.systems.changeTheseDependenciesBeforeRemovingThisApp)}</p>
    {dependents.map(a => <button key={a.id} className="sys-action"
      onClick={() => available(index,a.id) ? open('release',a.id) : open('plan-archive')}>
      {name(a.id)}<ArrowUpRight size={16}/></button>)}
  </Modal>
  const remove = () => {
    void commit('Removed from shortlist · ' + name(id),[{kind:'release',id,remove:true,data:{}}])
      .then(() => go({view:'systems',system:'',target:''},true)).catch(() => undefined)
  }
  return <Modal title={'Remove ' + name(id) + '?'} onClose={close}>
    <p>{i18n.t(strings.atlas.systems.thisRemovesTheEstimatesAndProposedDependenciesFrom)} {world.name} {i18n.t(strings.atlas.systems.shortlistTheAppStaysOnTheMap)}</p>
    <div className="sys-submit"><button className="btn push" onClick={close}>{i18n.t(strings.atlas.systems.cancel)}</button>
      <button className="btn primary" onClick={remove} disabled={busy}>{i18n.t(strings.atlas.systems.remove)}</button></div>
  </Modal>
}

export function Providers({id}: {id: string}) {
  const {close,go} = useAtlas()
  const {list,name,supplier} = usePlan()
  const providers = list.find(a => a.id === id)?.providers ?? []
  return <Modal title={i18n.t(strings.atlas.systems.compareProviders)} onClose={close}>
    <p>{i18n.t(strings.atlas.systems.inspectTheEvidenceFor)} {name(id)}{i18n.t(strings.atlas.systems.aReviewInConnectStaysSeparateFromThis)}</p>
    {providers.map(system => <button key={system} className="sys-action" onClick={() => go({view:'connect',target:id,system})}>
      <GitCompare size={16}/>{supplier(system)}<span className="push muted">{i18n.t(strings.atlas.systems.proposed)}</span>
    </button>)}
    <button className="sys-action" onClick={() => go({view:'connect',target:id,system:''})}>
      <Search size={16}/>{i18n.t(strings.atlas.systems.findOtherProviders)}</button>
  </Modal>
}
