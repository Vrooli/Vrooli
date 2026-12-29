/**
 * AgentEditorPanel - Full-panel editor for agents.
 *
 * Similar to SkillEditorPanel, provides a comprehensive editing interface for agents.
 * Uses centralized form state through useAgentEditor hook.
 *
 * Features:
 * - Header with close button, color badge, editable name, and status toggle
 * - Expandable description
 * - Tabbed interface: Files, Info, Prompt
 * - Dirty tracking with save/discard buttons
 * - Undo/redo support
 */

import { useState } from 'react'
import * as Tabs from '@radix-ui/react-tabs'
import { Menu, X, Folder, User, Info, ChevronDown, ChevronUp, MoreHorizontal, Copy, Trash2, Eye, Circle, MessageSquare, Save } from 'lucide-react'
import { TabList, TabTrigger } from '../shared/TabTrigger'
import { cn, compactIdentityLabel } from '@/lib/utils'
import type { Agent } from '@/types/agent'
import type { NormalizedAgentFormState } from '@/stores/agentEditorStore'
import type { ValidationResult } from '@/types/entityEditorStore'
import { useMediaQuery } from '@vrooli/react-component-library/useMediaQuery/1';
import { InlineEditableText } from '../shared/InlineEditableText'
import { ExpandableDescription } from '../shared/ExpandableDescription'
import { selectors } from '@/constants/selectors'

import type { HighlightRequest } from '@/lib/highlight'
import { InfoTab, FilesTab, PromptTab } from './tabs'
import { AgentColorBadge } from '../shared/AgentColorBadge'
import { ToolbarDropdown, DropdownItem } from './ToolbarDropdown'
import { AgentChatTab } from '../chat/AgentChatTab'
import { MemberChatContextSelector } from '../chat/MemberChatContextSelector'
import { useAgentPersonaChoices } from '../chat/useAgentPersonaChoices'
import type { ConversationIdentity, SessionStorage } from '../chat/conversationSession'

interface AgentEditorPanelProps {
  /** Current agent being edited (for read-only metadata) */
  agent: Agent | null
  /** Form state from the editor store */
  formState: NormalizedAgentFormState
  /** Update a single field */
  updateField: <K extends keyof NormalizedAgentFormState>(field: K, value: NormalizedAgentFormState[K]) => void
  /** Update multiple fields at once */
  updateFields: (updates: Partial<NormalizedAgentFormState>) => void
  /** Sync file order on rename */
  renameFileOrderPath: (fromPath: string, toPath: string, isDir: boolean) => void
  /** Validation result */
  validation: ValidationResult
  /** Whether the form has unsaved changes */
  isDirty: boolean
  /** Count of dirty entities */
  dirtyCount: number
  /** Undo last change */
  onUndo: () => void
  /** Redo last undone change */
  onRedo: () => void
  /** Whether undo is available */
  canUndo: boolean
  /** Whether redo is available */
  canRedo: boolean
  /** Save current agent */
  onSave: () => void
  /** Save all dirty agents */
  onSaveAll: () => void
  /** Discard current changes */
  onDiscard: () => void
  /** Delete current agent */
  onDelete: () => void
  /** Duplicate current agent */
  onDuplicate: () => void
  /** Callback to close the editor */
  onClose: () => void
  /** Optional callback to open sidebar (used on mobile) */
  onOpenSidebar?: () => void
  /** Whether the agent is being saved */
  isSaving?: boolean
  /** Whether the agent is being deleted */
  isDeleting?: boolean
  /** Cross-reference highlight request */
  highlightRequest?: HighlightRequest | null
  /** Called after highlight is applied (clears URL params) */
  onHighlightHandled?: () => void
  /** Tab to open initially (e.g. 'prompt' from context menu) */
  initialTab?: string
  initialTeamId?: string
  /** Mount the persona conversation surface as a Chat tab (agent-page chat) */
  enableChat?: boolean
  /** Optional storage override for chat session tests */
  chatStorage?: SessionStorage
  /** Additional class names */
  className?: string
}

/** Status options for agents */
const STATUS_OPTIONS = ['active', 'inactive', 'suspended'] as const

