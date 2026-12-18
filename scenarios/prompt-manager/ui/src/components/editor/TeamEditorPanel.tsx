/**
 * TeamEditorPanel - Full-panel editor for teams with org chart visualization.
 *
 * Features:
 * - Header with close button, editable name, member count badge
 * - Editable mission statement
 * - Split-panel Members tab: Org chart (left) + Member detail (right)
 * - Toggle between Graph and Code views in Members tab
 * - Tabs: Info, Members, Files
 * - Keyboard shortcuts: Escape (close), Ctrl+S (save)
 */

import { useState, useCallback, useEffect, useMemo, useRef, type CSSProperties } from 'react'
import * as Tabs from '@radix-ui/react-tabs'
import { Menu, X, Users, ChevronDown, ChevronUp, GripVertical, Folder, Power, MoreHorizontal, Trash2, PanelRightOpen, Eye, LayoutDashboard, Activity, UserPlus, Code, Archive } from 'lucide-react'
import { TabList, TabTrigger } from '../shared/TabTrigger'
import { cn, compactIdentityLabel } from '@/lib/utils'
import type { TeamDetails, UpdateTeamRequest, TeamRole, TeamMember, AddMemberRequest, UpdateMemberRequest } from '@/types/team'
import type { Agent } from '@/types/agent'
import type { HighlightRequest } from '@/lib/highlight'
import { InlineEditableText } from '../shared/InlineEditableText'
import { ExpandableDescription } from '../shared/ExpandableDescription'
import { selectors } from '@/constants/selectors'
import { useResizableSplitPanel } from '@/hooks/useResizableSplitPanel'
import { useMediaQuery } from '@vrooli/react-component-library/useMediaQuery/1';
import { useTeamEditorStore } from '@/hooks/useTeamEditorStore'
import { useGlobalKeydown } from '@/hooks/useGlobalKeydown'
import { useTopicsGraph } from '@/hooks/useTopicsGraph'

import { ToolbarDropdown, DropdownItem } from './ToolbarDropdown'
import { TopicsGraphPanel } from './TopicsGraphPanel'
import { MemberDetailPanel } from './MemberDetailPanel'

const detailPanelStyle = (width: number | string): CSSProperties => ({ '--detail-panel-width': typeof width === 'number' ? `${width}px` : width } as CSSProperties)
import type { MemberDetailSection } from './MemberDetailPanel'
import { TeamCodeView } from './TeamCodeView'
import { MemberPickerModal } from './teamTabs/MembersTab'
import { TeamDashboardTab, TeamFilesTab, TeamPromptMatrixTab } from './teamTabs'
import { TeamActivityTab } from './teamTabs/TeamActivityTab'
import { formatRelativePastTime } from '@/lib/timeUtils'
import { useTeamContractors } from '@/services/effortService'

// ============================================================================
// Types
// ============================================================================

export type MembersViewMode = 'graph' | 'code'

const MEMBERS_VIEW_STORAGE_KEY = 'pm.teamMembersViewMode'

