import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import { strings } from '../../consts/strings'
import { i18n } from '../../i18n'
import { renderWithProviders } from '../../test-utils'
import { AtlasContext } from '../context'
import type { Atlas, Tile } from '../model'
import { Tools } from './Controls'
import { ArchivePanel, Editor } from './Editor'
import { Grow } from './Grow'
import { changeTile } from './hierarchy'

const labs:Tile = {id:'labs',name:'Remote labs',kind:'domain',parent:'school'}
const seat:Tile = {id:'seat-handoff',name:'Seat handoff',kind:'capability',parent:'labs'}
const app:Tile = {id:'desk',name:'Instructor Desk',kind:'app',parent:'seat-handoff'}
const bench:Tile = {id:'bench',name:'Bench booking',kind:'capability',parent:'labs'}
const tiles:Tile[] = [
  {id:'school',name:'Education',kind:'sector',parent:''},
  labs,seat,bench,app,
]

function context(panel:string, values:Partial<Atlas>={}): Atlas {
  const none = vi.fn()
  const current: Atlas = {
    panel, target:seat.id, view:'plan', system:'', focus:'', metric:'count', pinned:[],
    world:{id:'labs',name:'Remote labs',revision:2}, worlds:[], docs:tiles.map(changeTile), tiles, links:[], systems:[],
    prefs:{motion:false,compact:false,largeLabels:false,showValues:true,tooltips:true,reviewer:'',refreshSource:false},
    updatePrefs:none, source:'', refreshSource:none, go:vi.fn(), back:none, forward:none, open:none,
    close:none, canBack:false, canForward:false, canUndo:false, canRedo:false, undo:none, redo:none,
    busy:false, refresh:none, notify:none, setMetric:none, pin:none,
    commit:vi.fn<Atlas['commit']>().mockResolvedValue(undefined),
    measure:()=>({value:null,label:'—'}),
  }
  return {...current,...values}
}

function display(atlas:Atlas,children:ReactNode) {
  return renderWithProviders(<AtlasContext.Provider value={atlas}>{children}</AtlasContext.Provider>)
}

const button = (name:string)=>screen.getByRole('button',{name})

// jsdom exposes <dialog> without a top layer or scrolling.
const dialogs = HTMLDialogElement.prototype
const saved = ([[dialogs,'showModal'],[dialogs,'close'],[HTMLElement.prototype,'scrollIntoView']] as const).map(
  ([owner,property])=>({owner,property,descriptor:Object.getOwnPropertyDescriptor(owner,property)}),
)
beforeAll(()=>{
  dialogs.showModal = function () { this.open=true }
  dialogs.close = function () { this.open=false }
  HTMLElement.prototype.scrollIntoView = vi.fn()
})
beforeEach(async()=>{await i18n.changeLanguage('en')})
afterEach(cleanup)
afterAll(()=>{
  for (const {owner,property,descriptor} of saved) {
    if (descriptor) Object.defineProperty(owner,property,descriptor)
    else Reflect.deleteProperty(owner,property)
  }
})

describe('branch tools',()=>{
  it.each([
    ['Market budgets','value',''],['Design proposals','proposals',''],['Contributors','briefs',''],
    ['Generate branch','grow',seat.id],['Simulate','simulate',seat.id],
  ])('keeps the selection without mistaking its ID for a separate resource in %s',(name,panel,focus)=>{
    const atlas=context('plan-tools')
    display(atlas,<Tools tile={seat}/>)
    fireEvent.click(button(name))
    expect(atlas.go).toHaveBeenCalledWith({target:seat.id,system:'',panel,focus},true)
    expect(atlas.close).not.toHaveBeenCalled()
  })
  it('keeps malformed or stale placement requests from discarding the original ancestry',()=>{
    const atlas=context('arrange',{focus:'{missing'})
    display(atlas,<Editor/>)
    expect(screen.getByText(labs.name,{selector:'.plan-destination span'})).toBeVisible()
    expect(atlas.commit).not.toHaveBeenCalled()
  })
  it('leaves the editor open on duplicate names and persists placement and details together',async()=>{
    const atlas=context('edit')
    display(atlas,<Editor/>)
    const field = screen.getByLabelText(i18n.t(strings.atlas.plan.name))
    fireEvent.change(field,{target:{value:' Bench  booking '}})
    fireEvent.click(button('Save changes'))
    expect(screen.getByRole('alert')).toHaveTextContent('already in use')
    expect(atlas.commit).not.toHaveBeenCalled()
    fireEvent.change(field,{target:{value:'  Session transfer '}})
    fireEvent.click(button('Move down'))
    fireEvent.click(button('Save changes'))
    await waitFor(()=>expect(atlas.go).toHaveBeenCalledWith({view:'plan',target:seat.id,system:''},true))
    expect(atlas.commit).toHaveBeenCalledWith('Moved Session transfer',[
      changeTile({...seat,name:'Session transfer',order:1}),
    ])
  })
  it('renames an archived branch when its name was reused',async()=>{
    const archived = {...seat,id:'prior',archived:true}
    const atlas=context('plan-archive',{tiles:[...tiles,archived]})
    display(atlas,<ArchivePanel/>)
    fireEvent.click(screen.getByRole('button',{name:new RegExp(archived.name)}))
    expect(screen.getByRole('alert')).toHaveTextContent('already in use')
    expect(atlas.commit).not.toHaveBeenCalled()
    fireEvent.change(screen.getByLabelText(i18n.t(strings.atlas.plan.name)),{target:{value:'Lab access'}})
    fireEvent.click(button('Restore'))
    await waitFor(()=>expect(atlas.commit).toHaveBeenCalledWith('Restored Lab access',[
      changeTile({...archived,name:'Lab access',archived:false}),
    ]))
  })
})

describe('generation preview',()=>{
  it('accepts only selected rows after editing their diff',async()=>{
    const atlas=context('grow')
    display(atlas,<Grow/>)
    fireEvent.click(button('Show diff'))
    const omitted = 'Standby queue'
    const timer = 'Lease timer'
    fireEvent.click(screen.getByLabelText(omitted))
    fireEvent.change(screen.getByRole('textbox',{name:new RegExp(timer+'$') }),{target:{value:'Release idle sessions.'}})
    expect(atlas.commit).not.toHaveBeenCalled()
    fireEvent.click(button('Accept 1'))
    await waitFor(()=>expect(atlas.commit).toHaveBeenCalledWith('Accepted 1 proposed change',[
      expect.objectContaining({kind:'tile',data:expect.objectContaining({
        kind:'app',parent:seat.id,name:'Lease timer',description:'Release idle sessions.',generatedBy:'Human edit',
      })}),
    ]))
  })
  it('blocks acceptance after an intervening revision until the preview is rebuilt',()=>{
    const atlas=context('grow')
    const screen=display(atlas,<Grow/>)
    expect(button('Accept 2')).toBeEnabled()
    const updated={...atlas,world:{...atlas.world,revision:3}}
    screen.rerender(<AtlasContext.Provider value={updated}><Grow/></AtlasContext.Provider>)
    expect(button('Accept 2')).toBeDisabled()
    expect(atlas.commit).not.toHaveBeenCalled()
  })
})
