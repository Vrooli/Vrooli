import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { AgentInboxSidebar } from './AgentInboxSidebar'
import type { SidebarProps } from './types'

vi.mock('../../../hooks/useSearch', () => ({
  useSearch: () => ({
    query: 'alpha',
    setQuery: vi.fn(),
    results: [],
    isSearching: false,
    isActive: true,
    clear: vi.fn(),
  }),
}))

vi.mock('./useBulkSelection', () => ({
  useBulkSelection: () => ({
    selectionMode: false,
    selectedChatIds: new Set<string>(),
    exitSelectionMode: vi.fn(),
    setSelectionMode: vi.fn(),
    selectAll: vi.fn(),
    deselectAll: vi.fn(),
    handleBulkOperation: vi.fn(),
    toggleChatSelection: vi.fn(),
  }),
}))

vi.mock('./CollapsedSidebar', () => ({ CollapsedSidebar: () => <div data-testid="collapsed-sidebar" /> }))
vi.mock('./SidebarHeader', () => ({ SidebarHeader: () => <div data-testid="sidebar-header" /> }))
vi.mock('./BulkActionsBar', () => ({ BulkActionsBar: () => null }))
vi.mock('./NavigationTabs', () => ({ NavigationTabs: () => <div data-testid="navigation-tabs" /> }))
vi.mock('./ClearArchivedSection', () => ({ ClearArchivedSection: () => null }))
vi.mock('./SearchPanel', async () => {
  const { forwardRef } = await import('react')
  return {
    SearchPanel: forwardRef<HTMLButtonElement, { onSearchModeChange: (mode: 'quick' | 'content') => void }>(
      function SearchPanelMock({ onSearchModeChange }, ref) {
        return <button ref={ref} type="button" onClick={() => onSearchModeChange('content')}>Change search mode</button>
      },
    ),
  }
})
vi.mock('./ChatList', () => ({
  ChatList: ({ displayChats, searchMode }: { displayChats: Array<{ name: string }>; searchMode: string }) => (
    <ul data-testid="chat-list" data-search-mode={searchMode}>
      {displayChats.map((chat) => <li key={chat.name}>{chat.name}</li>)}
    </ul>
  ),
}))
vi.mock('./SidebarFooter', () => ({ SidebarFooter: () => null }))

const baseProps = {
  currentView: 'inbox',
  onViewChange: vi.fn(),
  onNewChat: vi.fn(),
  onManageLabels: vi.fn(),
  onOpenSettings: vi.fn(),
  onShowKeyboardShortcuts: vi.fn(),
  isCreatingChat: false,
  labels: [],
  chats: [{ name: 'Alpha conversation' }, { name: 'Beta conversation' }],
  selectedChatId: null,
  isLoadingChats: false,
  onSelectChat: vi.fn(),
} as unknown as SidebarProps

describe('AgentInboxSidebar', () => {
  beforeEach(() => vi.clearAllMocks())

  it('filters the inbox by chat name and switches the domain search mode', () => {
    render(<AgentInboxSidebar {...baseProps} />)

    expect(screen.getByTestId('chat-list')).toHaveTextContent('Alpha conversation')
    expect(screen.queryByText('Beta conversation')).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Change search mode' }))

    expect(screen.getByTestId('chat-list')).toHaveAttribute('data-search-mode', 'content')
  })

  it('shows the compact domain navigation when collapsed', () => {
    render(<AgentInboxSidebar {...baseProps} isCollapsed />)

    expect(screen.getByTestId('collapsed-sidebar')).toBeInTheDocument()
    expect(screen.queryByTestId('chat-list')).not.toBeInTheDocument()
  })
})
