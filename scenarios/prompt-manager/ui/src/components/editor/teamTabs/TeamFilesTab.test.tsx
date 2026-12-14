import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@/test-utils/renderWithProviders'
import { TeamFilesTab } from './TeamFilesTab'
import * as teamService from '@/services/teamService'

vi.mock('@/services/teamService', async () => {
  const actual = await vi.importActual<typeof import('@/services/teamService')>('@/services/teamService')
  return {
    ...actual,
    listTeamSharedFiles: vi.fn(),
    getTeamSharedFileContent: vi.fn(),
    setTeamSharedFileContent: vi.fn(),
    createTeamSharedFile: vi.fn(),
    listEffortWorkspaces: vi.fn(),
    getEffortWorkspaceContent: vi.fn(),
  }
})

const toastMock = vi.hoisted(() => vi.fn())
const media = vi.hoisted(() => ({ isMobile: false }))

vi.mock('@/lib/notifications', () => ({
  useNotifications: () => toastMock,
}))

vi.mock('@vrooli/react-component-library/useMediaQuery/1', () => ({
  useMediaQuery: () => media.isMobile,
  useBreakpoint: () => true,
}))

vi.mock('../SkillContentEditor', () => ({
  SkillContentEditor: ({ value }: { value: string }) => (
    <textarea aria-label="team-file-content" value={value} readOnly />
  ),
}))

const listTeamSharedFiles = vi.mocked(teamService.listTeamSharedFiles)
const getTeamSharedFileContent = vi.mocked(teamService.getTeamSharedFileContent)
const listEffortWorkspaces = vi.mocked(teamService.listEffortWorkspaces)
const getEffortWorkspaceContent = vi.mocked(teamService.getEffortWorkspaceContent)

beforeEach(() => {
  vi.clearAllMocks()
  media.isMobile = false
})

