import {renderWithProviders} from '../../test-utils'
import {afterEach,beforeEach,describe,expect,it,vi} from 'vitest'
import {cleanup,fireEvent,screen,waitFor,within} from '@testing-library/react'
import {useState} from 'react'
import {setLocale} from '../../i18n'
import {AtlasContext} from '../context'
import type {Atlas,Document,Place,Tile} from '../model'
import {applyChanges} from '../projection'
import {initialRelease} from './graph'
import {SystemsPanel,SystemsView} from './index'
import {ScopeContent} from './Scope'
import {example} from './simulation'

function scenario() {
  const tiles: Tile[] = [
    {id:'seat-handoff',parent:'',kind:'capability',name:'Seat handoff'},
    {id:'lease',parent:'seat-handoff',kind:'app',name:'Lease Broker'},
    {id:'queue',parent:'seat-handoff',kind:'app',name:'Turn Queue'},
    {id:'other',parent:'seat-handoff',kind:'app',name:'Badge Office'},
  ]
  const docs: Document[] = tiles.slice(1).map(({id}) => ({
    id,kind:'release',data:{
      ...initialRelease(id,[]),costUnknown:false,cost:id === 'lease' ? 9000 : id === 'queue' ? 13000 : 52000,
      deps:id === 'queue' ? ['lease'] : [], providers:id === 'queue' ? ['web-console'] : [],
    },
  }))
  return {tiles,docs}
}
function App({scale = false, system = '', scope}: {scale?: boolean; system?: string; scope?: Document[]}) {
  const [source, setSource] = useState(() => {
    const study = scenario()
    if (scope) study.docs.push(...scope)
    return scale ? {...study,docs:[]} : study
  })
  const [place,setPlace] = useState<Required<Place>>({
    world:scale ? 'scale' : 'study',target:'queue',system,panel:'',focus:'',view:'systems',
  })
  const go: Atlas['go'] = delta => setPlace({...place,focus:'',panel:'',...delta})
  const atlas: Atlas = {
    ...place, ...source, go, world:{id:place.world,name:'Lab',revision:1}, worlds:[],
    systems:[
      {id:'missing',name:'Web Console (past)',kind:'scenario',missing:true,source:'test',dependencies:[]},
      {id:'web-console',name:'Aquila',kind:'scenario',source:'test',dependencies:[]},
    ],
    prefs:{motion:false,compact:false,largeLabels:false,showValues:true,tooltips:false,reviewer:'Test',refreshSource:false},
    updatePrefs:vi.fn(), links:[], source:'test', refreshSource:vi.fn(), back:vi.fn(), forward:vi.fn(),
    open:(panel,focus) => go({panel,focus:focus ?? ''}), close:() => go({}), canBack:false, canForward:false,
    canUndo:false,canRedo:false,undo:vi.fn(),redo:vi.fn(),busy:false,refresh:vi.fn(),notify:vi.fn(),
    metric:'count',setMetric:vi.fn(),measure:vi.fn(),pinned:[],pin:vi.fn(),
    commit:(_message,changes) => {
      setSource({...source,docs:applyChanges(source.docs,changes,2).docs})
      return Promise.resolve()
    },
  }
  return <AtlasContext.Provider value={atlas}>
    {scope ? <ScopeContent id="queue"/> : <><SystemsView/><SystemsPanel/></>}
  </AtlasContext.Provider>
}

const button = (name: RegExp) => screen.getByRole('button',{name})
const click = (name: RegExp) => fireEvent.click(button(name))

describe('Systems',() => {
  beforeEach(async() => {
    await setLocale('en')
    Object.defineProperty(HTMLElement.prototype,'scrollIntoView',{value:vi.fn(() => Promise.resolve()),configurable:true})
  })
  afterEach(() => {
    cleanup()
    Reflect.deleteProperty(HTMLElement.prototype,'scrollIntoView')
  })

  it('tracks a shared cost, disables cycles and discards cancelled changes',() => {
    renderWithProviders(<App/>)
    click(/^List$/)
    click(/Edit dependencies for Lease Broker/)
    expect(screen.getByRole('checkbox',{name:/Turn Queue/})).toBeDisabled()
    click(/Cancel/)
    click(/^Graph$/)
    click(/^Edit dependencies$/)
    fireEvent.click(screen.getByRole('checkbox',{name:/Badge Office/}))
    expect(screen.getByText(/\$11,000 over budget/)).toBeInTheDocument()
    click(/Cancel/)
    expect(screen.getByText(/^\$22,000$/)).toBeInTheDocument()
  })

  it('saves a normal run separately from a missing-evidence replay and invalidates the old result on edit',async() => {
    renderWithProviders(<App/>)
    click(/Simulate app/)
    fireEvent.change(screen.getByLabelText(/When evidence is missing/),{target:{value:'continue'}})
    click(/^Transfer control$/)
    await within(screen.getByRole('dialog')).findByText(/^Passed$/)
    fireEvent.change(screen.getByLabelText(/Revocation/),{target:{value:'missing'}})
    expect(screen.getByText(/Previous run/)).toBeInTheDocument()
    click(/^Transfer control$/)
    await within(screen.getByRole('dialog')).findByText(/^Counterexample$/)
    click(/^Close$/)
    expect(button(/Simulate app.*Counterexample/)).toBeEnabled()
  })

  it('lets the keyboard select the exact provider before stale partial matches',async() => {
    renderWithProviders(<App/>)
    click(/^Inventory$/)
    const search = screen.getByLabelText(/Filter apps/)
    fireEvent.change(search,{target:{value:'web console'}})
    fireEvent.keyDown(search,{key:'Enter'})
    await waitFor(() => expect(button(/Plan with this app/)).toBeEnabled())
    expect(screen.getByRole('heading',{name:/Web Console/})).toBeInTheDocument()
  })

  it('identifies a missing provider without showing an unrelated replacement',() => {
    renderWithProviders(<App system="retired-provider"/>)
    expect(screen.getByText(/retired-provider/)).toBeInTheDocument()
    expect(screen.queryByRole('heading',{name:/Web Console/})).not.toBeInTheDocument()
    expect(button(/Refresh inventory/)).toBeEnabled()
  })

  it('opens a reproduced failure even when an earlier receipt also needs a refresh',() => {
    const contract = {...example('lease','handoff'),revision:1}
    const {container} = renderWithProviders(<App scope={[
      {kind:'simulation',id:'lease',data:{
        id:'lease',contract,revision:1,subject:'prior provider revision',
        at:'2026-12-31T17:00:00Z',fault:'normal',result:'Passed',
      }},
      {kind:'contract',id:'queue',data:{...example('queue','handoff'),revision:1,guard:false}},
    ]}/>)
    const opened = container.querySelectorAll('details[open] summary')
    expect(opened).toHaveLength(1)
    expect(opened[0]).toHaveTextContent('Turn Queue')
    expect(opened[0]).toHaveTextContent('Counterexample')
  })

  it('previews exact IDs without offering mutations in the scale study',() => {
    renderWithProviders(<App scale/>)
    click(/^Find an app$/)
    const search = screen.getByRole('searchbox')
    fireEvent.change(search,{target:{value:'#lease'}})
    fireEvent.keyDown(search,{key:'Enter'})
    expect(screen.getByRole('heading',{name:/Lease Broker/})).toBeInTheDocument()
    expect(screen.queryByRole('button',{name:/Add to shortlist/})).not.toBeInTheDocument()
    click(/Simulate app/)
    expect(screen.queryByRole('button',{name:/Save contract/})).not.toBeInTheDocument()
  })
})
