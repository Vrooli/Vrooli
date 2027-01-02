import { useMemo, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { ArrowLeft } from 'lucide-react'
import { AlertDialog as ConfirmDialog } from '@vrooli/react-component-library/AlertDialog/2'
import { PageFrame } from '../PageFrame'
import { SkillEditorPanel } from '@/components/editor/SkillEditorPanel'
import { useSkillsData } from '@/hooks/useSkillsData'
import { usePromptEditor, type SaveResult } from '@/hooks/usePromptEditor'
import { useEditorStore } from '@/stores/editorStore'
import { useNotifications } from '@/lib/notifications'
import { createHighlightMatch, highlightFromSearchParams } from '@/lib/highlight'
import { routeForEntity, skillDetailPath } from '@/app/routes/route-paths'
import type { Reference } from '@/lib/schemas'
import type { Skill } from '@/types'

export default function SkillDetailPage() {
  const { skillId = '' } = useParams()
  const navigate = useNavigate()
  const [params, setParams] = useSearchParams()
  const toast = useNotifications()
  const [showDeleteDialog, setShowDeleteDialog] = useState(false)
  const creatingSkillDraft = skillId === 'new'
  const requestedModes = useMemo(() => {
    const raw = params.get('modes')
    return raw ? raw.split(',').map(value => value.trim()).filter(Boolean) : []
  }, [params])

  const {
    skills,
    isLoading,
    isError,
    createSkill,
    updateSkills,
    deleteSkill,
  } = useSkillsData()

  const editorSkills = useMemo<Skill[]>(() => {
    if (!creatingSkillDraft) return skills
    return [...skills, {
      id: 'new',
      file: 'new.md',
      name: 'New Skill',
      description: '',
      content: '# New Skill\n\nEnter your skill content here...',
      modes: requestedModes,
      tags: [],
      draft: true,
      folder: 'local',
      createdAt: '',
      updatedAt: '',
      usageCount: 0,
    }]
  }, [creatingSkillDraft, requestedModes, skills])

  const {
    currentSkill,
    formState,
    originalContent,
    updateField,
    validation,
    isDirty,
    dirtyCount,
    saveCurrentSkill,
    saveAllChanges,
    discardCurrentChanges,
    deleteCurrentSkill,
    undo,
    redo,
    canUndo,
    canRedo,
    isSaving,
    isDeleting,
    isLoadingContent,
  } = usePromptEditor({
    skills: editorSkills,
    selectedItemId: skillId || null,
    onSave: updateSkills,
    onDelete: deleteSkill,
  })

  const highlightRequest = useMemo(() => highlightFromSearchParams(params), [params])
  const searchMatches = useMemo(() => {
    if (!highlightRequest || !formState.content) return []
    const match = createHighlightMatch(formState.content, highlightRequest)
    return match ? [match] : []
  }, [highlightRequest, formState.content])
  const availableTags = useMemo(() =>
    [...new Set(skills.flatMap(skill => skill.tags))].sort((a, b) => a.localeCompare(b)), [skills])

  const showSaveResult = (result: SaveResult, all: boolean) => {
    if (result.success && result.savedCount > 0) {
      toast({
        title: all ? 'All changes saved' : 'Skill saved',
        description: result.savedCount === 1 ? 'Your changes have been saved.' : `${result.savedCount} skills saved successfully.`,
      })
    } else if (!result.success) {
      toast({
        title: result.savedCount > 0 ? `Partial save: ${result.savedCount} saved, ${result.failedCount} failed` : 'Save failed',
        description: result.errors.map(entry => entry.message).join('; ') || 'An unknown error occurred',
        variant: 'destructive',
      })
    }
  }

  const handleSave = async () => {
    if (creatingSkillDraft) {
      try {
        const created = await createSkill({
          name: formState.name,
          description: formState.description,
          content: formState.content,
          modes: formState.modes,
          tags: formState.tags,
          icon: formState.icon || undefined,
          draft: formState.draft,
          folder: formState.folder,
        })
        const editorStore = useEditorStore.getState()
        editorStore.movePromptState('new', created.id)
        editorStore.markAsSaved(created.id, created)
        showSaveResult({ success: true, savedCount: 1, failedCount: 0, errors: [], newId: created.id }, false)
        navigate(skillDetailPath(created.id), { replace: true })
      } catch (error) {
        const message = error instanceof Error ? error.message : 'Unknown error'
        showSaveResult({ success: false, savedCount: 0, failedCount: 1, errors: [{ id: 'new', name: 'New Skill', message }] }, false)
      }
      return
    }
    const result = await saveCurrentSkill()
    showSaveResult(result, false)
    if (result.newId) navigate(skillDetailPath(result.newId), { replace: true })
  }

  const handleSaveAll = async () => {
    showSaveResult(await saveAllChanges(), true)
  }

  const handleConfirmDelete = async () => {
    await deleteCurrentSkill()
    setShowDeleteDialog(false)
    navigate('/library', { replace: true })
  }

  const handleNavigateToXRef = (ref: Reference) => {
    const { entityType, entityId } = ref.source
    navigate(routeForEntity(entityType, entityId, {
      hlFile: ref.source.filePath || null,
      hlLine: ref.source.lineNumber,
      hlText: ref.skillId,
    }))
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

  const missingSkill = !isLoading && !currentSkill

  return (
    <PageFrame active="library">
      <div className="pm-worlds-page pm-worlds-page-wide pm-advanced-editor-page">
        <Link className="pm-team-back" to="/library">
          <ArrowLeft size={17} aria-hidden="true" />Library
        </Link>
        <section className="pm-worlds-card pm-worlds-editor-card" aria-label="Skill editor">
          {isLoading && !currentSkill ? (
            <p role="status" className="pm-team-muted-note">Loading skill…</p>
          ) : isError && !currentSkill ? (
            <p className="pm-worlds-error" role="alert">Couldn’t load skills right now.</p>
          ) : missingSkill ? (
            <div className="pm-worlds-empty">
              <strong>Skill not found</strong>
              <p>This skill may have been removed or is unavailable.</p>
            </div>
          ) : (
            <SkillEditorPanel
              currentSkill={currentSkill}
              formState={formState}
              originalContent={originalContent}
              validation={validation}
              allSkills={skills}
              isDirty={isDirty || creatingSkillDraft}
              dirtyCount={dirtyCount}
              onFieldChange={updateField}
              availableTags={availableTags}
              onUndo={undo}
              onRedo={redo}
              canUndo={canUndo}
              canRedo={canRedo}
              onSave={() => void handleSave()}
              onSaveAll={() => void handleSaveAll()}
              onDiscard={discardCurrentChanges}
              onDelete={() => setShowDeleteDialog(true)}
              isSaving={isSaving}
              isDeleting={isDeleting}
              isLoadingContent={isLoadingContent}
              searchMatches={searchMatches}
              scrollToLine={highlightRequest?.line ?? null}
              onScrollToLineHandled={handleHighlightHandled}
              onNavigateToXRef={handleNavigateToXRef}
              onClose={() => navigate('/library')}
              homeView="world"
              onHomeViewChange={(view) => navigate(view === 'graph' ? '/graph' : '/world')}
              className="h-full"
            />
          )}
        </section>
      </div>
      <ConfirmDialog testId="confirm-dialog" busyLabel="Deleting..." closeLabel="Confirmation dialog"
        open={showDeleteDialog}
        onCancel={() => setShowDeleteDialog(false)}
        onConfirm={() => void handleConfirmDelete()}
        title="Delete Skill"
        description={`Are you sure you want to delete "${currentSkill?.name ?? ''}"? This action cannot be undone.`}
        confirmLabel="Delete"
        destructive
        busy={isDeleting}
      />
    </PageFrame>
  )
}
