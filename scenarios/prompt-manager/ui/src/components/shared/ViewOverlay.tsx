/**
 * ViewOverlay - Shared overlay chrome for World View and Graph View.
 *
 * Provides consistent positioning for:
 * - Stats bar (top-left)
 * - Optional left panel content (top-left, below stats)
 * - View toggle, settings, and help buttons (top-right)
 * - Settings and help floating panels
 */

import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { Globe, Network, Settings, HelpCircle, BarChart3, Search, Menu, Users } from 'lucide-react'
import { Button } from '@vrooli/react-component-library/Button/2'
import { ResponsiveDialog } from '@vrooli/react-component-library/ResponsiveDialog/1'
import { selectors } from '@/constants/selectors'
import { useMediaQuery } from '@vrooli/react-component-library/useMediaQuery/1';
import { StatsBar } from './StatsBar'
import { FloatingPanel } from './FloatingPanel'
import { AgentPickerList } from './AgentPickerList'

interface ViewOverlayProps {
  onOpenMobileSidebar?: () => void
  /** Number of pending work items needing attention */
  pendingWorkCount?: number
  /** Number of currently running agents */
  runningAgentCount?: number
  leftPanelContent?: ReactNode
  settingsContent: ReactNode
  settingsTitle?: string
  helpContent: ReactNode
  helpTitle?: string
  homeView?: 'world' | 'graph'
  onHomeViewChange?: (view: 'world' | 'graph') => void
  /** Called after the settings panel closes, so the caller can restore focus. */
  onSettingsClose?: () => void
}

