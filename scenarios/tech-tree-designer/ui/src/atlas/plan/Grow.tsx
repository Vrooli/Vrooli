import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { useRef, useState } from 'react'
import { useAtlas } from '../context'
import { Modal } from '../shared'
import { changeTile, hierarchy, kinds, labels } from './hierarchy'
import {
  batch, chooseBranch, defaults, describe, importReply, propose, requestFor, validation,
  type Candidate, type Recipe,
} from './generation'
import recorded from './seat-handoff.json'
import runner from './grow-local.py?raw'
import './grow.css'

const filename = 'grow-local.py'
const command = 'python3 ' + filename + ' atlas-request.json > atlas-reply.json'

function download(file: Blob, name: string) {
  const a = document.createElement('a')
  a.href = URL.createObjectURL(file)
  a.download = name
  a.click()
  setTimeout(()=>URL.revokeObjectURL(a.href),5000)
}

function validMode(value:string): value is Recipe['mode'] {
  return value==='add' || value==='fill' || value==='rewrite'
}
function validRoute(value:string): value is Recipe['route'] {
  return value==='local' || value==='hosted' || value==='offline'
}

export function Grow() {
  const a = useAtlas()
  const {world,busy,close,commit,go} = a
  const tree = hierarchy(a)
  const id = a.focus || a.target
  const subject = tree.byId.get(id)
  const [revision] = useState(world.revision)
  const [recipe,setRecipe] = useState(()=>defaults(subject))
  const [initial,setInitial] = useState(()=>propose(tree,id,recipe))
  const [rows,setRows] = useState(initial.rows)
  const [diff,setDiff] = useState(false)
  const [imported,setImported] = useState('')
  const [error,setError] = useState('')
  const [reading,setReading] = useState(false)
  const version = useRef(0)
  const model = recipe.route!=='offline', local = recipe.route==='local'
  const request = requestFor(tree,id,world.name,recipe,initial.rows)
  const {payload,tokens,allowed} = request
  const replay = local && allowed && payload.source === recorded.source
  const path = tree.path(id)
  const chosen = rows.filter(r=>r.take).length
  const blocker = revision!==world.revision ? 'The plan changed. Reopen this branch.' :
    !chosen ? '' : model && !imported ? 'Load a reply or choose offline patterns.' : validation(tree,id,recipe,rows)
  const ready = !!chosen && !blocker && !busy && !reading
  const levels = kinds.slice(subject ? kinds.indexOf(subject.kind)+Number(recipe.mode==='add') : 0)
  const update = (settings:Partial<Recipe>) => {
    version.current++
    const next = {...recipe,...settings}
    if (next.mode==='add' && subject && next.through===subject.kind) {
      next.through = kinds[kinds.indexOf(next.through)+1] ?? 'app'
    }
    const built = propose(tree,id,next)
    setRecipe(next)
    setInitial(built)
    setRows(built.rows)
    setImported('')
    setError('')
    setReading(false)
  }
  const toggle = (i:number,value:boolean) => {
    setRows(chooseBranch(rows,i,value))
    setError('')
  }
  const edit = (i:number,patch:Partial<Candidate>) => {
    setRows(rows.map((row,index)=>i===index?{...row,...patch,manual:true}:row))
    setError('')
  }
  const lock = async (value:boolean) => {
    if (!subject || revision!==world.revision) return
    try {
      await commit((value?'Locked ':'Unlocked ')+subject.name,[changeTile({...subject,locked:value})])
      close()
    } catch(e) { setError(e instanceof Error ? e.message : 'Could not change the lock.') }
  }
  const load = async (file?:File) => {
    const pending = ++version.current
    setImported('')
    setRows(initial.rows)
    setReading(true)
    setError('')
    try {
      if (file && file.size>100_000) throw new Error('Replies must be under 100 KB.')
      const data:unknown = file ? JSON.parse(await file.text()) : recorded.reply
      if (pending !== version.current) return
      const imported = importReply(data,tree,id,recipe,initial.rows)
      setRows(imported.rows)
      setImported(file ? imported.source : 'Recorded reply · '+imported.source)
      setDiff(true)
    } catch(e) {
      if (pending===version.current) setError('Invalid reply. '+(e instanceof Error ? e.message : 'Check the JSON file.'))
    } finally { if (pending===version.current) setReading(false) }
  }
  const accept = async () => {
    if (!ready) return
    try {
      const source = imported ? 'Imported · '+imported : 'Offline pattern'
      const changes = batch(tree,id,rows,source)
      await commit('Accepted '+String(changes.length)+' proposed '+(changes.length===1?'change':'changes'),changes)
      go({view:'plan',target:id || changes[0]?.id,system:''},true)
    } catch(e) {setError(e instanceof Error ? e.message : 'Could not save this branch.')}
  }
  const price = (field:'inRate'|'outRate'|'budget',title:string) => <label className="field">{title}
    <input type="number" min={0} step="any" value={recipe[field] || ''} placeholder={i18n.t(strings.atlas.plan.label0)}
      onChange={e=>update({[field]:Number(e.target.value)})}/>
  </label>
  return <Modal title={subject?.name ?? 'Start a sector'} subtitle="Generation studio" onClose={close} className="plan-grow" wide>
    <form noValidate onSubmit={e=>{e.preventDefault();void accept()}}>
      <div className="plan-grow-body">
        <section className="plan-generation">
          <small>{[world.name,...path.map(t=>t.name)].join(' / ')}</small>
          {!id && <label className="field">{i18n.t(strings.atlas.plan.newSector)}<input value={recipe.title} maxLength={80} onChange={e=>update({title:e.target.value})}/></label>}
          <label className="field">{i18n.t(strings.atlas.plan.operation)}<select value={recipe.mode} onChange={e=>{if (validMode(e.target.value)) update({mode:e.target.value,human:false})}}>
              {subject?.kind !== 'app' && <option value="add">{id?'Extend with new children':'Build under a new sector'}</option>}
              {id && <option value="fill">{i18n.t(strings.atlas.plan.fillMissingDescriptions)}</option>}
              {id && <option value="rewrite">{i18n.t(strings.atlas.plan.rewriteDescriptions)}</option>}
            </select>
          </label>
          <details>
            <summary>{i18n.t(strings.atlas.plan.modelBudget)}</summary>
            <label className="field">{i18n.t(strings.atlas.plan.source)}<select value={recipe.route} onChange={e=>{if (validRoute(e.target.value)) update({route:e.target.value})}}>
                <option value="offline">{i18n.t(strings.atlas.plan.offlinePatterns)}</option>
                <option value="local">{i18n.t(strings.atlas.plan.localModelAIGateway)}</option>
                <option value="hosted">{i18n.t(strings.atlas.plan.hostedAPIEstimateOnly)}</option>
              </select>
            </label>
            {recipe.route==='hosted' ? <>
              <label className="field">{i18n.t(strings.atlas.plan.modelForEstimate)}<input value={recipe.model} placeholder={i18n.t(strings.atlas.plan.modelID)} maxLength={75} onChange={e=>update({model:e.target.value})}/></label>
              <div className="plan-grow-pair">{price('inRate','Input $ / 1M')}{price('outRate','Output $ / 1M')}</div>
              {price('budget','Budget in USD')}
              <p>{i18n.t(strings.atlas.plan.enterYourRatesAbout)} {tokens} {i18n.t(strings.atlas.plan.inputTokensAndUpTo)} {payload.max_output_tokens} {i18n.t(strings.atlas.plan.outputTokensCostAnEstimated)}{payload.estimateUSD.toFixed(4)}.</p>
              <p>{allowed?'Within budget.':'Enter a model, positive rates and a sufficient budget.'} {i18n.t(strings.atlas.plan.theEstimateGatesExportOnlyAtlasMakesNo)}</p>
            </> : <p>{local?'Export a request for a local-only run.':'Patterns run in this browser.'}</p>}
          </details>
          <div className="plan-grow-pair">
            <label className="field">{i18n.t(strings.atlas.plan.through)}<select value={recipe.through} onChange={e=>{
                const through = levels.find(k=>k===e.target.value)
                if (through) update({through})
              }}>{levels.map(kind=><option key={kind} value={kind}>{kind==='app'?'App':labels[kind]}</option>)}</select>
            </label>
            <label className="field">{i18n.t(strings.atlas.plan.perParent)}<select value={recipe.width} disabled={recipe.mode!=='add'} onChange={e=>update({width:Number(e.target.value)})}>
                <option>1</option><option>2</option>
              </select>
            </label>
          </div>
          <label className="field">{i18n.t(strings.atlas.plan.focusOrConstraint)}<input value={recipe.focus} maxLength={140} placeholder={i18n.t(strings.atlas.plan.eGWorksOnASharedTablet)} onChange={e=>update({focus:e.target.value})}/>
          </label>
          <label className="field">{i18n.t(strings.atlas.plan.excludeTerms)}<input value={recipe.avoid} maxLength={90} placeholder={i18n.t(strings.atlas.plan.commaSeparated)} onChange={e=>update({avoid:e.target.value})}/>
          </label>
          <label className="plan-check"><input type="checkbox" disabled={recipe.mode!=='rewrite'} checked={recipe.human}
            onChange={e=>update({human:e.target.checked})}/>{i18n.t(strings.atlas.plan.allowRewritingHumanTextThisPass)}</label>
          {subject && <>
            <label className="plan-check"><input type="checkbox" checked={!!subject.locked} disabled={busy || revision!==world.revision}
              onChange={e=>void lock(e.target.checked)}/>{i18n.t(strings.atlas.plan.lockThisBranchOnTheMap)}</label>
            <small>{i18n.t(strings.atlas.plan.locksIncludeDescendantsAndSaveImmediatelyNamesAnd)}</small>
          </>}
        </section>
        <section className="plan-preview">
          <div className="row">
            <h3>{i18n.t(strings.atlas.plan.proposedChanges)}</h3>
            <button type="button" className="btn push" onClick={()=>setDiff(!diff)}>{diff?'Show tree':'Show diff'}</button>
          </div>
          {model && <div className="plan-exchange">
            <p>{local ? (initial.rows.length>8 ? 'Narrow to 8 items for one local run.' : 'Export the request, download the local runner and load its JSON reply.')
              : 'Review the request and estimated cost before sharing it with a provider. Export includes the scope, context and child names.'}</p>
            {local && <details open><summary>{i18n.t(strings.atlas.plan.localCommand)}</summary>
              <p>{i18n.t(strings.atlas.plan.runInTheDownloadFolderWithJqAnd)}</p>
              <button className="btn" type="button" onClick={()=>download(new Blob([runner],{type:'text/plain'}),filename)}>{filename} ↓</button>
              <pre>{command}</pre>
            </details>}
            <div className="row">
              {replay && <button type="button" className="btn" disabled={reading} onClick={()=>void load()}>
                {'Try recorded reply · '+recorded.reply.model}
              </button>}
              <button type="button" className="btn" disabled={!allowed} onClick={()=>download(new Blob([JSON.stringify(payload,null,2)],{type:'application/json'}),'atlas-request.json')}>{i18n.t(strings.atlas.plan.exportJSON)}</button>
              <label className="field">{i18n.t(strings.atlas.plan.loadReply)}<input type="file" accept=".json,application/json" disabled={reading || !allowed} onChange={e=>{
                  const file = e.currentTarget.files?.[0]
                  if (file) void load(file)
                  e.currentTarget.value=''
                }}/>
              </label>
            </div>
            <p>{imported ? 'Imported · '+imported+' · source unverified' : 'Awaiting response · offline patterns shown below'}</p>
            {imported && <details><summary>{i18n.t(strings.atlas.plan.comparePatternsAndExistingItems)}</summary>
              <p>{i18n.t(strings.atlas.plan.offline)} {initial.rows.map(r=>r.name).join(', ')}</p>
              <p>{i18n.t(strings.atlas.plan.existing)} {tree.children(id).slice(0,80).map(t=>t.name).join(', ') || 'None'}</p>
            </details>}
          </div>}
          {initial.note && <p>{initial.note}</p>}
          {!rows.length && <p>{i18n.t(strings.atlas.plan.noEligibleChangesCheckLocksNamesAndExclusions)}</p>}
          {rows.map((row,i)=>{
            const depth = kinds.indexOf(row.kind) - kinds.indexOf(rows[0]?.kind ?? 'sector')
            const disabled = model && !imported
            return <article key={i} style={{marginInlineStart:diff ? 0 : Math.max(0,depth)*13}}>
              <label aria-label={row.name}><input type="checkbox" checked={row.take} onChange={e=>toggle(i,e.target.checked)}
                disabled={disabled || (row.parent>=0 && !rows[row.parent]?.take)}/>
                <span><small>{describe(tree,id,world.name,rows,row)}</small><b>{row.name}</b></span>
              </label>
              {diff || row.target ? <>
                {row.target?.description && <del>{row.target.description}</del>}
                {diff && !row.target && <input aria-label={'Proposed name for item '+String(i+1)} value={row.name}
                  disabled={disabled} maxLength={160} onChange={e=>edit(i,{name:e.target.value})}/>}
                <textarea aria-label={'Proposed description for '+row.name} rows={3} value={row.description}
                  disabled={disabled} maxLength={800} onChange={e=>edit(i,{description:e.target.value})}/>
              </> : <p>{row.description}</p>}
            </article>
          })}
        </section>
      </div>
      <footer className="plan-edit-footer">
        <span role="status">{error || blocker || String(chosen)+' of '+String(rows.length)+' selected · Undo as one edit'}</span>
        <button className="btn primary push" type="submit" disabled={!ready}>{i18n.t(strings.atlas.plan.accept)} {chosen}</button>
      </footer>
    </form>
  </Modal>
}
