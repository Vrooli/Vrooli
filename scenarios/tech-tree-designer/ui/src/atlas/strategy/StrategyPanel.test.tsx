import {renderWithProviders} from '../../test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import learning from '../../../../api/internal/atlas/learning.json'
import portfolio from '../../../../api/internal/atlas/portfolio.json'
import { strings } from "../../consts/strings"
import { i18n } from '../../i18n'
import { AtlasContext } from '../context'
import { InsightPanel } from '../insight'
import { project } from '../projection'
import type { Atlas, Document } from '../model'
import { StrategyPanel } from './index'
import { defaults, portfolio as buildPortfolio } from './model'
import { saveSnapshot } from './snapshot'
import { solve } from './solver'

const docs: Document[] = [...learning.map(data => ({ kind: 'tile', id: data.id, data })), ...portfolio]
function workspace(panel: string, focus = '', records = docs) {
  const world = { id: 'learning', name: 'Learning systems', revision: 5 }
  const commit = vi.fn<Atlas['commit']>().mockResolvedValue(undefined)
  const atlas: Atlas = {
    ...project(records), world, worlds: [world], docs: records, panel, focus, view: 'plan', target: '', system: '',
    prefs: { motion: false, compact: false, largeLabels: false, showValues: true, tooltips: true, reviewer: '', refreshSource: false },
    updatePrefs: vi.fn(), systems: [], source: 'Test', refreshSource: vi.fn(), go: vi.fn(), open: vi.fn(),
    back: vi.fn(), forward: vi.fn(), canBack: false, canForward: false, close: vi.fn(), commit,
    undo: vi.fn(), redo: vi.fn(), canUndo: false, canRedo: false, refresh: vi.fn(), busy: false, notify: vi.fn(),
    metric: 'tam', measure: () => ({ value: null, label: '—' }), setMetric: vi.fn(), pinned: [], pin: vi.fn(),
  }
  renderWithProviders(<AtlasContext.Provider value={atlas}><StrategyPanel /><InsightPanel /></AtlasContext.Provider>)
  return { commit, atlas, user: userEvent.setup() }
}

beforeEach(async () => {
  await i18n.changeLanguage('en')
})
afterEach(() => {
  cleanup()
})
const button = (name: RegExp) => screen.getByRole('button', { name })