export function ViewOverlay({
  onOpenMobileSidebar,
  pendingWorkCount = 0,
  runningAgentCount = 0,
  leftPanelContent,
  settingsContent,
  settingsTitle = 'Settings',
  helpContent,
  helpTitle = 'Help',
  homeView = 'world',
  onHomeViewChange,
  onSettingsClose,
}: ViewOverlayProps) {
  const [isSettingsOpen, setIsSettingsOpen] = useState(false)
  const [isHelpOpen, setIsHelpOpen] = useState(false)
  const [activeMobilePanel, setActiveMobilePanel] = useState<'stats' | 'left' | 'agents' | null>(null)

  const graphViewActive = homeView === 'graph'
  const isMobile = useMediaQuery("(max-width: 768px)")

  const panelAnchorX = useMemo(() => {
    if (typeof window === 'undefined') return 24
    return Math.max(24, window.innerWidth - 680)
  }, [])

  useEffect(() => {
    if (!isMobile && activeMobilePanel !== null) {
      setActiveMobilePanel(null)
    }
  }, [activeMobilePanel, isMobile])

  const mobilePanelTitle = activeMobilePanel === 'stats' ? 'Stats' : activeMobilePanel === 'agents' ? 'Agents' : 'Queries'

  return (
    <>
      <div className="absolute inset-0 pointer-events-none z-20">
        {/* Top-left: stats + optional left panel content */}
        <div className="absolute top-4 left-4 pointer-events-auto">
          {isMobile ? (
            <div className="flex flex-col items-start gap-1">
              {onOpenMobileSidebar && (
                <div className="relative">
                  <Button
                    variant="secondary"
                    size="icon"
                    shape="square"
                    onClick={onOpenMobileSidebar}
                    className="h-8 w-8 bg-card/80 border-border hover:bg-muted"
                    title="Open sidebar"
                    data-testid={selectors.viewOverlay.mobileSidebarButton}
                  >
                    <Menu className="h-4 w-4" />
                  </Button>
                  {(pendingWorkCount > 0 || runningAgentCount > 0) && (
                    <span className="absolute -top-1.5 -right-1.5 flex h-4 min-w-4 items-center justify-center rounded-full bg-app-warning text-[9px] font-bold text-white px-1 pointer-events-none">
                      {pendingWorkCount + runningAgentCount}
                    </span>
                  )}
                </div>
              )}
              <Button
                variant="secondary"
                size="icon"
                shape="square"
                onClick={() => setActiveMobilePanel(activeMobilePanel === 'stats' ? null : 'stats')}
                className="h-8 w-8 bg-card/80 border-border hover:bg-muted"
                title="View stats"
                data-testid={selectors.viewOverlay.mobileStatsButton}
              >
                <BarChart3 className="h-4 w-4" />
              </Button>
              {leftPanelContent && (
                <Button
                  variant="secondary"
                  size="icon"
                  shape="square"
                  onClick={() => setActiveMobilePanel(activeMobilePanel === 'left' ? null : 'left')}
                  className="h-8 w-8 bg-card/80 border-border hover:bg-muted"
                  title="Open queries"
                  data-testid={selectors.viewOverlay.mobileLeftPanelButton}
                >
                  <Search className="h-4 w-4" />
                </Button>
              )}
              <Button
                variant="secondary"
                size="icon"
                shape="square"
                onClick={() => setActiveMobilePanel(activeMobilePanel === 'agents' ? null : 'agents')}
                className="h-8 w-8 bg-card/80 border-border hover:bg-muted"
                title="Find agent"
                data-testid={selectors.viewOverlay.mobileAgentPickerButton}
              >
                <Users className="h-4 w-4" />
              </Button>
            </div>
          ) : (
            <>
              <StatsBar />
              {leftPanelContent && (
                <div className="mt-2 flex flex-col gap-2 max-w-xs">
                  {leftPanelContent}
                </div>
              )}
            </>
          )}
        </div>

        {/* Top-right: view toggle + settings + help */}
        <div className="absolute top-4 right-4 pointer-events-auto flex flex-col gap-1">
          <Button
            variant="secondary"
            size="icon"
            shape="square"
            onClick={() => onHomeViewChange?.(graphViewActive ? 'world' : 'graph')}
            className="h-8 w-8 bg-card/80 border-border hover:bg-muted"
            title={graphViewActive ? 'Switch to World View' : 'Switch to Graph View'}
            data-testid={selectors.viewOverlay.viewToggle}
          >
            {graphViewActive ? <Globe className="h-4 w-4" /> : <Network className="h-4 w-4" />}
          </Button>
          <Button
            variant="secondary"
            size="icon"
            shape="square"
            onClick={() => setIsSettingsOpen(true)}
            className="h-8 w-8 bg-card/80 border-border hover:bg-muted"
            title={settingsTitle}
            data-testid={selectors.viewOverlay.settingsButton}
          >
            <Settings className="h-4 w-4" />
          </Button>
          <Button
            variant="secondary"
            size="icon"
            shape="square"
            onClick={() => setIsHelpOpen(true)}
            className="h-8 w-8 bg-card/80 border-border hover:bg-muted"
            title={helpTitle}
            data-testid={selectors.viewOverlay.helpButton}
          >
            <HelpCircle className="h-4 w-4" />
          </Button>
        </div>
      </div>

      <ResponsiveDialog
        open={isMobile && activeMobilePanel !== null}
        onClose={() => setActiveMobilePanel(null)}
        title={mobilePanelTitle}
        ariaLabel={mobilePanelTitle}
        closeLabel="Close mobile panel"
        dismissAffordance="close"
        size="sm"
        contentPadding="comfortable"
        testId={selectors.viewOverlay.mobilePanelSheet}
        backdropClassName="[&]:!bg-black/50"
      >
        {activeMobilePanel === 'stats' ? <StatsBar compact /> : activeMobilePanel === 'agents' ? <AgentPickerList onSelect={() => setActiveMobilePanel(null)} /> : leftPanelContent}
      </ResponsiveDialog>

      {/* Settings panel */}
      <FloatingPanel
        isOpen={isSettingsOpen}
        onClose={() => { setIsSettingsOpen(false); onSettingsClose?.() }}
        title={settingsTitle}
        initialPosition={{ x: panelAnchorX, y: 88 }}
        className="max-w-md"
      >
        {settingsContent}
      </FloatingPanel>

      {/* Help panel */}
      <FloatingPanel
        isOpen={isHelpOpen}
        onClose={() => setIsHelpOpen(false)}
        title={helpTitle}
        initialPosition={{ x: panelAnchorX + 24, y: 128 }}
      >
        {helpContent}
      </FloatingPanel>

    </>
  )
}