describe('TeamFilesTab isolation (R27)', () => {
  it('persists its measured width and restores it after snap-close', async () => {
    localStorage.removeItem('pm.teamFilesSidebarWidth')
    listTeamSharedFiles.mockResolvedValue([])

    render(<TeamFilesTab teamId="team-a" />)
    const split = screen.getByRole('separator')
    expect(split).toHaveAttribute('aria-orientation', 'vertical')
    const sidebar = () => document.querySelector<HTMLElement>('[style*="--files-sidebar-width"]')
    const initialWidth = Number(localStorage.getItem('pm.teamFilesSidebarWidth'))

    expect(initialWidth).toBeGreaterThanOrEqual(180)
    expect(sidebar()).toHaveStyle({ '--files-sidebar-width': `${initialWidth}px` })
    Object.defineProperty(sidebar()?.parentElement, 'clientWidth', { configurable: true, value: 800 })

    fireEvent.mouseDown(split, { clientX: 0 })
    fireEvent.mouseMove(window, { clientX: 50 })
    fireEvent.mouseUp(window)
    const resizedWidth = initialWidth + 50
    await waitFor(() => expect(localStorage.getItem('pm.teamFilesSidebarWidth')).toBe(String(resizedWidth)))
    expect(sidebar()).toHaveStyle({ '--files-sidebar-width': `${resizedWidth}px` })

    fireEvent.mouseDown(split, { clientX: 0 })
    fireEvent.mouseMove(window, { clientX: -(resizedWidth - 80) })
    fireEvent.mouseUp(window)
    await waitFor(() => expect(localStorage.getItem('pm.teamFilesSidebarWidth')).toBe('0'))
    fireEvent.click(screen.getByTitle('Expand file list'))
    await waitFor(() => expect(localStorage.getItem('pm.teamFilesSidebarWidth')).toBe(String(resizedWidth)))
    expect(sidebar()).toHaveStyle({ '--files-sidebar-width': `${resizedWidth}px` })
  })

  it('creates a team file through the released responsive dialog', async () => {
    listTeamSharedFiles.mockResolvedValue([])
    getTeamSharedFileContent.mockResolvedValue('')
    vi.mocked(teamService.createTeamSharedFile).mockResolvedValue(undefined)

    render(<TeamFilesTab teamId="team-a" />)
    fireEvent.click(await screen.findByTitle('Add file'))
    expect(screen.getByRole('dialog', { name: 'Create New File' })).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('File path'), { target: { value: 'team-notes.md' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create' }))

    await waitFor(() => expect(teamService.createTeamSharedFile).toHaveBeenCalledWith('team-a', { path: 'team-notes.md', content: '' }))
  })

  it('never shows another team\u2019s shared files after navigation', async () => {
    listTeamSharedFiles.mockImplementation((teamId: string) =>
      Promise.resolve(
        teamId === 'team-a'
          ? [{ path: 'a-shared.md', isDir: false, size: 1 }]
          : [{ path: 'b-shared.md', isDir: false, size: 2 }]
      )
    )
    getTeamSharedFileContent.mockImplementation((_teamId: string, path: string) =>
      Promise.resolve(path === 'a-shared.md' ? 'team-a-content' : 'team-b-content')
    )

    const view = render(<TeamFilesTab teamId="team-a" />)
    expect(await screen.findByText('a-shared.md')).toBeInTheDocument()

    view.rerender(<TeamFilesTab teamId="team-b" />)

    expect(await screen.findByText('b-shared.md')).toBeInTheDocument()
    expect(screen.queryByText('a-shared.md')).not.toBeInTheDocument()
    expect(listTeamSharedFiles).toHaveBeenLastCalledWith('team-b')
    await waitFor(() =>
      expect(screen.getByLabelText('team-file-content')).toHaveValue('team-b-content')
    )
  })

  it('shows eligible effort files in the same sidebar as team files', async () => {
    listEffortWorkspaces.mockResolvedValue({
      teamId: 'team-a',
      workspaces: [{ effortRef: 'effort:one', slug: 'one', stage: 'intake', files: [{ path: 'README.md', isDir: false, size: 4 }] }],
      unavailable: [],
    })
    getEffortWorkspaceContent.mockResolvedValue({ effortRef: 'effort:one', path: 'README.md', content: 'workspace-read' })

    render(<TeamFilesTab teamId="team-a" showEffortWorkspaces />)

    expect(await screen.findByText('one')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Open linked file README.md' }))
    expect(await screen.findByText('workspace-read')).toBeInTheDocument()
    expect(getEffortWorkspaceContent).toHaveBeenCalledWith('effort:one', 'README.md')
  })

  it('does not load effort files for ineligible teams', async () => {
    render(<TeamFilesTab teamId="standing-team" />)

    await waitFor(() => expect(listEffortWorkspaces).not.toHaveBeenCalled())
    expect(screen.queryByText('Effort workspaces')).not.toBeInTheDocument()
  })

  it('renders linked Markdown with an explicit read-only artifact header', async () => {
    listEffortWorkspaces.mockResolvedValue({
      teamId: 'team-a',
      workspaces: [{ effortRef: 'effort:one', slug: 'one', stage: 'review', files: [{ path: 'README.md', isDir: false, size: 12 }] }],
      unavailable: [],
    })
    getEffortWorkspaceContent.mockResolvedValue({ effortRef: 'effort:one', path: 'README.md', content: '# Campaign brief' })

    render(<TeamFilesTab teamId="team-a" showEffortWorkspaces />)

    fireEvent.click(await screen.findByRole('button', { name: 'Open linked file README.md' }))
    expect(await screen.findByTestId('team-file-artifact-preview')).toBeInTheDocument()
    expect(screen.getByText(/Markdown/)).toBeInTheDocument()
    expect(screen.getByText('Read only')).toBeInTheDocument()
    expect(screen.getByText('Campaign brief')).toBeInTheDocument()
  })

  it('labels binary linked artifacts honestly when bytes are unavailable', async () => {
    listEffortWorkspaces.mockResolvedValue({
      teamId: 'team-a',
      workspaces: [{ effortRef: 'effort:one', slug: 'one', stage: 'review', files: [{ path: 'reference.png', isDir: false, size: 2048 }] }],
      unavailable: [],
    })
    getEffortWorkspaceContent.mockResolvedValue({ effortRef: 'effort:one', path: 'reference.png', content: '' })

    render(<TeamFilesTab teamId="team-a" showEffortWorkspaces />)

    fireEvent.click(await screen.findByRole('button', { name: 'Open linked file reference.png' }))
    expect(await screen.findByText('Preview unavailable from this transport')).toBeInTheDocument()
    expect(screen.getAllByText(/Image/).length).toBeGreaterThanOrEqual(2)
  })

  it('renders HTML in an isolated preview and keeps a source escape hatch', async () => {
    media.isMobile = true
    listTeamSharedFiles.mockResolvedValue([])
    listEffortWorkspaces.mockResolvedValue({
      teamId: 'team-a',
      workspaces: [{ effortRef: 'effort:one', slug: 'one', stage: 'review', files: [{ path: 'brief.html', isDir: false, size: 42 }] }],
      unavailable: [],
    })
    getEffortWorkspaceContent.mockResolvedValue({ effortRef: 'effort:one', path: 'brief.html', content: '<!doctype html><html><body><script>window.parent.postMessage("unsafe", "*")</script><h1>Brief</h1></body></html>' })

    render(<TeamFilesTab teamId="team-a" showEffortWorkspaces />)

    fireEvent.click(await screen.findByRole('button', { name: 'Open linked file brief.html' }))
    expect(screen.getByRole('button', { name: 'Open linked file brief.html' })).toHaveClass('min-h-11')
    const preview = await screen.findByTitle('brief.html rendered preview')
    expect(preview).toHaveAttribute('sandbox', '')
    expect(document.querySelector('[style*="--files-sidebar-width"]')).toBeNull()
    const collectionPage = screen.getByTestId('team-file-artifact-preview').closest('[data-rcl-collection-page]')
    expect(collectionPage).toHaveAttribute('data-mobile-pane', 'inspector')
    const backToFiles = collectionPage?.querySelector<HTMLButtonElement>('[data-rcl-collection-back]')
    expect(backToFiles).toHaveTextContent('Back to files')
    fireEvent.click(backToFiles as HTMLButtonElement)
    expect(collectionPage).toHaveAttribute('data-mobile-pane', 'collection')
    const artifact = screen.getByTestId('team-file-artifact-preview')
    expect(within(artifact).getByRole('button', { name: 'Source' })).toBeInTheDocument()
    expect(within(artifact).getByRole('button', { name: 'Copy file path' })).toHaveAttribute('data-rcl-copy-button', '')
    expect(within(artifact).getByRole('button', { name: 'Copy file path' })).toHaveClass('h-10', 'w-10')
    fireEvent.click(within(artifact).getByRole('button', { name: 'Source' }))
    await waitFor(() => expect(artifact).toHaveAttribute('data-preview-mode', 'source'))
    expect(within(artifact).getByTestId('team-file-source')).toHaveTextContent('<!doctype html>')
    expect(within(artifact).getByRole('button', { name: 'Wrap' })).toBeInTheDocument()
  })
})