describe('Strategy workflow', () => {
  it('hides false totals and allows recalculation of a valid inherited path without assigning it', async () => {
    const world = { id: 'learning', name: 'Learning systems', revision: 3 }
    const { items } = buildPortfolio(project(docs).tiles, docs)
    const { best } = solve(items)
    if (!best) throw new Error('Expected the example comparison')
    const initial = saveSnapshot('plan', world, items, defaults, best, [])
    const invalid = { ...initial, score: 99999999999, settings: { ...defaults, budget: 0 }, series: [0] }
    const inherited = { ...initial, world: 'original', id: 'source' }
    const { user, commit } = workspace('routes', '', [...docs, ...[invalid, inherited].map(data =>
      ({ kind: 'comparison', id: data.id, data }))])
    await user.click(button(/saved paths/i))
    const history = within(screen.getByRole('dialog'))
    expect(history.getByRole('alert')).toHaveTextContent(/could not be verified/i)
    expect(history.getByText(/another world/i)).toBeVisible()
    expect(history.queryByText(/999,999,999/)).toBeNull()
    expect(history.queryByText(/current inputs/i)).toBeNull()
    expect(history.queryByRole('button', { name: /prepare brief/i })).toBeNull()
    await user.click(history.getByRole('button', { name: /recalculate/i }))
    expect(commit).not.toHaveBeenCalled()
  })

  it('rejects a direct Contributors link to an impossible comparison even with unchanged offers', () => {
    const world = { id: 'learning', name: 'Learning systems', revision: 3 }
    const { items } = buildPortfolio(project(docs).tiles, docs)
    const { best } = solve(items)
    if (!best) throw new Error('Expected the example comparison')
    const initial = saveSnapshot('plan', world, items, defaults, best, [])
    const data = { ...initial, score: 99999999999, settings: { ...defaults, budget: 0 }, series: [0] }
    const { commit } = workspace('briefs', 'plan', [...docs, { kind: 'comparison', id: 'plan', data }])
    expect(screen.getByRole('alert')).toHaveTextContent(/comparison could not be verified/i)
    expect(screen.queryByRole('button', { name: /claim work/i })).toBeNull()
    expect(button(/compare paths/i)).toBeVisible()
    expect(commit).not.toHaveBeenCalled()
  })

  it('previews share changes and writes only the release, retaining prerequisites', async () => {
    const { commit, user } = workspace('value', 'turn-queue')
    const share = screen.getByRole('spinbutton', { name: /share of reach/i })
    fireEvent.change(share, { target: { value: '25' } })
    expect(screen.getByText('$167,580')).toBeVisible()
    await user.click(button(/save assumptions/i))
    expect(commit).toHaveBeenCalledOnce()
    const changes = commit.mock.calls[0]?.[1]
    expect(changes).toHaveLength(1)
    expect(changes?.[0]).toMatchObject({ kind: 'release', id: 'turn-queue',
      data: { win: 25, deps: ['lease-broker'], providers: ['web-console', 'agent-manager'], pool: 'market-seat-access' } })
  })

  it('keeps entered values on conflict and distinguishes zero from unknown when editing a budget', async () => {
    const { commit, user } = workspace('value', 'turn-queue')
    await user.click(button(/edit shared budget/i))
    const receipts = screen.getByRole('spinbutton', { name: /receipts/i })
    await user.clear(receipts)
    commit.mockRejectedValueOnce(new Error('Conflict'))
    await user.click(button(/update shared budget/i))
    expect(screen.getByRole('alert')).toBeVisible()
    expect(commit.mock.calls[0]?.[1][0]?.data).toMatchObject({ paid: null })
    await user.type(receipts, '0')
    await user.click(button(/update shared budget/i))
    expect(commit.mock.calls[1]?.[1][0]?.data).toMatchObject({ paid: 0 })
  })

  it('keeps costs unknown until a reviewer supplies a value, including zero', async () => {
    const records = docs.map(d => d.kind === 'release' && d.id === 'turn-queue' && d.data && typeof d.data === 'object' ?
      { ...d, data: { ...d.data, cost: 0, costUnknown: true } } : d)
    const { commit, user } = workspace('routes', '', records)
    expect(screen.getByRole('alert')).toHaveTextContent(/enter a build cost/i)
    expect(screen.queryByRole('button', { name: /assign this path/i })).toBeNull()
    await user.click(button(/build cost .*turn queue/i))
    const input = screen.getByRole('spinbutton', { name: /build cost/i })
    expect(input).toHaveValue(null)
    await user.click(button(/save assumptions/i))
    expect(commit).not.toHaveBeenCalled()
    await user.type(input, '0')
    await user.click(button(/save assumptions/i))
    expect(commit.mock.calls[0]?.[1][0]).toMatchObject({ kind: 'release', data: { cost: 0, costUnknown: false } })
  })

  it('saves the open receipt question and the exact path together, without replacing current preferences', async () => {
    const { user, atlas, commit } = workspace('routes')
    await user.click(button(/missing receipts/i))
    await user.click(button(/save comparison .*investigate/i))
    const changes = commit.mock.calls[0]?.[1]
    expect(changes).toHaveLength(3)
    const [comparison, thought, belief] = changes ?? []
    expect(comparison).toMatchObject({ kind: 'comparison', data: { score: 30544789, settings: { ignore: false } } })
    expect(thought).toMatchObject({ kind: 'thought', data: {
      comparisonId: comparison?.id, reference: expect.stringContaining(comparison?.id ?? ''), body: expect.stringContaining('$85,435.85'),
    } })
    expect(belief).toMatchObject({ kind: 'belief', id: thought?.id,
      data: { targets: ['reference-checks'], structure: { unknown: expect.stringContaining('Calibration') } } })
    await waitFor(() => expect(atlas.open).toHaveBeenCalledWith('knowledge', thought?.id))
  })

  it('takes the current horizon into a substitute test and keeps both unsaved drafts intact', async () => {
    const { user, commit } = workspace('routes')
    await user.selectOptions(screen.getByRole('combobox', { name: /horizon/i }), '26')
    await user.click(button(/shortlist ·/i))
    await user.click(button(/lease broker/i))
    const share = screen.getByRole('spinbutton', { name: /share of reach/i })
    fireEvent.change(share, { target: { value: '24' } })
    await user.click(button(/compare substitutes/i))
    const test = screen.getByRole('textbox', { name: /test conditions/i })
    fireEvent.change(test, { target: { value: 'Two learners' } })
    await user.click(button(/^test zero sales$/i))
    expect(screen.getByText(/lease broker · 26 weeks/i)).toBeVisible()
    await user.click(button(/back to substitutes/i))
    expect(test).toHaveValue('Two learners')
    expect(share).toHaveValue(24)
    expect(commit).not.toHaveBeenCalled()
  })

  it('surfaces a blocked path and opens a brief bound to the adjusted saved comparison', async () => {
    const { user, atlas, commit } = workspace('routes', 'instructor-desk')
    const budget = screen.getByRole('spinbutton', { name: i18n.t(strings.atlas.strategy.budgetInDollars) })
    fireEvent.change(budget, { target: { value: '44999' } })
    expect(screen.getByText(/\$1 over budget/)).toBeVisible()
    expect(screen.queryByRole('button', { name: i18n.t(strings.atlas.strategy.assignThisPath) })).not.toBeInTheDocument()
    await user.click(button(/clear requirements/i))
    fireEvent.change(budget, { target: { value: '63000' } })
    await user.click(button(/missing receipts/i))
    expect(screen.getByText('$85,435.85')).toBeVisible()
    await user.click(button(/exclude missing sales/i))
    await user.click(button(/assign this path/i))
    const change = commit.mock.calls[0]?.[1][0]
    expect(change).toMatchObject({ kind: 'comparison', data: { schema: 'atlas.path/1', score: 23713419,
      revision: 5, settings: { ignore: true }, path: expect.arrayContaining(['turn-queue']) } })
    await waitFor(() => expect(atlas.open).toHaveBeenCalledWith('briefs', change?.id))
  })

  it('rejects a bypass in the local pair and keeps the recorded receipt separate', async () => {
    const { user, commit } = workspace('proof', 'turn-queue')
    await user.click(button(/try a counterexample/i))
    await user.click(screen.getByRole('checkbox', { name: /require evidence/i }))
    expect(screen.getByText(/^Counterexample$/)).toBeVisible()
    await user.click(screen.getByRole('checkbox', { name: /change the draft/i }))
    expect(screen.getByText(/stale · run/i)).toBeVisible()
    await user.click(button(/^receipt$/i))
    expect(within(screen.getByRole('dialog')).getByText(/33 declarations/)).toBeVisible()
    expect(commit).not.toHaveBeenCalled()
  })
})