interface TeamEditorPanelProps {
  /** Current team being edited */
  team: TeamDetails | null
  /** All available agents for the member picker */
  allAgents?: Agent[]
  /** Callback when team data changes */
  onUpdate: (updates: UpdateTeamRequest) => Promise<void>
  /** Callback to add a member */
  onAddMember: (request: AddMemberRequest) => Promise<TeamMember>
  /** Callback to update a member */
  onUpdateMember: (agentId: string, request: UpdateMemberRequest) => Promise<TeamMember>
  /** Callback to remove a member */
  onRemoveMember: (agentId: string) => Promise<void>
  /** Callback to set roles */
  onSetRoles: (roles: TeamRole[]) => Promise<TeamRole[]>
  /** Callback to close the editor */
  onClose: () => void
  /** Optional callback to open sidebar (used on mobile) */
  onOpenSidebar?: () => void
  /** Callback to trigger team deletion */
  onDelete: () => void
  /** Whether a delete operation is in progress */
  isDeleting?: boolean
  /** Navigate to an agent's files in the Agent Editor */
  onNavigateToAgentFiles?: (agentId: string, filePath?: string) => void
  /** Externally-requested tab (e.g. from URL deep-link) */
  initialTab?: string | null
  /** Externally-requested sub-tab (e.g. from URL deep-link) */
  initialSubTab?: string | null
  /** Externally-requested member id (e.g. from URL deep-link) */
  initialMemberId?: string | null
  /** Externally-requested member section (e.g. from URL deep-link) */
  initialMemberSection?: MemberDetailSection | null
  /** Called when the active tab changes */
  onTabChange?: (tab: string) => void
  /** Called when the active sub-tab changes */
  onSubTabChange?: (subTab: string | null) => void
  /** Called when the selected member changes (for URL persistence) */
  onMemberSelect?: (agentId: string | null) => void
  /** Called when the active member-detail section changes (for URL persistence) */
  onMemberSectionChange?: (section: MemberDetailSection | null) => void
  /** Cross-reference highlight request */
  highlightRequest?: HighlightRequest | null
  /** Called after highlight is applied (clears URL params) */
  onHighlightHandled?: () => void
  /** Additional class names */
  className?: string
}

/** Keep public deep-link names compatible with the internal tab values. */
export function normalizeTeamEditorTab(value: string | null | undefined): string {
  return value === 'dashboard' ? 'info' : value ?? 'info'
}

/** Preserve the full editable name while giving narrow headers a useful identity label. */
/**
 * Team editor panel component.
 */
