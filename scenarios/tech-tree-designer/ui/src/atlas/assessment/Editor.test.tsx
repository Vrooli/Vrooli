import {beforeEach,afterEach,describe,it,expect,vi} from 'vitest'
import {cleanup,screen,fireEvent,within} from '@testing-library/react'
import {renderWithProviders} from '../../test-utils'
import {strings} from '../../consts/strings'
import {i18n,setLocale} from '../../i18n'
import {CheckEditor} from './Editor'
import {Modal} from '../shared'
import {SaveStatus} from '../context'

vi.mock('../context',async original=>({
  ...await original<typeof import('../context')>(),
  useAtlas:()=>({busy:false,commit:vi.fn()})
}))

const readers=[
  {id:'desk',owner:'Desk',operation:'share',revision:'31',joint:false},
  {id:'together',owner:'Lab',operation:'claim',revision:'9',joint:true}
]
const value={id:'take',producer:'Queue',subject:'v5',operation:'attach',environment:'Lab',
  coverage:'complete',readers,observations:[]}

beforeEach(async()=>{await setLocale('en')})
afterEach(cleanup)

describe('Evidence and draft recovery',()=>{
  it('preserves the observation and flags it when the other participant changes',()=>{
    renderWithProviders(<CheckEditor id="take" value={value} done={vi.fn()}/>)
    fireEvent.click(screen.getAllByRole('button',{name:'Record observation'})[0]!)
    fireEvent.change(screen.getByLabelText(i18n.t(strings.atlas.assessment.evidenceReference)),{target:{value:'Separate reader check'}})
    expect(screen.queryByText(/excluded from this check/i)).toBeNull()
    const joint=screen.getAllByRole('textbox',{name:'Owner'})[1]!
    fireEvent.change(joint,{target:{value:'Different team'}})
    expect(screen.getByText(/excluded from this check/i)).toBeVisible()
    expect(screen.getByDisplayValue(/^Separate reader check$/)).toBeVisible()
    fireEvent.change(joint,{target:{value:'Lab'}})
    expect(screen.queryByText(/excluded from this check/i)).toBeNull()
  })
  it('keeps an unreadable check out of the editor',()=>{
    renderWithProviders(<CheckEditor id="take" value={{readers:[{id:'no-fields'}],observations:[]}} done={vi.fn()}/>)
    expect(screen.getByRole('alert')).toHaveTextContent('could not be read')
    expect(screen.queryByRole('button',{name:/Save/})).toBeNull()
  })
  it('offers a copy before clearing a failed mutation inside the dialog',()=>{
    const keepDraft=vi.fn(),reload=vi.fn()
    renderWithProviders(<SaveStatus.Provider value={{message:'',conflict:'A different revision is current',keepDraft,reload}}>
      <Modal title="Test" onClose={vi.fn()}><input defaultValue="An unsaved note"/></Modal>
    </SaveStatus.Provider>)
    const dialog=within(screen.getByRole('dialog'))
    expect(dialog.getByRole('alert')).toHaveTextContent('A different revision')
    fireEvent.click(dialog.getByRole('button',{name:'Download unsaved edits'}))
    expect(keepDraft).toHaveBeenCalledOnce()
    expect(reload).not.toHaveBeenCalled()
    expect(dialog.getByDisplayValue(/^An unsaved note$/)).toBeVisible()
  })
})
