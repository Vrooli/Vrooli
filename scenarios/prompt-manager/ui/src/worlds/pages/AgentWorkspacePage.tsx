import { useMemo, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { ArrowLeft } from 'lucide-react'
import { AlertDialog as ConfirmDialog } from '@vrooli/react-component-library/AlertDialog/2'
import { PageFrame } from '../PageFrame'
import { AgentEditorPanel } from '@/components/editor/AgentEditorPanel'
import { useAgentData } from '@/hooks/useAgentData'
import { useAgentEditor } from '@/hooks/useAgentEditor'
import { useNotifications } from '@/lib/notifications'
import { highlightFromSearchParams } from '@/lib/highlight'
import type { SaveResult } from '@/types/entityEditorStore'
import { DEFAULT_AGENT_COLORS } from '@/types/agent'
import { agentProfilePath } from '@/app/routes/route-paths'

const agentTabs = new Set(['info', 'files', 'prompt', 'chat'])

export default function AgentWorkspacePage() {
  const { agentId = '' } = useParams()
  const navigate = useNavigate()
  const [params, setParams] = useSearchParams()
  const toast = useNotifications()
  const [confirmDelete, setConfirmDelete] = useState(false)
  const {
    agents,
    isLoading,
    isError,
    createAgent,
    updateAgent,
    deleteAgent,
  } = useAgentData()
  const {
    currentAgent,
    formState,
    updateField,
    updateFields,
    renameFileOrderPath,
    validation,
    isDirty,
    dirtyCount,
    undo,
    redo,
    canUndo,
    canRedo,
    saveCurrentAgent,
    saveAllChanges,
    discardCurrentChanges,
    deleteCurrentAgent,
    isSaving,
    isDeleting,
  } = useAgentEditor({
    agents,
    selectedAgentId: agentId || null,
    onSave: updateAgent,
    onDelete: deleteAgent,
  })
  const highlightRequest = useMemo(() => highlightFromSearchParams(params), [params])
  const requestedTab = params.get('tab')
  const initialTab = requestedTab && agentTabs.has(requestedTab) ? requestedTab : undefined
  const initialTeamId = params.get('teamId') ?? undefined

  const showSaveResult = (result: SaveResult, all: boolean) => {
    if (result.success && result.savedCount > 0) {
      toast({
        title: all ? 'All changes saved' : 'Agent saved',
        description: result.savedCount === 1 ? 'Your changes have been saved.' : `${result.savedCount} agents saved successfully.`,
      })
    } else if (!result.success) {
      toast({
        title: 'Save failed',
        description: result.errors.map(entry => entry.message).join('; ') || 'An unknown error occurred',
        variant: 'destructive',
      })
    }
  }

  const handleSave = async () => {
    showSaveResult(await saveCurrentAgent(), false)
  }

  const handleSaveAll = async () => {
    showSaveResult(await saveAllChanges(), true)
  }

  const handleDuplicate = async () => {
    if (!currentAgent) return
    try {
      const created = await createAgent({
        displayName: `${currentAgent.displayName} (Copy)`,
        description: currentAgent.description,
        appearance: currentAgent.appearance ?? {
          body: DEFAULT_AGENT_COLORS.body,
          head: DEFAULT_AGENT_COLORS.head,
          accent: DEFAULT_AGENT_COLORS.accent,
        },
        capabilities: currentAgent.capabilities ?? undefined,
        connectors: currentAgent.connectors,
        defaultProfileRef: currentAgent.defaultProfileRef ?? undefined,
        heartbeat: currentAgent.heartbeat ?? undefined,
        tags: [...currentAgent.tags],
        fileOrder: [...currentAgent.fileOrder],
      })
      navigate(`/agents/${encodeURIComponent(created.id)}`)
    } catch (error) {
      toast({
        title: 'Duplicate failed',
        description: error instanceof Error ? error.message : 'Unable to duplicate agent. Try again.',
        variant: 'destructive',
      })
    }
  }

  const handleConfirmDelete = async () => {
    try {
      await deleteCurrentAgent()
      setConfirmDelete(false)
      navigate('/profile', { replace: true })
    } catch (error) {
      toast({
        title: 'Delete failed',
        description: error instanceof Error ? error.message : 'Unable to delete agent. Try again.',
        variant: 'destructive',
      })
      setConfirmDelete(false)
    }
  }

  const handleHighlightHandled = () => {
    setParams(previous => {
      const next = new URLSearchParams(previous)
      next.delete('hlFile')
      next.delete('hlLine')
      next.delete('hlText')
      return next
    }, { replace: true })
  }

  const closeToProfile = () => navigate(agentProfilePath(agentId || currentAgent?.id || ''))

  return (
    <PageFrame active="profile">
      <div className="pm-worlds-page pm-worlds-page-wide pm-advanced-editor-page">
        <Link className="pm-team-back" to={agentId ? agentProfilePath(agentId) : '/profile'}>
          <ArrowLeft size={17} aria-hidden="true" />Agent profile
        </Link>
        <section className="pm-worlds-card pm-worlds-editor-card" aria-label="Agent workspace">
          {isLoading && !currentAgent ? (
            <p role="status" className="pm-team-muted-note">Loading agent…</p>
          ) : isError && !currentAgent ? (
            <p className="pm-worlds-error" role="alert">Couldn’t load this agent.</p>
          ) : !currentAgent ? (
            <div className="pm-worlds-empty">
              <strong>Agent not found</strong>
              <p>This agent may have been removed or is unavailable.</p>
            </div>
          ) : (
            <AgentEditorPanel
              agent={currentAgent}
              formState={formState}
              updateField={updateField}
              updateFields={updateFields}
              renameFileOrderPath={renameFileOrderPath}
              validation={validation}
              isDirty={isDirty}
              dirtyCount={dirtyCount}
              onUndo={undo}
              onRedo={redo}
              canUndo={canUndo}
              canRedo={canRedo}
              onSave={() => void handleSave()}
              onSaveAll={() => void handleSaveAll()}
              onDiscard={discardCurrentChanges}
              onDelete={() => setConfirmDelete(true)}
              onDuplicate={() => void handleDuplicate()}
              onClose={closeToProfile}
              isSaving={isSaving}
              isDeleting={isDeleting}
              highlightRequest={highlightRequest}
              onHighlightHandled={handleHighlightHandled}
              initialTab={initialTab}
              initialTeamId={initialTeamId}
              enableChat
              className="h-full"
            />
          )}
        </section>
      </div>
      <ConfirmDialog testId="confirm-dialog" busyLabel="Deleting..." closeLabel="Confirmation dialog"
        open={confirmDelete}
        onCancel={() => setConfirmDelete(false)}
        onConfirm={() => void handleConfirmDelete()}
        title="Delete Agent"
        description={`Are you sure you want to delete "${currentAgent?.displayName ?? ''}"? This action cannot be undone.`}
        confirmLabel="Delete"
        destructive
        busy={isDeleting}
      />
    </PageFrame>
  )
}
