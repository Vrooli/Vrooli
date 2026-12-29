/**
 * RunEditorPanel - Full-panel editor for viewing run details.
 *
 * Features:
 * - Header with close (X), status badge, run title (from tag), duration
 * - Three Radix tabs: Info, Events, Investigation
 * - Fetches run details on mount/change
 */

import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useRunDuration } from '@/hooks/useRunDuration'
import * as Tabs from '@radix-ui/react-tabs'
import { useLocation } from 'react-router-dom'
import { ArrowLeft, Menu, X, Info, List, Search, Loader2, MoreHorizontal, Clock3, Activity } from 'lucide-react'
import { TabList, TabTrigger } from '../shared/TabTrigger'
import { cn } from '@/lib/utils'
import { getRunDetails } from '@/services/heartbeatService'
import { selectors } from '@/constants/selectors'
import { useMediaQuery } from '@vrooli/react-component-library/useMediaQuery/1';
import { useGlobalKeydown } from '@/hooks/useGlobalKeydown'
import { DropdownItem, ToolbarDropdown } from './ToolbarDropdown'
import { RunInfoTab } from './runTabs/RunInfoTab'
import { RunEventsTab } from './runTabs/RunEventsTab'
import { RunInvestigationTab } from './runTabs/RunInvestigationTab'

interface RunEditorPanelProps {
  runId: string
  onClose: () => void
  onOpenSidebar?: () => void
  className?: string
}

const STATUS_COLORS: Record<string, string> = {
  completed: 'bg-app-success',
  running: 'bg-app-warning animate-pulse',
  failed: 'bg-app-danger',
  cancelled: 'bg-app-surface-muted',
  pending: 'bg-app-primary',
}

