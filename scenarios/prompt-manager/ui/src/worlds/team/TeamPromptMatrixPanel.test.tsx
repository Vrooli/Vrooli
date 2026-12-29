import { describe, expect, it, vi } from 'vitest'
import { fireEvent, renderWithProviders, screen, waitFor } from '@/test-utils/renderWithProviders'
import { TeamPromptMatrixPanel } from './TeamPromptMatrixPanel'
import { getTeamPromptMatrix } from '@/services/agentService'

vi.mock('@/services/agentService', () => ({
  getTeamPromptMatrix: vi.fn(),
}))

describe('TeamPromptMatrixPanel', () => {
  it('renders members, expands section content and surfaces member errors', async () => {
    vi.mocked(getTeamPromptMatrix).mockResolvedValue({
      teamId: 'team-1',
      entries: [
        {
          agentId: 'ada',
          displayName: 'Ada',
          sections: [
            { kind: 'agent-file', label: 'AGENT.md', sourcePath: 'AGENTS.md', content: '# Ada\nCoordinator instructions' },
            { kind: 'team-policy', label: 'Team policy', sourcePath: '', content: 'Shared rules' },
          ],
        },
        { agentId: 'broken', displayName: 'Broken', sections: [], error: 'Missing agent file' },
      ],
    })
    renderWithProviders(<TeamPromptMatrixPanel teamId="team-1" />)

    expect(await screen.findByText('Ada')).toBeInTheDocument()
    expect(screen.getByText('Broken')).toBeInTheDocument()
    expect(screen.getByText('Missing agent file')).toBeInTheDocument()
    await waitFor(() => expect(screen.getByText(/total characters/)).toBeInTheDocument())
    const cells = screen.getAllByTitle(/1 section, .* chars/)
    if (cells[0]) fireEvent.click(cells[0])
    expect(await screen.findByText(/Coordinator instructions/)).toBeInTheDocument()
    if (cells[1]) fireEvent.click(cells[1])
    expect(await screen.findByText('Shared rules')).toBeInTheDocument()
  })
})
