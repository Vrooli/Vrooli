import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { ChevronRight, PackageOpen } from 'lucide-react'
import { useAtlas } from '../context'
import type { Connection, Tile } from '../model'
import { hierarchy } from '../plan/hierarchy'
import { Modal } from '../shared'
import { linkLabel, systemTitle, type Lead } from './matching'

interface EvidenceProps {
  tile: Tile
  matches: Lead[]
  lead?: Lead
  query: string
  explore:(id: string)=>void
  choose:(target:string)=>void
  method:()=>void
  retire:()=>void
}
export function Evidence({tile,matches,lead,query,explore,choose,method,retire}:EvidenceProps) {
  const atlas = useAtlas()
  const tree = hierarchy(atlas)
  if (!lead) {
    const candidates = matches.filter(x=>x.cited || x.clear || (x.cosine >= .1 && x.words.length >= 2)).slice(0,4)
    return <section className="cx-side">
      <div className="eyebrow">{i18n.t(strings.atlas.connect.weakLeads)}</div>
      <p>{i18n.t(strings.atlas.connect.selectAnAppToInspectTheEvidence)}</p>
      <div className="cx-results">
        {candidates.map(x=><button key={x.item.id} onClick={()=>explore(x.item.id)}>
          <PackageOpen size={18}/><span>{systemTitle(x.item)}<small>{linkLabel(x)}</small></span>
          <ChevronRight size={16}/>
        </button>)}
      </div>
      {!candidates.length && <p>{i18n.t(strings.atlas.connect.noStrongerLeadsTryAMoreSpecificSearch)}</p>}
      <button className="btn" onClick={method}>{i18n.t(strings.atlas.connect.rankingMethod)}</button>
    </section>
  }
  const {item,link} = lead
  const title = systemTitle(item)
  const connected = atlas.links.filter(c => c.system===item.id && tree.has(c.target))
  const status = item.missing ? 'Missing manifest' : link?.status === 'accepted' ? 'Accepted provider' :
    link?.evidence?.length ? 'Source inspection' : link ? 'Proposed provider' : lead.exact ? 'Name match' :
    lead.clear ? 'Suggested comparison' : 'Exploring · weak evidence'
  const stale = !!link?.revision && link.revision !== item.revision
  function visit(panel:string) { atlas.go({target:tile.id,system:item.id,panel,focus:item.id}) }
  return <section className="cx-side" aria-label={i18n.t(strings.atlas.connect.providerEvidence)}>
    <div aria-live="polite">
      <span className="eyebrow">{status}</span>
      <h2>{title}</h2>
      <p>{link?.rationale || item.description || 'No description available.'}</p>
    </div>
    <div className="cx-risk">
      <strong>{typeof link?.risk === 'string' ? link.risk : 'What still needs proof?'}</strong>
      <p>{stale ? 'Source evidence changed since this link was reviewed. Check the operation again.' :
        item.missing ? 'Check the source ID and restore a current manifest before assigning this provider.' :
        link ? 'Test the full operation, including what happens when this owner fails.' :
        lead.cosine || lead.exact ? 'Check the operation and its failure cases before relying on this app.' :
        'This pair has no text match. Inspect the source or refine your search.'}</p>
    </div>
    <div className="cx-actions">
      <button className="btn primary" onClick={()=>visit('inspect')}>{item.kind==='resource'?'Inspect resource ↗':'Inspect app ↗'}</button>
      <button className="btn" onClick={()=>atlas.go({view:'systems',target:tile.id,system:item.id,
        focus:item.kind==='resource' ? 'declared' : 'import'})}>{item.kind==='resource'?'Declared':'Imports'}</button>
    </div>
    <details>
      <summary>{i18n.t(strings.atlas.connect.whyThisPair)}</summary>
      <p>{lead.exact && 'Exact name. '}{lead.cited && 'Cited as a design reference. '}{i18n.t(strings.atlas.connect.sharedTermsAndConcepts)} {lead.words.join(', ') || 'none'}<br/>{i18n.t(strings.atlas.connect.textCosine)} {lead.cosine.toFixed(3)}{query && ` for “${query}”`}</p>
      <p>{lead.edges.join('. ') || 'No captured dependency to a mapped neighbor.'}</p>
      <p>{item.name} · {item.source}<br/>{atlas.source}</p>
      {item.manifest && <code>{item.manifest}</code>}
      {link?.evidence?.map(path=><code key={path}>{path}</code>)}
      {item.warnings?.map(w=><p className="cx-warning" key={w}>{w}</p>)}
      <button className="btn" onClick={method}>{i18n.t(strings.atlas.connect.rankingMethod)}</button>
    </details>
    <details>
      <summary>{i18n.t(strings.atlas.connect.planLinks)} {connected.length}</summary>
      <div className="cx-results">
        {connected.map(c=><button key={c.id} onClick={()=>choose(c.target)}>
          <span>{tree.byId.get(c.target)?.name}<small>{c.relation} · {c.status}</small></span><ChevronRight size={15}/>
        </button>)}
      </div>
      {!connected.length && <p>{i18n.t(strings.atlas.connect.noLinksRecordedYet)}</p>}
      <button className="btn" onClick={()=>atlas.open('choose-plan','keep-system')}>{i18n.t(strings.atlas.connect.exploreAnotherPair)}</button>
    </details>
    <div className="stack">
      <button className="btn" onClick={()=>visit('impact')}>{i18n.t(strings.atlas.connect.traceImpact)}</button>
      <button className="btn" onClick={retire}>{i18n.t(strings.atlas.connect.considerRetirement)}</button>
    </div>
  </section>
}

