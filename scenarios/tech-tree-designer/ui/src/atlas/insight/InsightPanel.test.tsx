import {renderWithProviders} from '../../test-utils'
import { useState } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, cleanup, fireEvent, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { i18n } from '../../i18n'
import { strings } from '../../consts/strings'
import { AtlasContext } from '../context'
import { applyChanges, project } from '../projection'
import type { Atlas, Document, Place, Tile } from '../model'
import { initialRelease } from '../systems/graph'
import { InsightPanel } from './index'
import { record } from './records'

const tiles:Tile[] = [
  {kind:'sector',id:'s',parent:'',name:'Learning'},
  {kind:'domain',id:'d',parent:'s',name:'Remote labs'},
  {kind:'capability',id:'c',parent:'d',name:'Hand off seats'},
  {kind:'app',id:'a',parent:'c',name:'Lease Broker'},
  {kind:'app',id:'b',parent:'c',name:'Turn Queue'},
]
const seed:Document[] = [
  ...tiles.map(tile => record('tile',tile)),record('release',initialRelease('a',[],'web-console')),
  record('release',{...initialRelease('b',[]),deps:['a']}),
]
function Scene({start,fail=false,ack,inventoryOpening}:{start:Place;inventoryOpening?:boolean;fail?:boolean;ack?:Promise<void>}) {
  const [location,go] = useState(start)
  const [docs,write] = useState(seed)
  const [revision,setRevision] = useState(1)
  const world = {id:'learning',name:'Learning',revision}
  const atlas:Atlas = {
    ...project(docs),docs,inventoryOpening,worlds:[world],view:'plan',target:'',system:'',panel:'',focus:'',...location,world,
    prefs:{motion:false,compact:false,largeLabels:false,showValues:true,tooltips:true,reviewer:'Riley',refreshSource:false},
    updatePrefs:vi.fn(),systems:[],source:'Test',refreshSource:vi.fn(),go,
    back:vi.fn(),forward:vi.fn(),canBack:false,canForward:false,close:vi.fn(),open:(panel,focus='') => go({panel,focus}),
    undo:vi.fn(),redo:vi.fn(),canUndo:false,canRedo:false,refresh:vi.fn(),busy:false,notify:vi.fn(),
    metric:'count',measure:() => ({value:null,label:'—'}),setMetric:vi.fn(),pinned:[],pin:vi.fn(),
    commit:async (_,changes) => {
      if (ack) await ack
      if (fail) throw new Error('Conflict')
      write(applyChanges(docs,changes,revision+1).docs)
      setRevision(revision+1)
    },
  }
  return <AtlasContext.Provider value={atlas}><InsightPanel/></AtlasContext.Provider>
}
beforeEach(async () => {
  await i18n.changeLanguage('en')
})
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})
const button = (name:RegExp) => screen.getByRole('button',{name})
const field = (name:RegExp) => screen.getByRole('textbox',{name})
const fill = (name:RegExp,value:string) => fireEvent.change(field(name),{target:{value}})

