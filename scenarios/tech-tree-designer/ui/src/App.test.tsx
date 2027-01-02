import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithProviders, expectNoA11yViolations } from './test-utils'
import { selectors } from './consts/selectors'
import { setLocale } from './i18n'
import App from './App'
import * as api from './atlas/client'

const world={id:'learning',name:'Learning systems',revision:3}
vi.mock('./atlas/client',()=>({
  inventory:vi.fn(), worldsList:vi.fn(), loadWorld:vi.fn(), commitChanges:vi.fn()
}))
beforeEach(async()=>{
  await setLocale('en')
  vi.mocked(api.worldsList).mockResolvedValue([world])
  vi.mocked(api.loadWorld).mockResolvedValue({world,docs:[]})
  vi.mocked(api.inventory).mockResolvedValue({systems:[],source:'Partial'})
  vi.stubGlobal('ResizeObserver',class {observe(){} disconnect(){} unobserve(){}})
  HTMLElement.prototype.scrollIntoView=vi.fn()
  history.replaceState(null,'','/')
})
afterEach(()=>{cleanup();vi.clearAllMocks();vi.unstubAllGlobals()})

describe('Atlas scenario entry',()=>{
  it('opens the map with three primary perspectives and an accessible shell',async()=>{
    const {container}=renderWithProviders(<App/>,{withoutRouter:true})
    expect(await screen.findByTestId(selectors.app.title)).toHaveTextContent('Atlas')
    expect(screen.getByTestId(selectors.pages.ontology)).toBeVisible()
    expect(screen.getByRole('navigation').querySelectorAll('button')).toHaveLength(3)
    await expectNoA11yViolations(container)
  })
  it('recovers a failed read without presenting an empty plan as evidence',async()=>{
    vi.mocked(api.loadWorld).mockRejectedValueOnce(new Error('Interrupted read'))
    renderWithProviders(<App/>,{withoutRouter:true})
    expect(await screen.findByText(/interrupted read/i)).toBeVisible()
    expect(screen.queryByTestId(selectors.pages.ontology)).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button',{name:/try again/i}))
    expect(await screen.findByTestId(selectors.pages.ontology)).toBeVisible()
  })
  it('retains all language, direction and appearance choices at /settings',async()=>{
    history.replaceState(null,'','/settings')
    renderWithProviders(<App/>,{withoutRouter:true})
    const user=userEvent.setup()
    await screen.findByTestId(selectors.pages.settings)
    expect(document.documentElement.lang).toBe('en')
    await user.click(screen.getByTestId(selectors.locale.toggle({code:'ja'})))
    await waitFor(()=>expect(document.documentElement.lang).toBe('ja'))
    await user.click(screen.getByTestId(selectors.locale.toggle({code:'ar'})))
    expect(document.documentElement.dir).toBe('rtl')
    await user.click(screen.getByTestId(selectors.settingsPage.themeOption({choice:'light'})))
    expect(document.body.dataset.theme).toBe('light')
  })
})