export function ResponsibilityTrace({tile,links,choose}:{tile:Tile;links:Connection[];choose:(id:string)=>void}) {
  const atlas = useAtlas()
  const byId = new Map(atlas.systems.map(s=>[s.id,s]))
  return <Modal title={tile.name} subtitle="Follow the responsibility across providers" onClose={atlas.close}>
    <p>{tile.outcome || tile.description}</p>
    <div className="cx-results">
      {links.map((link,i)=>{
        const item = byId.get(link.system)
        return <button key={link.id} disabled={!item} onClick={()=>choose(link.system)}>
          <span>{i+1}. {item ? systemTitle(item) : link.system} · {typeof link.role === 'string' ? link.role : link.relation}
            <small>{link.rationale}</small>
            {typeof link.risk === 'string' && <small>{link.risk}</small>}
            {link.evidence?.map(path=><code key={path}>{path}</code>)}
          </span>
          <ChevronRight size={18}/>
        </button>
      })}
    </div>
    <p>{i18n.t(strings.atlas.connect.eachStepDescribesAnOwnerSResponsibilityPassing)}</p>
    <div className="cx-actions">
      <button className="btn primary" onClick={()=>atlas.open('simulate',tile.id)}>{i18n.t(strings.atlas.connect.runSimulation)}</button>
      <button className="btn" onClick={()=>atlas.open('assessment',tile.id)}>{tile.id==='seat-handoff' ? i18n.t(strings.atlas.connect.testAFieldChange) : 'Assess a release'}</button>
    </div>
  </Modal>
}

export function ScopeComparison({tile,choose}:{tile:Tile;choose:(target:string)=>void}) {
  const atlas = useAtlas()
  const tree = hierarchy(atlas)
  const children = tree.children(tile.id)
  const alternatives = children.length ? children : tree.children(tile.parent).filter(t=>t.id!==tile.id)
  const byId = new Map(atlas.systems.map(s=>[s.id,s]))
  const owners = (target:string) => atlas.links.filter(c=>c.target===target).map(link=>{
    const item = byId.get(link.system)
    return (item ? systemTitle(item) : link.system)+' · '+link.status
  }).join(', ') || 'No assigned provider'
  return <Modal title={i18n.t(strings.atlas.connect.compareScopes)} subtitle={tile.name} onClose={atlas.close}>
    <div className="eyebrow">{i18n.t(strings.atlas.connect.currentScope)}</div>
    <h3>{tile.name}</h3>
    <p>{tile.description || tile.outcome}</p>
    <p>{owners(tile.id)}</p>
    <div className="eyebrow">{children.length ? 'Split into responsibilities' : 'Related entries'}</div>
    <div className="cx-results">
      {alternatives.map(item=><button key={item.id} onClick={()=>choose(item.id)}>
        <span>{item.name}<small>{item.description || item.outcome}</small><small>{owners(item.id)}</small></span>
        <ChevronRight size={15}/>
      </button>)}
    </div>
    {!alternatives.length && <p>{i18n.t(strings.atlas.connect.addANeighboringScopeToCompareResponsibilities)}</p>}
    <div className="cx-actions">
      <button className="btn" onClick={()=>atlas.go({view:'plan',target:tile.id,panel:'edit',focus:tile.id})}>{i18n.t(strings.atlas.connect.editScope)}</button>
      <button className="btn" onClick={()=>atlas.open('routes',tile.id)}>{i18n.t(strings.atlas.connect.comparePaths)}</button>
    </div>
  </Modal>
}