describe('Understanding',() => {
  it('never issues a worksheet against temporary empty inventory on a deep link',()=>{
    renderWithProviders(<Scene inventoryOpening start={{panel:'briefs',focus:'b'}}/>)
    expect(screen.getByText(i18n.t(strings.atlas.insight.checkingProviders))).toBeVisible()
    expect(screen.queryByRole('button',{name:/claim work/i})).toBeNull()
    expect(screen.queryByRole('button',{name:/edit brief/i})).toBeNull()
  })
  it('keeps unrelated work available while the repository is opening',async()=>{
    const user = userEvent.setup()
    renderWithProviders(<Scene inventoryOpening start={{panel:'capture'}}/>)
    fill(/original thought/i,'Can someone reconstruct our direction?')
    await user.click(button(/save thought/i))
    await user.click(button(/^investigate$/i))
    expect(button(/claim work/i)).toBeVisible()
  })
  it('keeps the original after a classification, records a decision and surfaces a challenge',async () => {
    const user = userEvent.setup()
    renderWithProviders(<Scene start={{panel:'capture'}}/>)
    const original = 'Maybe Lease Broker could serve two labs. Who needs a dedicated seat?'
    fill(/original thought/i,original)
    await user.click(button(/save thought/i))
    expect(screen.getByRole('article')).toHaveTextContent('Unfiled')
    await user.click(button(/add structure/i))
    await user.click(button(/suggest structure/i))
    await user.click(button(/Lease Broker.*Hand off seats/))
    expect(field(/open question/i)).toHaveValue('Who needs a dedicated seat?')
    fill(/^Hypothesis$/,'Pool seats across labs.')
    await user.click(button(/save structure/i))
    const paper = within(screen.getByRole('article'))
    expect(paper.getByRole('heading',{name:/pool seats/i})).toBeInTheDocument()
    expect(screen.getByRole('article')).toHaveTextContent(original)
    await user.click(button(/^Decide$/))
    fill(/What have you decided/,'Pool the lab seats.')
    fill(/Why this choice/,'Keep one reservation record.')
    await user.click(button(/Record decision/))
    expect(screen.getByRole('article')).toHaveTextContent('Decided')
    await user.click(button(/add evidence/i))
    await user.selectOptions(screen.getByRole('combobox',{name:/Effect/}),'Challenges')
    fill(/What did you observe/,'Dedicated seats are required for exams.')
    fill(/^Source$/,'Exam schedule')
    await user.click(button(/Save evidence/))
    expect(screen.getByRole('article')).toHaveTextContent('Revisit')
    await user.click(button(/What changed/))
    expect(screen.getByRole('heading',{name:/decisions to reconsider/i})).toBeInTheDocument()
    await user.click(button(/mark as read/i))
    expect(screen.getByRole('heading',{name:/decisions to reconsider/i})).toBeInTheDocument()
  })
  it('locks every capture input until the saved thought is acknowledged',async () => {
    let finish: () => void = () => undefined
    const ack = new Promise<void>(resolve => {finish=resolve})
    const user = userEvent.setup()
    renderWithProviders(<Scene start={{panel:'capture',target:'a'}} ack={ack}/>)
    const text = field(/original thought/i)
    const source = screen.getByRole('combobox',{name:/capture source/i})
    await user.selectOptions(source,'Agent')
    fill(/original thought/i,'Original thought')
    await user.click(button(/save thought/i))
    await user.type(text,' with a crucial follow-up')
    expect(text).toHaveValue('Original thought')
    for (const control of [text,source,field(/author or agent/i),field(/^Reference$/),
      screen.getByLabelText(i18n.t(strings.atlas.insight.textFile)),button(/Lease Broker/),button(/Dictate/),button(/Import text/),button(/Save thought/)]) {
      expect(control).toBeDisabled()
    }
    await act(async () => {finish(); await ack})
    expect(await screen.findByRole('article')).toHaveTextContent('Original thought')
  })
  it('leaves a failed capture editable and reports the failure',async () => {
    const user = userEvent.setup()
    renderWithProviders(<Scene start={{panel:'capture'}} fail/>)
    fill(/original thought/i,'A thought to preserve.')
    await user.click(button(/save thought/i))
    expect(await screen.findByRole('alert')).toHaveTextContent(/not saved/)
    expect(field(/original thought/i)).toHaveValue('A thought to preserve.')
    expect(field(/original thought/i)).toBeEnabled()
    expect(button(/save thought/i)).toBeEnabled()
  })
  it('starts dictation only after an explicit action and retains the transcript before saving',async () => {
    const abort = vi.fn()
    class Recognizer {
      onresult?: (event:unknown)=>void
      onend?: ()=>void
      start() {this.onresult?.({resultIndex:0,results:[[{transcript:'Private transcript.'}]]})}
      stop() {this.onend?.()}
      abort = abort
    }
    vi.stubGlobal('SpeechRecognition',Recognizer)
    const user = userEvent.setup()
    renderWithProviders(<Scene start={{panel:'capture'}}/>)
    await user.click(button(/dictate/i))
    expect(field(/original thought/i)).toHaveValue('')
    await user.click(button(/start dictation/i))
    expect(field(/original thought/i)).toHaveValue('Private transcript.')
    expect(button(/save thought/i)).toBeDisabled()
    await user.click(button(/^Stop$/))
    await user.click(button(/save thought/i))
    expect(screen.getByRole('article')).toHaveTextContent('Private transcript.')
  })
})

describe('Contributors',() => {
  it('moves a prerequisite through claim, worksheet, replay and review before unlocking the dependent app',async () => {
    const user = userEvent.setup()
    renderWithProviders(<Scene start={{panel:'briefs',focus:'b'}}/>)
    expect(button(/Turn Queue.*Blocked/)).toHaveTextContent('Blocked')
    await user.click(button(/^Claim work$/))
    await user.click(screen.getByRole('radio',{name:/agent/i}))
    fill(/contributor or agent/i,'Agent')
    await user.click(button(/confirm claim/i))
    await user.click(button(/export brief/i))
    const preview = field(/brief preview/i)
    expect(preview).toHaveTextContent(/executionAuthorized/)
    await user.click(within(screen.getByRole('article')).getByRole('button',{name:/^Back$/}))
    await user.click(button(/return evidence/i))
    fill(/what changed/i,'Seats are exclusive.')
    fill(/reviewer replay/i,'Play two requests.')
    for (const n of [1,2]) {
      await user.selectOptions(screen.getByRole('combobox',{name:'Result '+String(n)}),'Pass')
      fill(new RegExp('Evidence '+String(n)),'Exactly one session')
    }
    await user.click(button(/save for review/i))
    await user.click(button(/review evidence/i))
    await user.selectOptions(screen.getByRole('combobox',{name:/decision by/i}),'accept')
    fill(/review reason/i,'Confirmed independently.')
    await user.click(button(/record decision/i))
    await user.click(button(/next.*turn queue/i))
    expect(screen.getByRole('article')).toHaveTextContent('Ready to claim')
  })
})