/**
 * Agent editor panel component.
 */
export function AgentEditorPanel(props: AgentEditorPanelProps) {
  return <AgentEditor key={JSON.stringify([props.agent?.id,props.initialTab,props.initialTeamId])} {...props} />
}

function AgentEditor({
  agent,
  formState,
  updateField,
  updateFields,
  renameFileOrderPath,
  validation,
  isDirty,
  dirtyCount,
  onUndo,
  onRedo,
  canUndo,
  canRedo,
  onSave,
  onSaveAll,
  onDiscard,
  onDelete,
  onDuplicate,
  onClose,
  onOpenSidebar,
  isSaving = false,
  isDeleting = false,
  highlightRequest,
  onHighlightHandled,
  initialTab,
  initialTeamId,
  enableChat = false,
  chatStorage,
  className,
}: AgentEditorPanelProps) {
  // Active tab state
  const [activeTab, setActiveTab] = useState(initialTab ?? 'info')
  const isCompactHeader = useMediaQuery("(max-width: 389px)")

  // Shared persona context: one selection drives both the agent-page chat and
  // the prompt preview, so the preview always matches the selected conversation.
  const [identity, setIdentity] = useState<ConversationIdentity>(() => ({
    agentId: agent?.id ?? '',
    teamId: initialTeamId,
  }))

  const personaChoices = useAgentPersonaChoices(agent?.id ?? '')
  const pageAgentChoices = personaChoices.agents.filter((choice) => choice.id === agent?.id)
  const pageMemberships = personaChoices.memberships.filter(
    (membership) => membership.agentId === agent?.id,
  )
  const showSharedContext = enableChat && (activeTab === 'prompt' || activeTab === 'chat')
  const sharedContextProps = enableChat
    ? {
        selectedTeamId: identity.teamId,
        onSelectedTeamIdChange: (teamId: string | undefined) =>
          setIdentity({ agentId: agent?.id ?? '', teamId }),
      }
    : {}

  const missingTeam = identity.teamId && !pageMemberships.some(m => m.teamId === identity.teamId)
  const unavailableContext = <p role="status" className="p-4">Couldn’t verify this team. Choose another context or
    <button className="ml-1 underline" onClick={() => setIdentity({ agentId: agent?.id ?? '' })}>use the base agent</button>.
  </p>

  // Description expanded state
  const [isDescriptionExpanded, setIsDescriptionExpanded] = useState(false)
  const isMobileSidebarToggle = Boolean(onOpenSidebar)

  // Empty state when no agent selected
  if (!agent) {
    return (
      <div className={cn('h-full flex items-center justify-center', className)}>
        <div className="text-center">
          <User className="h-16 w-16 mx-auto mb-4 text-muted-foreground/50" />
          <h3 className="text-lg font-medium text-muted-foreground">No Agent Selected</h3>
          <p className="text-sm text-muted-foreground/70 max-w-xs mx-auto mt-2">
            Select an agent from the list to view and edit their details.
          </p>
        </div>
      </div>
    )
  }

  return (
    <div className={cn('h-full flex flex-col bg-card/50', className)}>
      {/* Header */}
      <div
        className="flex-shrink-0 space-y-1.5 border-b border-border px-3 py-2 sm:space-y-2 sm:px-4 sm:py-3"
        data-testid={selectors.agentEditor.header}
      >
        {/* Row 1: Close, Name, Status */}
        <div className="flex items-center gap-2 min-w-0">
          {/* Close button */}
          <button
            type="button"
            onClick={onOpenSidebar ?? onClose}
            className="h-9 w-9 flex items-center justify-center rounded-lg hover:bg-muted text-muted-foreground hover:text-foreground transition-colors flex-shrink-0"
            aria-label={isMobileSidebarToggle ? 'Open sidebar' : 'Close editor'}
            title={isMobileSidebarToggle ? 'Open sidebar' : 'Close (Esc)'}
          >
            {isMobileSidebarToggle ? <Menu className="h-5 w-5" /> : <X className="h-5 w-5" />}
          </button>

          {/* Agent color badge - uses form state */}
          <AgentColorBadge appearance={formState.appearance} size="sm" />

          {/* Editable name - uses form state */}
          <div className="flex-1 min-w-0">
            <InlineEditableText
              value={formState.displayName}
              onChange={(value) => updateField('displayName', value)}
              placeholder="Agent name"
              displayValue={isCompactHeader ? compactIdentityLabel(formState.displayName) : formState.displayName}
              className="max-w-[min(48vw,22rem)] overflow-hidden text-base font-semibold leading-tight line-clamp-1 sm:max-w-none sm:text-lg sm:line-clamp-2"
              error={validation.errors.displayName}
            />
          </div>

          {/* Status toggle - uses form state */}
          <AgentStatusToggle
            status={formState.status}
            onChange={(status) => updateField('status', status as 'active' | 'inactive' | 'suspended')}
            disabled={isSaving}
            className="max-[389px]:hidden"
          />

          {/* Unsaved indicator */}
          {isDirty && (
            <div className="hidden min-[390px]:flex items-center gap-1.5 px-2.5 py-1 bg-app-warning/20 text-app-warning rounded-md text-xs font-medium flex-shrink-0">
              Unsaved
            </div>
          )}

          {/* Actions menu */}
          <ToolbarDropdown
            icon={<MoreHorizontal className="h-4 w-4" />}
            label="Agent actions"
            showChevron={false}
            align="right"
            className="h-9 w-9 p-0 rounded-lg"
          >
            {isCompactHeader && (
              <>
                <DropdownItem
                  onClick={() => updateField('status', 'active')}
                  isActive={formState.status === 'active'}
                  disabled={isSaving}
                  icon={<Circle className="h-4 w-4" />}
                  label="Status: Active"
                />
                <DropdownItem
                  onClick={() => updateField('status', 'inactive')}
                  isActive={formState.status === 'inactive'}
                  disabled={isSaving}
                  icon={<Circle className="h-4 w-4" />}
                  label="Status: Inactive"
                />
                <DropdownItem
                  onClick={() => updateField('status', 'suspended')}
                  isActive={formState.status === 'suspended'}
                  disabled={isSaving}
                  icon={<Circle className="h-4 w-4" />}
                  label="Status: Suspended"
                />
              </>
            )}
            <DropdownItem
              onClick={onSaveAll}
              disabled={isSaving || !isDirty || dirtyCount < 1}
              icon={<Save className="h-4 w-4" />}
              label={dirtyCount > 1 ? `Save all changes (${dirtyCount})` : 'Save changes'}
            />
            <DropdownItem
              onClick={onDuplicate}
              disabled={isSaving || isDeleting}
              icon={<Copy className="h-4 w-4" />}
              label="Duplicate agent"
            />
            <DropdownItem
              onClick={onDelete}
              disabled={isDeleting}
              icon={<Trash2 className="h-4 w-4 text-destructive" />}
              label={isDeleting ? 'Deleting...' : 'Delete agent'}
            />
          </ToolbarDropdown>
        </div>

        {/* Row 2: Expandable description */}
        <div className="flex min-w-0 items-center gap-1.5 sm:items-start sm:gap-2">
          <button
            type="button"
            onClick={() => setIsDescriptionExpanded(!isDescriptionExpanded)}
            aria-expanded={isDescriptionExpanded}
            aria-label={isDescriptionExpanded ? 'Hide agent description' : 'Show full agent description'}
            className="flex shrink-0 items-center gap-1 rounded px-1 py-1 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
          >
            {isDescriptionExpanded ? (
              <ChevronUp className="h-4 w-4" />
            ) : (
              <ChevronDown className="h-4 w-4" />
            )}
          </button>
          {isDescriptionExpanded ? (
            <ExpandableDescription
              value={formState.description}
              onChange={(value) => updateField('description', value)}
              placeholder="Add a description..."
              className="flex-1"
            />
          ) : (
            <>
              <span className="shrink-0 text-[10px] font-semibold uppercase tracking-[0.12em] text-muted-foreground sm:hidden">About</span>
              <p className="min-w-0 flex-1 break-words text-xs text-muted-foreground line-clamp-2 sm:text-sm sm:line-clamp-2" title={formState.description || undefined}>
                {formState.description || 'No description'}
              </p>
            </>
          )}
        </div>
      </div>

      {/* Tabs */}
      <Tabs.Root
        value={activeTab}
        onValueChange={setActiveTab}
        className="flex-1 flex flex-col min-h-0"
      >
        {/* Tab List */}
        <TabList>
          <TabTrigger value="info" icon={<Info className="h-4 w-4" />} label="Info" />
          <TabTrigger value="files" icon={<Folder className="h-4 w-4" />} label="Files" />
          <TabTrigger value="prompt" icon={<Eye className="h-4 w-4" />} label="Prompt" />
          {enableChat && (
            <TabTrigger value="chat" icon={<MessageSquare className="h-4 w-4" />} label="Chat" />
          )}
        </TabList>

        {/* Shared persona context for the prompt preview and chat */}
        {showSharedContext && (
          <div
            className="flex-shrink-0 border-b border-border px-4 py-3"
            data-testid={selectors.agentEditor.sharedContext}
          >
            <MemberChatContextSelector
              agents={pageAgentChoices}
              memberships={pageMemberships}
              value={identity}
              onChange={setIdentity}
            />
          </div>
        )}

        {/* Tab Content */}
        <div className="flex-1 overflow-y-auto">
          <Tabs.Content value="files" className="h-full">
            <FilesTab
              agentId={agent.id}
              agentDir={agent.agentDir ?? undefined}
              formState={formState}
              updateField={updateField}
              updateFields={updateFields}
              renameFileOrderPath={renameFileOrderPath}
              isDirty={isDirty}
              dirtyCount={dirtyCount}
              onUndo={onUndo}
              onRedo={onRedo}
              canUndo={canUndo}
              canRedo={canRedo}
              onSave={onSave}
              onDiscard={onDiscard}
              isSaving={isSaving}
              isValid={validation.valid}
              highlightRequest={highlightRequest}
              onHighlightHandled={onHighlightHandled}
            />
          </Tabs.Content>

          <Tabs.Content value="info" className="h-full p-4">
            <InfoTab agent={agent} />
          </Tabs.Content>

          <Tabs.Content value="prompt" className="h-full p-4">
            {missingTeam ? unavailableContext : <PromptTab
              key={JSON.stringify([identity.agentId,identity.teamId])}
              agent={agent}
              hasUnsavedChanges={isDirty}
              onNavigateToFile={() => setActiveTab('files')}
              {...sharedContextProps}
            />}
          </Tabs.Content>

          {enableChat && (
            <Tabs.Content value="chat" className="h-full">
              {missingTeam ? unavailableContext : <AgentChatTab
                agentId={agent.id}
                identity={identity}
                onIdentityChange={setIdentity}
                showContextSelector={false}
                storage={chatStorage}
                className="h-full p-4"
              />}
            </Tabs.Content>
          )}
        </div>
      </Tabs.Root>
    </div>
  )
}


/**
 * Agent status toggle component.
 */
interface AgentStatusToggleProps {
  status: string
  onChange: (status: string) => void
  disabled?: boolean
  className?: string
}

function AgentStatusToggle({ status, onChange, disabled, className }: AgentStatusToggleProps) {
  const statusColors: Record<string, string> = {
    active: 'bg-app-success/20 text-app-success border-app-success/30',
    inactive: 'bg-app-surface/20 text-app-muted-foreground border-app-border/30',
    suspended: 'bg-app-warning/20 text-app-warning border-app-warning/30',
  }

  return (
    <select
      value={status}
      onChange={(e) => onChange(e.target.value)}
      disabled={disabled}
      className={cn(
        'px-2 py-1 text-xs font-medium rounded-full border cursor-pointer',
        'focus:outline-none focus:ring-2 focus:ring-primary',
        statusColors[status] ?? statusColors.inactive,
        disabled && 'opacity-50 cursor-not-allowed',
        className
      )}
    >
      {STATUS_OPTIONS.map((opt) => (
        <option key={opt} value={opt}>
          {opt.charAt(0).toUpperCase() + opt.slice(1)}
        </option>
      ))}
    </select>
  )
}