export function RunEditorPanel({
  runId,
  onClose,
  onOpenSidebar,
  className,
}: RunEditorPanelProps) {
  const [activeTab, setActiveTab] = useState('info')
  const isCompactHeader = useMediaQuery("(max-width: 389px)")
  const origin: unknown = useLocation().state
  const fromWork = origin && typeof origin === 'object' && 'workScope' in origin ? origin : undefined
  const backLabel = fromWork && 'fromReport' in fromWork && fromWork.fromReport === true ? 'Back to report' : 'Back to Activity'
  const isMobileSidebarToggle = Boolean(onOpenSidebar)

  const { data, isPending: loading, error } = useQuery({
    queryKey: ['runDetails', runId],
    queryFn: async () => {
      const details = await getRunDetails(runId)
      if (details.id !== runId) throw new Error('Received details for a different run.')
      return details
    },
    retry: false,
    gcTime: 0,
  })
  const runDetails = error ? undefined : data
  const isRunning = runDetails?.status === 'running' && !runDetails.endedAt
  const duration = useRunDuration(runDetails)

  // Keyboard shortcut: Escape to close
  useGlobalKeydown((e) => {
    if (e.key === 'Escape') {
      onClose()
    }
  })

  const status = runDetails?.status ?? 'unknown'
  const title = runDetails?.tag || `Run ${runId.slice(0, 8)}`

  return (
    <div className={cn('h-full flex flex-col bg-card/50', className)}>
      {/* Header */}
      <div
        className="flex-shrink-0 px-4 py-3 border-b border-border"
        data-testid={selectors.runEditor.header}
      >
        <div className="flex items-center gap-2 min-w-0">
          {fromWork && <button type="button" className="flex min-h-11 items-center gap-1 text-sm font-semibold" onClick={onClose}>
            <ArrowLeft size={16} />{backLabel}
          </button>}
          {(!fromWork || isMobileSidebarToggle) && <button
            type="button"
            onClick={onOpenSidebar ?? onClose}
            className="h-9 w-9 flex items-center justify-center rounded-lg hover:bg-muted text-muted-foreground hover:text-foreground transition-colors flex-shrink-0"
            aria-label={isMobileSidebarToggle ? 'Open sidebar' : 'Close editor'}
            title={isMobileSidebarToggle ? 'Open sidebar' : 'Close (Esc)'}
          >
            {isMobileSidebarToggle ? <Menu className="h-5 w-5" /> : <X className="h-5 w-5" />}
          </button>}

          {/* Status badge */}
          {loading ? (
            <Loader2 className="h-4 w-4 animate-spin text-muted-foreground" />
          ) : (
            <span
              className={cn(
                'inline-block h-3 w-3 rounded-full flex-shrink-0',
                STATUS_COLORS[status] ?? 'bg-app-surface-muted'
              )}
              title={status}
            />
          )}

          {/* Run title */}
          <div className="flex-1 min-w-0">
            <h2 className="text-lg font-semibold text-foreground truncate">
              {title}
            </h2>
          </div>

          {/* Duration */}
          {duration && (
            <span className="text-xs text-muted-foreground flex-shrink-0 max-[389px]:hidden">
              {duration}
            </span>
          )}

          {/* Status text badge */}
          <span
            className={cn(
              'px-2 py-1 text-xs font-medium rounded-full capitalize max-[389px]:hidden',
              status === 'completed' && 'bg-app-success/15 text-app-success',
              status === 'running' && 'bg-app-warning/15 text-app-warning',
              status === 'failed' && 'bg-app-danger/15 text-app-danger',
              status === 'cancelled' && 'bg-app-surface/20 text-app-muted-foreground',
              status === 'pending' && 'bg-app-primary/15 text-app-primary',
              !['completed', 'running', 'failed', 'cancelled', 'pending'].includes(status) && 'bg-app-surface/20 text-app-muted-foreground'
            )}
          >
            {status}
          </span>

          {isCompactHeader && (
            <ToolbarDropdown
              icon={<MoreHorizontal className="h-4 w-4" />}
              label="Run details"
              showChevron={false}
              align="right"
              className="h-9 w-9 p-0 rounded-lg"
            >
              <DropdownItem
                onClick={() => void 0}
                disabled
                icon={<Activity className="h-4 w-4" />}
                label={`Status: ${status}`}
              />
              {duration && (
                <DropdownItem
                  onClick={() => void 0}
                  disabled
                  icon={<Clock3 className="h-4 w-4" />}
                  label={`Duration: ${duration}`}
                />
              )}
            </ToolbarDropdown>
          )}
        </div>
      </div>

      {/* Tabs */}
      <Tabs.Root
        value={activeTab}
        onValueChange={setActiveTab}
        className="flex-1 flex flex-col min-h-0 overflow-hidden"
      >
        <TabList>
          <TabTrigger value="info" icon={<Info className="h-4 w-4" />} label="Info" testId={selectors.runEditor.tabInfo} />
          <TabTrigger value="events" icon={<List className="h-4 w-4" />} label="Events" testId={selectors.runEditor.tabEvents} live={isRunning} />
          <TabTrigger value="investigation" icon={<Search className="h-4 w-4" />} label="Investigation" testId={selectors.runEditor.tabInvestigation} />
        </TabList>

        <div key={runId} className="flex-1 min-h-0 flex flex-col">
          <Tabs.Content
            value="info"
            className="flex-1 min-h-0 overflow-y-auto p-4 data-[state=inactive]:hidden"
          >
            {loading && <Loader2 className="mx-auto my-12 h-5 w-5 animate-spin text-muted-foreground" />}
            {error && <p role="alert" className="text-sm text-destructive py-4">{error.message || 'Failed to load run details'}</p>}
            {runDetails && <RunInfoTab runDetails={runDetails} duration={duration} />}
          </Tabs.Content>

          <Tabs.Content
            value="events"
            className="flex-1 min-h-0 overflow-y-auto p-4 data-[state=inactive]:hidden"
          >
            <RunEventsTab runId={runId} live={isRunning} />
          </Tabs.Content>

          <Tabs.Content
            value="investigation"
            className="flex-1 min-h-0 overflow-y-auto p-4 data-[state=inactive]:hidden"
          >
            <RunInvestigationTab runId={runId} />
          </Tabs.Content>
        </div>
      </Tabs.Root>
    </div>
  )
}
