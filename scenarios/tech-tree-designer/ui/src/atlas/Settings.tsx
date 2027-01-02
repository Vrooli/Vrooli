import { i18n } from "../i18n"
import { HealthCard } from "../features/health/HealthCard"
import { useState, lazy, Suspense } from 'react'
import { BookOpen, Database, FileJson, GitFork, Keyboard, Palette, Radio, ScanSearch, type LucideIcon } from 'lucide-react'
import { getLocaleConfig, getCurrentLocale, setLocale, SUPPORTED_LOCALES, useTranslation } from '../i18n'
import { useTheme } from '../theme/ThemeProvider'
import { strings } from '../consts/strings'
import { selectors } from '../consts/selectors'
import { useAtlas } from './context'
import { Modal } from './shared'
import { download } from './download'
import './settings.css'

const Graph = lazy(()=>import('../features/graph/GraphPage').then(m=>({default:m.GraphPage})))
const Ontology = lazy(()=>import('../features/ontology/OntologyPage').then(m=>({default:m.OntologyPage})))

const sections:[string,LucideIcon][]=[
  ['Appearance',Palette],['Map',ScanSearch],['Sources',Radio],['Data',Database],['Guide',BookOpen]
]
const tips=[
  ['Ctrl / ⌘ K','Search the world and run commands'],
  ['Ctrl / ⌘ I','Capture a new thought'],
  ['Ctrl / ⌘ Z','Undo a change'],
  ['Ctrl / ⌘ ⇧ Z','Redo a change'],
  ['Esc','Dismiss a dialog']
]
export function Settings(){
  const a=useAtlas()
  const {panel,close,open,prefs,updatePrefs,world,warnings,source,observedAt,sourceRevision}=a
  const {t}=useTranslation()
  const {choice,setTheme}=useTheme()
  const [tab,choose]=useState(panel==='help'?4:0)
  const [reading,busy]=useState(false)
  if(panel==='imports'||panel==='capabilities') return <Modal wide onClose={close} title={panel==='imports'?'Import graph':'Source ontology'}
    subtitle="Repository source · separate from the active world" className="source-modal">
    <Suspense fallback={<p>{i18n.t(strings.atlas.workspace.readingSource)}</p>}>{panel==='imports'?<Graph/>:<Ontology/>}</Suspense>
  </Modal>
  return <Modal title={panel==='help'?'Atlas guide':t(strings.pages.settings.title)} onClose={close} wide className="atlas-settings">
    <div className="preferences" data-testid={selectors.pages.settings}>
      <nav>{sections.map(([label,Icon],i)=><button key={label} aria-pressed={tab===i} onClick={()=>choose(i)}><Icon size={17}/>{label}</button>)}</nav>
      <div className="preference-content stack">
      {tab===0&&<>
        <h3>{t(strings.pages.settings.themeHeading)}</h3>
        <div role="group" aria-label={t(strings.theme.switcherLabel)} className="choose-theme" data-testid={selectors.theme.switcher}>{(['dark','light','system'] as const).map(o=>
          <button key={o} aria-pressed={choice===o} data-testid={selectors.settingsPage.themeOption({choice:o})} onClick={()=>setTheme(o)}>
            <span className={'theme-preview '+o}><i/><i/><i/><i/></span>{t(strings.theme.choice[o])}
          </button>)}</div>
        <label className="pref-option"><span>{i18n.t(strings.atlas.workspace.motion)}<small>{i18n.t(strings.atlas.workspace.followYourOperatingSystemSReducedMotionSetting)}</small></span><input type="checkbox" checked={prefs.motion} onChange={e=>updatePrefs({motion:e.target.checked})}/></label>
        <label className="pref-option"><span>{i18n.t(strings.atlas.workspace.compactLists)}<small>{i18n.t(strings.atlas.workspace.useTighterSpacingWithAMouseOrTrackpad)}</small></span><input type="checkbox" checked={prefs.compact} onChange={e=>updatePrefs({compact:e.target.checked})}/></label>
        <div className="pref-option"><span>{t(strings.pages.settings.localeHeading)}<small>{i18n.t(strings.atlas.workspace.someToolsAreAvailableOnlyInEnglish)}</small></span>
          <div role="group" aria-label={t(strings.locale.switcherLabel)} className="row" data-testid={selectors.locale.switcher}>{SUPPORTED_LOCALES.map(code=><button key={code} data-testid={selectors.locale.toggle({code})} className={'btn '+(getCurrentLocale()===code?'primary':'')} onClick={()=>void setLocale(code)}>{getLocaleConfig(code).nativeLabel}</button>)}</div></div>
      </>}
      {tab===1&&<>
        <h3>{i18n.t(strings.atlas.workspace.mapDisplay)}</h3>
        <p>{i18n.t(strings.atlas.workspace.areaRepresentsTheNumberOfAppsChooseA)}</p>
        <label className="pref-option">{i18n.t(strings.atlas.workspace.largerLabels)}<input type="checkbox" checked={prefs.largeLabels} onChange={e=>updatePrefs({largeLabels:e.target.checked})}/></label>
        <label className="pref-option">{i18n.t(strings.atlas.workspace.valuesInsideTiles)}<input type="checkbox" checked={prefs.showValues} onChange={e=>updatePrefs({showValues:e.target.checked})}/></label>
        <label className="pref-option">{i18n.t(strings.atlas.workspace.pointerPreviews)}<input type="checkbox" checked={prefs.tooltips} onChange={e=>updatePrefs({tooltips:e.target.checked})}/></label>
        <button className="btn" onClick={()=>a.go({view:'plan',panel:'plan-metrics'},true)}>{i18n.t(strings.atlas.workspace.chooseAMetric)}</button>
        <button className="btn" onClick={()=>a.go({view:'plan',world:'scale'},true)}>{i18n.t(strings.atlas.workspace.explore200000GeneratedApplications)}</button>
      </>}
      {tab===2&&<>
        <h3>{i18n.t(strings.atlas.workspace.repositoryInventory)}</h3><p>{source}</p>
        {observedAt&&<span className="muted">{new Date(observedAt).toLocaleString()}</span>}
        {sourceRevision&&<code>{sourceRevision}</code>}
        {!!warnings?.length&&<details><summary>{warnings.length} {i18n.t(strings.atlas.workspace.sourceWarnings)}</summary>{warnings.map((w,i)=><p key={i}>{w}</p>)}</details>}
        <label className="pref-option">{i18n.t(strings.atlas.workspace.refreshInventoryOnReturn)}<input type="checkbox" checked={prefs.refreshSource} onChange={e=>updatePrefs({refreshSource:e.target.checked})}/></label>
        <div className="row world-actions">
          <button className="btn primary" disabled={reading} onClick={()=>{busy(true);void a.refreshSource().finally(()=>busy(false))}}>{reading?'Refreshing…':'Refresh sources'}</button>
          <button className="btn" onClick={()=>open('imports')}>{i18n.t(strings.atlas.workspace.importGraphDOT)}</button>
          <button className="btn" onClick={()=>open('capabilities')}>{i18n.t(strings.atlas.workspace.sourceOntology)}</button>
        </div>
        <p>{i18n.t(strings.atlas.workspace.importLinksDeclaredDependenciesAndOperationalChecksAre)}</p>
      </>}
      {tab===3&&<>
        <HealthCard/><h3>{i18n.t(strings.atlas.workspace.storageSharing)}</h3>
        <p>{i18n.t(strings.atlas.workspace.yourWorldsAndRevisionsLiveInAtlasOn)}</p>
        <label className="field">{i18n.t(strings.atlas.workspace.reviewerNameOnThisBrowser)}<input value={prefs.reviewer} onChange={e=>updatePrefs({reviewer:e.target.value})} maxLength={80} placeholder={i18n.t(strings.atlas.workspace.optionalDisplayName)}/></label>
        <div className="row world-actions"><button className="btn" onClick={()=>open('briefs')}>{i18n.t(strings.atlas.workspace.contributors)}</button>
        <button className="btn" onClick={()=>open('history')} disabled={world.id==='scale'}>{i18n.t(strings.atlas.workspace.revisionHistory)}</button></div>
        <button className="btn" disabled={world.id==='scale'} onClick={()=>download(`atlas-${world.id}-r${world.revision}`,{world,docs:a.docs})}><FileJson size={16}/>{i18n.t(strings.atlas.workspace.exportPrivateWorld)}</button>
        <button className="btn" onClick={()=>open('worlds')}><GitFork size={16}/>{i18n.t(strings.atlas.workspace.forkOrSwitchWorlds)}</button>
      </>}
      {tab===4&&<>
        <h3>{i18n.t(strings.atlas.workspace.oneEcosystemThreePerspectives)}</h3>
        <p>{i18n.t(strings.atlas.workspace.startInPlanZoomIntoACapabilityOr)}</p>
        <p>{i18n.t(strings.atlas.workspace.captureAnIdeaBeforeYouKnowWhereIt)}</p>
        {a.worlds.some(w=>w.id==='atlas')&&<button className="btn" onClick={()=>a.go({world:'atlas',target:'',system:'',view:'plan',panel:'knowledge',focus:'atlas-purpose'},true)}>
          <BookOpen size={16}/>{i18n.t(strings.atlas.workspace.origin)}
        </button>}
        <div className="row"><Keyboard size={16}/><h4>{i18n.t(strings.atlas.workspace.shortcuts)}</h4></div>
        {tips.map(([key,text])=><div className="pref-option" key={key}>{text}<kbd>{key}</kbd></div>)}
        <button className="btn" onClick={()=>open('capture')}>{i18n.t(strings.atlas.workspace.captureAThought)}</button>
      </>}
      </div>
    </div>
  </Modal>
}
