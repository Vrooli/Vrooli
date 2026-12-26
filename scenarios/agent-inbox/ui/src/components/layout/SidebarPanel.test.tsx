import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { SidebarPanel } from './SidebarPanel'

vi.mock('./sidebar/AgentInboxSidebar', async () => {
  const { forwardRef } = await import('react')
  return {
    AgentInboxSidebar: forwardRef<HTMLInputElement, Record<string, unknown>>(function AgentInboxSidebarMock(_props, ref) {
      return <input ref={ref} aria-label="Chat search" />
    }),
  }
})

vi.mock('./../ErrorBoundary', () => ({ ErrorBoundary: ({ children }: { children: React.ReactNode }) => children }))

const setSidebarOpen = vi.fn()
const setChatListOpen = vi.fn()

const baseProps = {
  sidebarOpen: false,
  chatListOpen: false,
  sidebarCollapsed: false,
  panelRef: { current: null },
  isSidebarResizing: false,
  isMobile: true,
  handleResizeStart: vi.fn(),
  setSidebarOpen,
  setChatListOpen,
  handleToggleSidebarCollapsed: vi.fn(),
  currentView: 'inbox',
  setCurrentView: vi.fn(),
  handleNewChat: vi.fn(),
  handleNewAgentChat: vi.fn(),
  onManageLabels: vi.fn(),
  onOpenSettings: vi.fn(),
  onShowKeyboardShortcuts: vi.fn(),
  isCreatingChat: false,
  labels: [],
  chatCounts: { inbox: 0, starred: 0, archived: 0 },
  chats: [],
  selectedChatId: null,
  focusedIndex: -1,
  isLoadingChats: false,
  onSelectChat: vi.fn(),
  onRenameChat: vi.fn(),
  onBulkOperate: vi.fn(),
  isBulkOperating: false,
  onClearArchived: vi.fn(),
  isClearingArchived: false,
  onDeselectChat: vi.fn(),
  closeSidebarButtonTestId: 'close-sidebar-button',
} as React.ComponentProps<typeof SidebarPanel>

describe('Agent Inbox sidebar shell', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    window.matchMedia = vi.fn().mockImplementation((media: string) => ({
      matches: media === '(min-width: 768px)',
      media,
      onchange: null,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn(),
    }))
  })

  it('uses the released mobile drawer contract and closes both app panels on Escape', () => {
    render(<SidebarPanel {...baseProps} sidebarOpen />)

    expect(screen.getByRole('dialog', { name: 'Chat navigation' })).toBeInTheDocument()
    expect(screen.getByTestId('mobile-sidebar-backdrop')).toBeInTheDocument()

    fireEvent.keyDown(document, { key: 'Escape' })

    expect(setSidebarOpen).toHaveBeenCalledWith(false)
    expect(setChatListOpen).toHaveBeenCalledWith(false)
  })

  it('closes both app panels from the named close control and the released backdrop', () => {
    const { unmount } = render(<SidebarPanel {...baseProps} chatListOpen />)

    fireEvent.click(screen.getByTestId('close-sidebar-button'))
    expect(setSidebarOpen).toHaveBeenCalledWith(false)
    expect(setChatListOpen).toHaveBeenCalledWith(false)

    unmount()
    vi.clearAllMocks()
    render(<SidebarPanel {...baseProps} sidebarOpen />)

    fireEvent.click(screen.getByTestId('mobile-sidebar-backdrop'))
    expect(setSidebarOpen).toHaveBeenCalledWith(false)
    expect(setChatListOpen).toHaveBeenCalledWith(false)
  })

  it('keeps the desktop sidebar as a persistent navigation landmark', () => {
    render(<SidebarPanel {...baseProps} isMobile={false} />)

    expect(screen.getByRole('complementary', { name: 'Chat navigation' })).toBeInTheDocument()
  })
})
