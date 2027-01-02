import { create, type MessageInitShape } from '@bufbuild/protobuf'
import { cleanup, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import {
  ApplicationAction, ProposalSchema, ReadContentResponseSchema,
} from '@vrooli/proto-types/tech-tree-designer/v1/review/review_pb'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { setLocale } from '../../i18n'
import { expectNoA11yViolations, renderWithProviders } from '../../test-utils'
import { AtlasContext } from '../context'
import type { Atlas } from '../model'
import { reviews } from './client'
import { ReviewPanel } from './index'

type Input = MessageInitShape<typeof ProposalSchema>

const scrollToNotice = vi.fn()
const refresh = vi.fn(() => Promise.resolve())
const base = {id:'handoff', revision:1, title:'Return control', worldId:'school',worldRevision:2, manifestDigest:'proof'}
const file = {path:'docs/control.md',kind:'document',owner:'Project',operation:'change'}
const person = {path:'atlas/decision/seat',kind:'decision',owner:'Atlas',operation:'add'}
const selection = {paths:[file.path],digest:'selected'}
const draft = (p:Input) => create(ProposalSchema,{headRevision:1,...p})

function open(input:Input,revision=2) {
  const world = {id:'school',name:'Campus',revision}
  const noop = () => Promise.resolve()
  const context:Atlas = {
    panel:'proposals',focus:'handoff@1',world,worlds:[world],docs:[],links:[],systems:[],tiles:[],
    target:'',system:'',view:'plan',busy:false,notify:vi.fn(),refresh,go:vi.fn(),open:vi.fn(),
    close:vi.fn(),back:vi.fn(),forward:vi.fn(),canBack:false,canForward:false,
    canUndo:false,canRedo:false,undo:noop,redo:noop,commit:noop,source:'',refreshSource:noop,
    metric:'links',setMetric:vi.fn(),measure:() => ({value:null,label:'Unknown'}),pinned:[],pin:vi.fn(),
    prefs:{compact:false,motion:false,largeLabels:false,showValues:true,tooltips:true,reviewer:'Ada',refreshSource:false},
    updatePrefs:vi.fn(),
  }
  vi.spyOn(reviews,'getProposal').mockResolvedValue(draft(input))
  vi.spyOn(reviews,'readContent').mockImplementation(req=>Promise.resolve(create(ReadContentResponseSchema,{
    text:req.base?'Earlier':req.path===person.path?'{"id":"seat"}':'Later',
  })))
  return renderWithProviders(<AtlasContext.Provider value={context}><ReviewPanel/></AtlasContext.Provider>)
}

beforeEach(async()=>{
  await setLocale('en')
  HTMLElement.prototype.scrollIntoView=scrollToNotice
})

afterEach(()=>{cleanup(); vi.restoreAllMocks(); refresh.mockClear();scrollToNotice.mockClear()})

describe('proposal review',()=>{
  it('pins exact file choices before asking to publish and shows denial without marking completion',async()=>{
    const user = userEvent.setup()
    const entries = [file,{...file,path:'docs/excluded.md'}]
    const review = vi.spyOn(reviews,'reviewSelection').mockResolvedValue(draft({
      summary:{...base,state:'reviewed'},entries,selection,
    }))
    const apply = vi.spyOn(reviews,'applySelection').mockRejectedValue(new Error('Owner sign-in required'))
    const {container}=open({summary:{...base,state:'draft'},entries})
    await user.click(await screen.findByRole('checkbox',{name:'Select docs/excluded.md'}))
    await expectNoA11yViolations(container)
    await user.click(screen.getByRole('button',{name:'Review selection'}))
    await user.click(await screen.findByRole('button',{name:'Prepare application'}))
    expect(review.mock.calls[0]?.[0]).toMatchObject({id:'handoff',revision:1,paths:[file.path],manifestDigest:'proof'})
    expect(apply).not.toHaveBeenCalled()
    expect(scrollToNotice).toHaveBeenCalledOnce()
    await user.click(screen.getByRole('button',{name:'Publish selected files'}))
    expect(await screen.findByRole('alert')).toHaveTextContent('Owner sign-in required')
    expect(scrollToNotice).toHaveBeenCalledTimes(2)
    expect(apply.mock.calls[0]?.[0]).toMatchObject({
      action:ApplicationAction.DISPATCH,revision:1,selectionDigest:'selected',grantRef:'owner@selected',
    })
    expect(refresh).not.toHaveBeenCalled()
  })

  it('lets a pending owner receipt be reconciled without another grant or write',async()=>{
    const user=userEvent.setup()
    const apply=vi.spyOn(reviews,'applySelection').mockResolvedValue(draft({summary:{...base,state:'applied'},entries:[file],selection}))
    open({summary:{...base,state:'recovering'},selection,entries:[file],receipts:[{path:file.path,state:'unknown',operationId:'original'}]})
    await user.click(await screen.findByRole('button',{name:'Reconcile receipts'}))
    await waitFor(()=>expect(apply).toHaveBeenCalledOnce())
    expect(apply.mock.calls[0]?.[0]).toMatchObject({action:ApplicationAction.RECONCILE,grantRef:'',selectionDigest:'selected'})
    expect(screen.queryByRole('button',{name:'Publish selected files'})).toBeNull()
  })

  it('prevents accepting stale authored changes',async()=>{
    const apply=vi.spyOn(reviews,'applySelection')
    open({summary:{...base,state:'reviewed'},selection:{...selection,paths:[person.path]},entries:[person]},3)
    expect(await screen.findByRole('button',{name:'Accept proposal'})).toBeDisabled()
    expect(apply).not.toHaveBeenCalled()
  })

  it('accepts the exact authored change and refreshes the plan once',async()=>{
    const user=userEvent.setup()
    const reviewed={selection:{...selection,paths:[person.path]},entries:[person]}
    const apply=vi.spyOn(reviews,'applySelection').mockResolvedValue(draft({...reviewed,summary:{...base,state:'applied'}}))
    open({...reviewed,summary:{...base,state:'reviewed'}})
    await user.click(await screen.findByRole('button',{name:'Accept proposal'}))
    await waitFor(()=>expect(refresh).toHaveBeenCalledOnce())
    expect(apply.mock.calls[0]?.[0]).toMatchObject({action:ApplicationAction.ACCEPT_MAPPING,revision:1,selectionDigest:'selected',grantRef:''})
  })
})
