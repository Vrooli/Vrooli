import { cleanup, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { setLocale } from '../../i18n'
import { expectNoA11yViolations, renderWithProviders } from '../../test-utils'
import { loadWorld } from '../client'
import { AtlasContext } from '../context'
import type { Atlas, Change, Connection, Document, SystemItem, Tile } from '../model'
import { useNavigation } from '../navigation'
import { applyChanges, project } from '../projection'
import { proposeChanges } from '../review/client'
import { ConnectView } from './index'

vi.mock('../client',()=>({loadWorld:vi.fn()}))
vi.mock('../review/client',()=>({proposeChanges:vi.fn()}))

const first = {id:'learning',name:'Campus',revision:2}
const other = {id:'other',name:'Outside',revision:7}
const tiles:Tile[] = [
  {id:'school',name:'Education',kind:'sector',parent:''},
  {id:'lab',name:'Remote lab',kind:'domain',parent:'school'},
  {id:'seat',name:'Seat handoff',kind:'capability',parent:'lab'},
  {id:'queue',name:'Turn queue',kind:'app',parent:'seat'},
]
const systems:SystemItem[] = ['agent-manager','web-console','device-control'].map(id=>({
  name:id,id,kind:'scenario',source:'Repository',dependencies:[],revision:'v1',
}))
const links:Connection[] = systems.map(item=>({
  id:'link-'+item.id,target:'seat',system:item.id,relation:'compose',status:'proposed',rationale:'Check transfer',
}))
const start:Document[] = [
  ...tiles.map(tile=>({kind:'tile',id:tile.id,data:tile})),
  ...links.map(link=>({kind:'connection',id:link.id,data:link})),
]
const written = vi.fn<(changes:Change[])=>void>()
const refresh = () => Promise.resolve()

function Workspace({initial=start}:{initial?:Document[]}) {
  const nav = useNavigation()
  const [state,setState] = useState({world:first,docs:initial})
  const value:Atlas = {
    ...nav,...nav.place,...state,...project(state.docs),systems,worlds:[state.world,other],
    notify:vi.fn(),busy:false,metric:'links',setMetric:vi.fn(),measure:()=>({value:null,label:'—'}),
    prefs:{compact:false,motion:false,largeLabels:false,showValues:true,tooltips:true,reviewer:'Ada',refreshSource:false},
    updatePrefs:vi.fn(),pinned:[],pin:vi.fn(),canUndo:false,canRedo:false,undo:refresh,redo:refresh,
    source:'Scan',refreshSource:refresh,refresh,commit:(_message,changes)=>{
      const revision = state.world.revision+1
      setState({world:{...state.world,revision},docs:applyChanges(state.docs,changes,revision).docs})
      written(changes)
      return Promise.resolve()
    },
  }
  return <AtlasContext.Provider value={value}><ConnectView/></AtlasContext.Provider>
}

beforeEach(async()=>{
  await setLocale('en')
  history.replaceState(null,'','/#connect')
  HTMLElement.prototype.scrollIntoView=vi.fn()
  vi.mocked(loadWorld).mockResolvedValue({world:other,docs:start})
  vi.mocked(proposeChanges).mockResolvedValue('proposal@1')
})
afterEach(()=>{cleanup();vi.clearAllMocks()})

const button = (name:string|RegExp) => screen.getByRole('button',{name})
describe('Connect',()=>{
  it('opens an accessible flow and keeps the selected provider when switching to Matrix',async()=>{
    const {container}=renderWithProviders(<Workspace/>)
    const user = userEvent.setup()
    expect(button('Agent Manager Proposed provider')).toHaveAttribute('aria-pressed','true')
    await expectNoA11yViolations(container)
    await user.click(button('Web Console Proposed provider'))
    expect(location.hash).toContain('seat/web-console')
    await user.click(button('Matrix view'))
    const cell = button('Seat handoff and Web Console · Proposed')
    expect(cell).toHaveAttribute('aria-pressed','true')
    await user.click(button('Seat handoff and Device Control · Proposed'))
    await user.click(button('Flow view'))
    expect(button('Device Control Proposed provider')).toHaveAttribute('aria-pressed','true')
  })

  it('ranks exact matches, abstains on weak evidence and supports new builds',async()=>{
    renderWithProviders(<Workspace/>)
    const user = userEvent.setup()
    await user.click(button('Change plan'))
    await user.type(screen.getByRole('searchbox',{name:'Find a plan'}),'Turn queue')
    await user.click(button(/Turn queue/))
    expect(screen.getByRole('heading',{name:'No clear match'})).toBeVisible()
    await user.click(button('Refine search'))
    const input = screen.getByRole('searchbox',{name:'Match behavior'})
    await user.type(input,'Device Control{Enter}')
    expect(screen.getByRole('heading',{name:'Device Control'})).toBeVisible()
    await user.click(button('Clear search'))
    await user.click(button('Plan a new build'))
    expect(screen.getByRole('combobox',{name:'Change type'})).toHaveValue('build')
  })

  it('retains Matrix while changing plans, and refuses to edit a missing target',async()=>{
    history.replaceState(null,'','/#connect/removed/web-console/change')
    renderWithProviders(<Workspace/>)
    const user=userEvent.setup()
    expect(screen.getByRole('heading',{name:'Plan unavailable in Campus'})).toBeVisible()
    expect(screen.queryByRole('dialog')).toBeNull()
    await user.click(button('Change plan'))
    await user.click(button('Matrix view'))
    await user.click(button('Change plan'))
    await user.click(button(/Turn queue/))
    expect(screen.getByRole('table')).toBeVisible()
    expect(button('Turn queue and Web Console · Explore')).toBeVisible()
    expect(written).not.toHaveBeenCalled()
  })

  it('shows the surviving owners after a partial retirement is applied',()=>{
    const initial: Document[] = [
      ...start.filter(doc=>doc.id!=='link-agent-manager'),
      {kind:'decision',id:'archive-agent',data:{
        id:'archive-agent',type:'assignment',target:'seat',targetName:'Seat handoff',author:'Ada',
        relation:'archive',status:'accepted',createdAt:'2026-12-31',providers:['agent-manager'],
        successors:[],rationale:'Move to the other owners',versions:{},worldRevision:1,
      }},
    ]
    renderWithProviders(<Workspace initial={initial}/>)
    expect(button('Web Console Proposed provider')).toBeVisible()
    expect(button('Device Control Proposed provider')).toBeVisible()
    expect(screen.queryByRole('button',{name:/Agent Manager Proposed removal/})).toBeNull()
  })

  it('persists a draft, proposes the exact owner set and leaves coverage to review',async()=>{
    renderWithProviders(<Workspace/>)
    const user=userEvent.setup()
    await user.click(button('Plan a change'))
    expect(button('Save proposal')).toBeDisabled()
    await user.selectOptions(screen.getByRole('combobox',{name:'Change type'}),'merge')
    await user.type(screen.getByRole('textbox',{name:'Reason'}),'One owner')
    await user.click(button('Save proposal'))
    expect(written).toHaveBeenCalledWith([expect.objectContaining({
      kind:'decision',data:expect.objectContaining({status:'draft',providers:systems.map(s=>s.id)}),
    })])
    await user.click(button('Review providers ↗'))
    const call=vi.mocked(proposeChanges).mock.calls[0]
    expect(call?.[0]).toMatchObject({id:first.id,revision:3})
    expect(call?.[1].filter(c=>c.kind==='connection').map(c=>c.id)).toEqual(links.map(l=>l.id))
    expect(written).toHaveBeenCalledTimes(1)
    expect(location.hash).toContain('proposals')
  })

  it('records directional comparisons on the selected peer and undoes only that decision',async()=>{
    renderWithProviders(<Workspace/>)
    const user=userEvent.setup()
    await user.click(button('Across worlds'))
    await user.selectOptions(await screen.findByRole('combobox',{name:'Compare entry'}),'queue')
    await user.click(button('Record decision'))
    await user.selectOptions(screen.getByRole('combobox',{name:'Relationship'}),'Adapt for this world')
    await user.type(screen.getByRole('textbox',{name:'Reason'}),'Require expiry')
    await user.click(button('Save decision'))
    expect(screen.getByRole('heading',{name:'Adapt for this world'})).toBeVisible()
    expect(written.mock.calls[0]?.[0][0]?.data).toMatchObject({target:'seat',peer:'queue',fromRevision:2,toRevision:7})
    await user.click(button('Decisions · 1'))
    await user.click(within(screen.getByRole('dialog')).getByRole('button',{name:'Undo latest'}))
    expect(written.mock.calls[1]?.[0]).toEqual([{kind:'decision',id:written.mock.calls[0]?.[0][0]?.id,data:{},remove:true}])
    expect(button('Decisions · 0')).toBeVisible()
  })
})

