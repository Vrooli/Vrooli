import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import TeamUsage from './TeamUsage'

const { getTeams, getAccounting } = vi.hoisted(() => ({ getTeams: vi.fn(), getAccounting: vi.fn() }))
vi.mock('@/lib/api', () => ({ api: { getTeams } }))
vi.mock('@/services/heartbeatService', () => ({ getTeamRunAccounting: getAccounting }))

it('explains incomplete coverage for the selected team without treating missing costs as zero', async () => {
  getTeams.mockResolvedValue([{ id: 'team-1', displayName: 'Example' }])
  getAccounting.mockResolvedValue({
    teamId: 'team-1', windowStart: '2026-12-14T00:00:00Z', windowEnd: '2026-12-15T00:00:00Z',
    knownRuns: 4, observedRuns: 2, unavailableRuns: 1, unqueriedRuns: 1,
    observedExecutions: 1, duplicateExecutions: 1, estimatedCostUSD: null,
    usage: { reportedCostRuns: 0, partial: true }, coverage: { partial: true },
    actualModels: {}, unknownModelExecutions: 1,
  })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={client}><TeamUsage scope="local" /></QueryClientProvider>)
  fireEvent.change(await screen.findByLabelText('Team'), { target: { value: 'team-1' } })
  await screen.findByText('What this estimate covers')
  fireEvent.click(screen.getByText('What this estimate covers'))
  expect(screen.getByText('Runs unavailable').nextElementSibling).toHaveTextContent('1')
  expect(screen.getByText('Runs not checked').nextElementSibling).toHaveTextContent('1')
  expect(screen.getByText('Runs reporting a cost estimate').nextElementSibling).toHaveTextContent('0')
  expect(screen.getByText(/Token totals and actual charges cannot be verified/)).toBeVisible()
  expect(getAccounting).toHaveBeenCalledWith('team-1')
})