export function TeamEditorPanel({
  team,
  allAgents = [],
  onUpdate,
  onAddMember,
  onUpdateMember,
  onRemoveMember,
  onSetRoles: _onSetRoles,
  onClose,
  onOpenSidebar,
  onDelete,
  isDeleting = false,
  onNavigateToAgentFiles,
  initialTab,
  initialSubTab,
  initialMemberId,
  initialMemberSection,
  onTabChange,
  onSubTabChange,
  onMemberSelect,
  onMemberSectionChange,
  highlightRequest,
  onHighlightHandled,
  className,
}: TeamEditorPanelProps) {
  const teamId = team?.id
  const { contractors } = useTeamContractors(team?.effortRefs)

  // Active tab state
  const [activeTab, setActiveTab] = useState('info')

  // Respond to external tab navigation requests (e.g. from URL deep-link)
  useEffect(() => {
    if (initialTab) {
      setActiveTab(normalizeTeamEditorTab(initialTab))
    }
  }, [initialTab])

  const handleTabChange = useCallback((value: string) => {
    setActiveTab(value)
    onTabChange?.(value)
  }, [onTabChange])

  // Dashboard health/activity state
  const [teamHealth, setTeamHealth] = useState<'green' | 'yellow' | 'red' | 'gray' | 'running'>('gray')
  const [lastActiveAt, setLastActiveAt] = useState<string | null>(null)

  const isMobile = useMediaQuery("(max-width: 768px)")
  const isCompactHeader = useMediaQuery("(max-width: 389px)")
  const isMobileSidebarToggle = Boolean(onOpenSidebar)

  // Mission expanded state
  const [isMissionExpanded, setIsMissionExpanded] = useState(false)

  // Member picker modal state
  const [showMemberPicker, setShowMemberPicker] = useState(false)

  // Active member-detail section (controlled via URL or programmatic nav).
  const [memberSection, setMemberSection] = useState<MemberDetailSection>(
    initialMemberSection ?? 'overview',
  )

  // Validation sidebar visibility (lifted from TopicsGraphPanel so it can be
  // auto-collapsed when MemberDetailPanel opens).
  const [showValidation, setShowValidation] = useState(true)
  const userValidationPrefRef = useRef(true)
  const handleValidationToggle = useCallback(() => {
    setShowValidation((v) => {
      const next = !v
      userValidationPrefRef.current = next
      return next
    })
  }, [])

  // Topics graph (single source of truth — also feeds the Members-tab pill).
  const { graph: topicsGraph } = useTopicsGraph(teamId)
  const validationCount = useMemo(() => {
    if (!topicsGraph) return 0
    return topicsGraph.validation.errors + topicsGraph.validation.warnings
  }, [topicsGraph])

  // Members view mode (graph vs code)
  const [membersViewMode, setMembersViewMode] = useState<MembersViewMode>(() => {
    if (typeof window === 'undefined') return 'graph'
    const stored = localStorage.getItem(MEMBERS_VIEW_STORAGE_KEY)
    return stored === 'code' ? 'code' : 'graph'
  })

  // Persist view mode preference
  useEffect(() => {
    if (typeof window !== 'undefined') {
      localStorage.setItem(MEMBERS_VIEW_STORAGE_KEY, membersViewMode)
    }
  }, [membersViewMode])

  // Team editor store
  const selectedMemberId = useTeamEditorStore((state) => state.selectedMemberId)
  const setSelectedMemberId = useTeamEditorStore((state) => state.setSelectedMemberId)
  const reset = useTeamEditorStore((state) => state.reset)
  const memberCount = team?.memberCount ?? team?.members.length ?? 0

  // URL → store: sync only when the URL value itself changes. We compare
  // against the last value we applied (a ref) rather than against the store,
  // so an in-component selection (which is mirrored TO the URL by the effect
  // below) does not boomerang back and overwrite itself.
  const lastAppliedUrlMemberIdRef = useRef<string | null | undefined>(undefined)
  useEffect(() => {
    if (initialMemberId === undefined) return
    if (lastAppliedUrlMemberIdRef.current === initialMemberId) return
    lastAppliedUrlMemberIdRef.current = initialMemberId
    setSelectedMemberId(initialMemberId)
  }, [initialMemberId, setSelectedMemberId])

  // Store → URL: mirror selection out to the parent so it can update the URL.
  const lastReportedMemberIdRef = useRef<string | null | undefined>(undefined)
  useEffect(() => {
    if (lastReportedMemberIdRef.current === selectedMemberId) return
    lastReportedMemberIdRef.current = selectedMemberId
    // Treat URL writes as "already applied" so the URL→store effect above
    // skips the immediate echo back.
    lastAppliedUrlMemberIdRef.current = selectedMemberId
    onMemberSelect?.(selectedMemberId)
  }, [selectedMemberId, onMemberSelect])

  // URL → state: sync section only when URL value changes. Same ref-based
  // pattern as memberId to avoid bounce-back loops.
  const lastAppliedUrlSectionRef = useRef<MemberDetailSection | null | undefined>(undefined)
  useEffect(() => {
    if (initialMemberSection === undefined) return
    if (lastAppliedUrlSectionRef.current === initialMemberSection) return
    lastAppliedUrlSectionRef.current = initialMemberSection
    if (initialMemberSection !== null) {
      setMemberSection(initialMemberSection)
    }
  }, [initialMemberSection])

  // State → URL: mirror section out (cleared when no member is selected).
  const lastReportedSectionRef = useRef<MemberDetailSection | null | undefined>(undefined)
  useEffect(() => {
    const next = selectedMemberId ? memberSection : null
    if (lastReportedSectionRef.current === next) return
    lastReportedSectionRef.current = next
    lastAppliedUrlSectionRef.current = next
    onMemberSectionChange?.(next)
  }, [memberSection, selectedMemberId, onMemberSectionChange])

  // Auto-collapse validation sidebar when MemberDetailPanel opens; restore the
  // user's previous preference when it closes. This avoids the right-side
  // collision identified in the workshop without going to a 3-column layout.
  useEffect(() => {
    if (selectedMemberId) {
      setShowValidation(false)
    } else {
      setShowValidation(userValidationPrefRef.current)
    }
  }, [selectedMemberId])

  // Split panel for members tab
  const { width, isResizing, isCollapsed, containerRef, handleResizeStart, expand, collapse } = useResizableSplitPanel({
    defaultWidth: 400,
    minWidth: 280,
    maxWidthRatio: 0.6,
    anchor: 'right',
    storageKey: 'pm.teamEditorSplitWidth',
    snapCloseThreshold: 200,
  })

  // Reset editor state when the team changes (org-chart edges are no longer served).
  useEffect(() => {
    if (!teamId) reset()
  }, [teamId, reset])

  // Get selected member
  const selectedMember = useMemo(() => {
    if (!team || !selectedMemberId) return null
    return team.members.find((m) => m.agentId === selectedMemberId) ?? null
  }, [team, selectedMemberId])

  // Get agent appearance for selected member
  const selectedMemberAppearance = useMemo(() => {
    if (!selectedMemberId) return undefined
    const agent = allAgents.find((a) => a.id === selectedMemberId)
    return agent?.appearance ?? undefined
  }, [selectedMemberId, allAgents])

  const showDetailOnly = Boolean(isMobile && selectedMember)
  const detailPanelWidth: number | string = showDetailOnly ? '100%' : width

  useEffect(() => {
    if (showDetailOnly && activeTab !== 'members') {
      setActiveTab('members')
    }
  }, [showDetailOnly, activeTab])

  // Auto-switch to files tab when a highlight request targets a file
  useEffect(() => {
    if (highlightRequest?.file && activeTab !== 'files') {
      setActiveTab('files')
    }
  }, [highlightRequest, activeTab])

  const handleSwitchToGraph = useCallback(() => {
    setMembersViewMode('graph')
  }, [])

  const handleSwitchToCode = useCallback(() => {
    setMembersViewMode('code')
  }, [])

  // Available agents (not already members)
  const availableAgents = useMemo(() => {
    if (!team) return allAgents
    const memberIds = new Set(team.members.map((m) => m.agentId))
    return allAgents.filter((a) => !memberIds.has(a.id))
  }, [team, allAgents])

  // Handle name change
  const handleNameChange = useCallback(
    async (newName: string) => {
      if (team && newName !== team.displayName) {
        await onUpdate({ displayName: newName })
      }
    },
    [team, onUpdate]
  )

  // Handle mission change
  const handleMissionChange = useCallback(
    async (newMission: string) => {
      if (team) {
        await onUpdate({ mission: newMission })
      }
    },
    [team, onUpdate]
  )

  const handleToggleTeam = useCallback(async () => {
    if (!team) return
    if (team.archived) return
    await onUpdate({ enabled: !team.enabled })
  }, [team, onUpdate])

  const handleToggleArchive = useCallback(async () => {
    if (!team) return
    await onUpdate({ archived: !team.archived, enabled: team.archived ? false : false })
  }, [team, onUpdate])

  // Navigate to a member's heartbeat tab (from Info tab upcoming heartbeats)
  const handleNavigateToMemberHeartbeat = useCallback(
    (agentId: string) => {
      setMemberSection('heartbeat')
      setSelectedMemberId(agentId)
      setActiveTab('members')
    },
    [setSelectedMemberId]
  )

  // Navigate to a member in the Members tab (from role member chips)
  const handleNavigateToMember = useCallback(
    (agentId: string) => {
      setMemberSection('overview')
      setSelectedMemberId(agentId)
      setActiveTab('members')
    },
    [setSelectedMemberId]
  )

  // Handle add member
  const handleAddMember = useCallback(
    async (agentId: string) => {
      await onAddMember({ agentId, roles: [] })
      setShowMemberPicker(false)
    },
    [onAddMember]
  )

  // Handle remove member
  const handleRemoveMember = useCallback(
    async (agentId: string) => {
      await onRemoveMember(agentId)
      if (selectedMemberId === agentId) {
        setSelectedMemberId(null)
      }
    },
    [onRemoveMember, selectedMemberId, setSelectedMemberId]
  )

  // Keyboard shortcuts
  useGlobalKeydown((e) => {
    if (e.key !== 'Escape') return
    if (selectedMemberId) {
      setSelectedMemberId(null)
      return
    }
    onClose()
  })

  // Empty state when no team selected
  if (!team) {
    return (
      <div className={cn('h-full flex items-center justify-center', className)}>
        <div className="text-center">
          <Users className="h-16 w-16 mx-auto mb-4 text-muted-foreground/50" />
          <h3 className="text-lg font-medium text-muted-foreground">No Team Selected</h3>
          <p className="text-sm text-muted-foreground/70 max-w-xs mx-auto mt-2">
            Select a team from the list to view and edit its details.
          </p>
        </div>
      </div>
    )
  }

  return (
    <div className={cn('h-full min-w-0 max-w-full flex flex-col bg-card/50 overflow-x-hidden', className)}>
      {/* Header */}
      {!showDetailOnly && (
        <div
          className="flex-shrink-0 space-y-1.5 border-b border-border px-3 py-2 sm:space-y-2 sm:px-4 sm:py-3"
          data-testid={selectors.teamEditor.header}
        >
          {/* Row 1: Close, Icon, Name */}
          <div className="flex items-center gap-2 min-w-0">
            {/* Close button */}
            <button
              type="button"
              onClick={onOpenSidebar ?? onClose}
              className="min-h-11 min-w-11 flex items-center justify-center rounded-lg hover:bg-muted text-muted-foreground hover:text-foreground transition-colors flex-shrink-0"
              aria-label={isMobileSidebarToggle ? 'Open sidebar' : 'Close editor'}
              title={isMobileSidebarToggle ? 'Open sidebar' : 'Close (Esc)'}
            >
              {isMobileSidebarToggle ? <Menu className="h-5 w-5" /> : <X className="h-5 w-5" />}
            </button>

            {/* Team icon with health dot */}
            <div className="flex-shrink-0 relative">
              <div className="flex h-8 w-8 items-center justify-center rounded-full bg-primary/20 sm:h-10 sm:w-10">
                <Users className="h-4 w-4 text-primary sm:h-5 sm:w-5" />
              </div>
              <span
                className={cn(
                'absolute -bottom-0.5 -right-0.5 h-2.5 w-2.5 rounded-full border-2 border-card sm:h-3 sm:w-3',
                  teamHealth === 'green' && 'bg-app-success',
                  teamHealth === 'yellow' && 'bg-app-warning',
                  teamHealth === 'red' && 'bg-app-danger',
                  teamHealth === 'running' && 'bg-app-info',
                  teamHealth === 'gray' && 'bg-app-surface',
                )}
                title={teamHealth === 'green' ? 'Latest recorded heartbeat completed; outcome acceptance is separate' : teamHealth === 'yellow' ? 'Heartbeat attention or recorded failures need review' : teamHealth === 'red' ? 'Latest recorded heartbeat failed' : teamHealth === 'running' ? 'A heartbeat execution is currently running' : 'Scheduling disabled or execution evidence unavailable'}
              />
            </div>

            {/* Editable name + last active */}
            <div className="flex-1 min-w-0">
              <InlineEditableText
                value={team.displayName}
                onChange={(value) => void handleNameChange(value)}
                placeholder="Team name"
                displayValue={isMobile ? compactIdentityLabel(team.displayName) : team.displayName}
                className="block max-w-[min(52vw,22rem)] overflow-hidden break-words text-base font-semibold leading-tight line-clamp-1 sm:max-w-none sm:text-lg sm:line-clamp-2"
              />
              {lastActiveAt && (
                <p className="-mt-0.5 hidden text-[11px] text-muted-foreground sm:block">
                  Last active: {formatRelativePastTime(new Date(lastActiveAt))}
                </p>
              )}
            </div>

            <div className="flex items-center gap-1.5 flex-shrink-0">
              <button
                type="button"
                onClick={() => void handleToggleTeam()}
                disabled={team.archived}
                className={cn(
                  'flex items-center gap-1.5 px-2.5 py-1 text-xs font-medium rounded-full border transition-colors max-[389px]:hidden',
                  team.enabled
                    ? 'bg-app-success/15 text-app-success border-app-success/30 hover:bg-app-success/25'
                    : 'bg-muted text-muted-foreground border-border hover:bg-muted/80'
                )}
                title={team.archived ? 'Restore the team before enabling it' : team.enabled ? 'Turn team off' : 'Turn team on'}
                aria-label={team.archived ? 'Team archived' : team.enabled ? 'Turn team off' : 'Turn team on'}
                aria-pressed={team.enabled}
              >
                <Power className="h-3.5 w-3.5" />
                {team.enabled ? 'Team On' : 'Team Off'}
              </button>
              <ToolbarDropdown
                icon={<MoreHorizontal className="h-4 w-4" />}
                label="More actions"
                showChevron={false}
                align="right"
                className="min-h-11 min-w-11 p-0 rounded-lg"
              >
                {isCompactHeader && (
                  <DropdownItem
                    onClick={() => void handleToggleTeam()}
                    icon={<Power className="h-4 w-4" />}
                    label={team.enabled ? 'Turn team off' : 'Turn team on'}
                  />
                )}
                <DropdownItem
                  onClick={() => void handleToggleArchive()}
                  icon={<Archive className="h-4 w-4" />}
                  label={team.archived ? 'Restore team' : 'Archive team'}
                />
                <DropdownItem
                  onClick={onDelete}
                  disabled={isDeleting}
                  icon={<Trash2 className="h-4 w-4 text-destructive" />}
                  label={isDeleting ? 'Deleting...' : 'Delete team'}
                />
              </ToolbarDropdown>
            </div>
          </div>

          {/* Row 2: Expandable mission. The dashboard owns the mission hero; keep
              this compact disclosure for the other tabs so the overview does not
              repeat the same decision context twice. */}
          {activeTab !== 'info' && <div className="flex min-w-0 items-center gap-1.5 sm:items-start sm:gap-2">
            <button
              type="button"
              onClick={() => setIsMissionExpanded(!isMissionExpanded)}
              aria-expanded={isMissionExpanded}
              aria-label={isMissionExpanded ? 'Hide mission' : 'Show full mission'}
              className="flex min-h-11 shrink-0 items-center gap-1 rounded px-2 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
            >
              {isMissionExpanded ? (
                <ChevronUp className="h-4 w-4" />
              ) : (
                <ChevronDown className="h-4 w-4" />
              )}
            </button>
            {isMissionExpanded ? (
              <ExpandableDescription
                value={team.mission ?? ''}
                onChange={(value) => void handleMissionChange(value)}
                placeholder="Add a mission statement..."
                className="flex-1"
              />
              ) : (
              <>
                <span className="shrink-0 text-[10px] font-semibold uppercase tracking-[0.12em] text-muted-foreground sm:hidden">Mission</span>
                <p className="min-w-0 flex-1 break-words text-xs text-muted-foreground line-clamp-2 sm:text-sm sm:line-clamp-2" title={team.mission || undefined}>
                  {team.mission || 'No mission statement'}
                </p>
              </>
            )}
          </div>}
          {activeTab !== 'info' && ((team.managedTeamIds?.length ?? 0) > 0 || (team.managedByTeamIds?.length ?? 0) > 0) ? (
            <div className="mt-2 flex flex-wrap items-center gap-2 text-xs" data-testid="team-management-summary">
              <span className="font-semibold uppercase tracking-wide text-muted-foreground">Team management</span>
              {(team.managedTeamIds?.length ?? 0) > 0 && <span className="rounded-full border border-app-accent/30 bg-app-accent/10 px-2 py-0.5 text-app-accent dark:text-app-accent">Manages {team.managedTeamIds?.length} team{team.managedTeamIds?.length === 1 ? '' : 's'}</span>}
              {(team.managedByTeamIds?.length ?? 0) > 0 && <span className="rounded-full border border-app-info/30 bg-app-info/10 px-2 py-0.5 text-app-info dark:text-app-info">Managed by {team.managedByTeamIds?.length} team{team.managedByTeamIds?.length === 1 ? '' : 's'}</span>}
            </div>
          ) : null}
        </div>
      )}

      {/* Tabs */}
      <Tabs.Root
        value={activeTab}
        onValueChange={handleTabChange}
        className="flex-1 min-w-0 max-w-full flex flex-col min-h-0 overflow-hidden"
      >
        {/* Tab List */}
        {!showDetailOnly && (
          <TabList>
            <TabTrigger value="info" icon={<LayoutDashboard className="h-4 w-4" />} label="Dashboard" />
            <TabTrigger
              value="members"
              icon={<Users className="h-4 w-4" />}
              label={
                validationCount > 0
                  ? `Members (${memberCount}) • ${validationCount}`
                  : `Members (${memberCount})`
              }
            />
            <TabTrigger value="files" icon={<Folder className="h-4 w-4" />} label="Files" />
            <TabTrigger value="prompts" icon={<Eye className="h-4 w-4" />} label="Prompts" />
            <TabTrigger value="activity" icon={<Activity className="h-4 w-4" />} label="Activity" />
          </TabList>
        )}

        {/* Tab Content */}
        <div className="flex-1 min-w-0 max-w-full min-h-0 flex flex-col">
          {/* Members tab - Split panel layout with view mode toggle */}
          <Tabs.Content
            value="members"
            className="flex-1 min-h-0 flex flex-col data-[state=inactive]:hidden"
          >
            {/* Content area */}
            <div className="flex-1 min-h-0 flex flex-col">
              {membersViewMode === 'code' && contractors.length > 0 && (
                <div className="flex-shrink-0 border-b border-border bg-muted/20 px-3 py-2" data-testid="contractor-roster">
                  <p className="text-[10px] font-semibold uppercase tracking-wide text-muted-foreground">Contractors · {contractors.length} runtime worker{contractors.length === 1 ? '' : 's'}</p>
                  <p className="mt-1 text-xs text-muted-foreground">{contractors.map((contractor) => `${contractor.displayName} (${contractor.role})`).join(' · ')}</p>
                </div>
              )}
              {membersViewMode === 'graph' ? (
                <>
                  {/* Members-tab toolbar (code view, add member) */}
                  {!showDetailOnly && (
                    <div className="flex-shrink-0 flex items-center gap-2 px-2 py-1 border-b border-border bg-card/50">
                      <div className="ml-auto flex items-center gap-2">
                        <button
                          type="button"
                          onClick={handleSwitchToCode}
                          className={cn(
                            'flex items-center gap-1.5 px-2.5 py-1 text-xs font-medium rounded-lg',
                            'bg-card border border-border text-foreground hover:bg-muted transition-colors',
                          )}
                          title="Switch to code view"
                          aria-label="Code View"
                          data-testid="members-code-view"
                        >
                          <Code className="h-3.5 w-3.5" />
                          {!isMobile && <span>Code View</span>}
                        </button>
                        <button
                          type="button"
                          onClick={() => setShowMemberPicker(true)}
                          className={cn(
                            'flex items-center gap-1.5 px-2.5 py-1 text-xs font-medium rounded-lg',
                            'bg-primary text-primary-foreground hover:bg-primary/90 transition-colors',
                          )}
                          title="Add member"
                          aria-label="Add Member"
                          data-testid="members-add-member"
                        >
                          <UserPlus className="h-3.5 w-3.5" />
                          {!isMobile && <span>Add Member</span>}
                        </button>
                      </div>
                    </div>
                  )}

                  <div
                    ref={containerRef}
                    className={cn('flex-1 min-h-0 flex relative', isResizing && 'select-none')}
                  >
                    {/* Left panel: topics graph */}
                    {!showDetailOnly && (
                      <div className="flex-1 min-w-0 h-full">
                        <TopicsGraphPanel
                            teamId={team.id}
                            onSelectMember={(agentId) => {
                              setMemberSection('overview')
                              setSelectedMemberId(agentId)
                            }}
                            showValidation={showValidation}
                            onValidationToggle={handleValidationToggle}
                            onOpenMemberFile={(_team, _member, fileName) => {
                              if (onNavigateToAgentFiles) {
                                onNavigateToAgentFiles(_member, fileName)
                              }
                            }}
                            className="h-full"
                          />
                      </div>
                    )}

                    {/* Expand button when panel is collapsed */}
                    {isCollapsed && selectedMember && !showDetailOnly && (
                      <button
                        type="button"
                        onClick={expand}
                        className="absolute top-2 right-2 z-10 p-1.5 rounded-lg bg-card border border-border text-muted-foreground hover:text-foreground hover:bg-muted transition-colors shadow-sm"
                        title="Show member details"
                        aria-label="Show member details"
                      >
                        <PanelRightOpen className="h-4 w-4" />
                      </button>
                    )}

                    {/* Resize handle + Right panel: Member detail (conditional) */}
                    {selectedMember && !showDetailOnly && !isCollapsed && (
                      <div
                        onMouseDown={handleResizeStart}
                        className={cn(
                          'flex-shrink-0 w-1.5 cursor-col-resize relative group',
                          'hover:bg-primary/30 transition-colors',
                          isResizing && 'bg-primary/50',
                        )}
                      >
                        <div className="absolute inset-y-0 left-1/2 -translate-x-1/2 w-4 flex items-center justify-center">
                          <GripVertical className="h-4 w-4 text-muted-foreground/50 opacity-0 group-hover:opacity-100 transition-opacity" />
                        </div>
                      </div>
                    )}

                    {/* Right panel: Member detail */}
                    {selectedMember && !isCollapsed && (
                      <div
                        style={detailPanelStyle(detailPanelWidth)}
                        className={cn(
                          'w-[var(--detail-panel-width)] flex-shrink-0 h-full overflow-hidden',
                          !showDetailOnly && 'border-l border-border',
                        )}
                      >
                        <MemberDetailPanel
                          team={team}
                          member={selectedMember}
                          appearance={selectedMemberAppearance}
                          section={memberSection}
                          onSectionChange={setMemberSection}
                          onUpdateMember={onUpdateMember}
                          onRemoveMember={handleRemoveMember}
                          onClose={() => setSelectedMemberId(null)}
                          onCollapse={collapse}
                          onNavigateToAgentFiles={onNavigateToAgentFiles}
                          className="h-full"
                        />
                      </div>
                    )}
                  </div>
                </>
              ) : (
                <TeamCodeView
                  team={team}
                  readOnly
                  onSwitchToGraph={handleSwitchToGraph}
                  className="h-full"
                />
              )}
            </div>
          </Tabs.Content>

          <Tabs.Content
            value="info"
            className="flex-1 min-h-0 min-w-0 max-w-full overflow-x-hidden overflow-y-auto p-4 data-[state=inactive]:hidden"
          >
            <TeamDashboardTab
              team={team}
              onUpdate={onUpdate}
              allAgents={allAgents}
              onNavigateToMemberHeartbeat={handleNavigateToMemberHeartbeat}
              onNavigateToMember={handleNavigateToMember}
              onHealthChange={setTeamHealth}
              onLastActiveChange={setLastActiveAt}
            />
          </Tabs.Content>

          <Tabs.Content
            value="files"
            className="flex-1 min-h-0 min-w-0 max-w-full overflow-x-hidden data-[state=inactive]:hidden"
          >
            <TeamFilesTab
              teamId={team.id}
              showEffortWorkspaces={team.purpose === 'delivery' && team.lifetime === 'finite'}
              highlightRequest={highlightRequest}
              onHighlightHandled={onHighlightHandled}
              className="h-full min-h-0"
            />
          </Tabs.Content>

          <Tabs.Content
            value="prompts"
            className="flex-1 min-h-0 overflow-y-auto p-4 data-[state=inactive]:hidden"
          >
            <TeamPromptMatrixTab
              teamId={team.id}
              onNavigateToMember={handleNavigateToMember}
            />
          </Tabs.Content>

          <Tabs.Content
            value="activity"
            className="flex-1 min-h-0 data-[state=inactive]:hidden"
          >
            <TeamActivityTab
              teamId={team.id}
              members={team.members}
              allAgents={allAgents}
              initialSubTab={initialSubTab}
              onSubTabChange={(subTab) => onSubTabChange?.(subTab)}
              className="h-full min-h-0"
            />
          </Tabs.Content>
        </div>
      </Tabs.Root>

      {/* Member picker modal */}
      {showMemberPicker && (
        <MemberPickerModal
          availableAgents={availableAgents}
          onSelect={(agentId) => void handleAddMember(agentId)}
          onClose={() => setShowMemberPicker(false)}
        />
      )}
    </div>
  )
}
