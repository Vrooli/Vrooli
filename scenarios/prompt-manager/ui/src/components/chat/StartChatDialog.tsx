/**
 * StartChatDialog - Two-phase modal for launching skill-scoped agent chat.
 *
 * This is the skill-context entrypoint, not the persona conversation path.
 * Persona conversations (agent or agent-as-team-member) use
 * MemberConversationPanel + useMemberConversation, which own durable identity
 * and reload recovery. This dialog reuses the same per-turn request identity so
 * a retried continuation is at most once, but it does not claim the persona
 * identity contract.
 *
 * Phase 1 (Configure): User writes a message, selects skills for context.
 * Phase 2 (Active): Shows ChatPanel with live conversation.
 */

import { useState, useEffect, useRef, useCallback } from 'react'
import { Search } from 'lucide-react'
import { OverlayActionBar, type OverlayActionList } from '@vrooli/react-component-library/OverlayActionBar/1'
import { cn } from '@/lib/utils'
import { Dialog } from '@vrooli/react-component-library/Dialog/1'
import { ChatPanel } from './ChatPanel'
import { getSkill } from '@/services/skillService'
import {
  createTask,
  createRun,
  getRunDetails,
  getRunEvents,
  continueRun,
  newConversationRequestId,
  type RunDetails,
  type RunEvent,
} from '@/services/heartbeatService'
import type { Skill } from '@/types'

interface StartChatDialogProps {
  isOpen: boolean
  onClose: () => void
  initialSkill: Skill
  allSkills: Skill[]
}

type Phase = 'configure' | 'active'

export function StartChatDialog({ isOpen, onClose, initialSkill, allSkills }: StartChatDialogProps) {
  const [phase, setPhase] = useState<Phase>('configure')
  const [message, setMessage] = useState('')
  const [selectedSkillIds, setSelectedSkillIds] = useState<Set<string>>(new Set([initialSkill.id]))
  const [skillFilter, setSkillFilter] = useState('')
  const [isLaunching, setIsLaunching] = useState(false)
  const [launchError, setLaunchError] = useState<string | null>(null)

  // Active phase state
  const [run, setRun] = useState<RunDetails | null>(null)
  const [events, setEvents] = useState<RunEvent[]>([])
  const maxSequenceRef = useRef(-1)
  const pendingTurnRequestRef = useRef<string | null>(null)
  const eventPollRef = useRef<ReturnType<typeof setInterval> | null>(null)
  const runPollRef = useRef<ReturnType<typeof setInterval> | null>(null)

  // Reset state when dialog opens
  useEffect(() => {
    if (isOpen) {
      setPhase('configure')
      setMessage('')
      setSelectedSkillIds(new Set([initialSkill.id]))
      setSkillFilter('')
      setIsLaunching(false)
      setLaunchError(null)
      setRun(null)
      setEvents([])
      maxSequenceRef.current = -1
      pendingTurnRequestRef.current = null
    }
  }, [isOpen, initialSkill.id])

  // Clean up polling on unmount/close
  useEffect(() => {
    return () => {
      if (eventPollRef.current) clearInterval(eventPollRef.current)
      if (runPollRef.current) clearInterval(runPollRef.current)
    }
  }, [])

  const isTerminal = (status: string) =>
    ['completed', 'failed', 'cancelled', 'error'].includes(status)

  const startPolling = useCallback((runId: string) => {
    // Poll events every 2s
    const pollEvents = async () => {
      try {
        const newEvents = await getRunEvents(runId, {
          afterSequence: maxSequenceRef.current,
        })
        if (newEvents.length > 0) {
          setEvents((prev) => [...prev, ...newEvents])
          maxSequenceRef.current = Math.max(
            maxSequenceRef.current,
            ...newEvents.map((e) => e.sequence),
          )
        }
      } catch {
        // Silently handle polling errors
      }
    }

    // Poll run details every 5s
    const pollRun = async () => {
      try {
        const details = await getRunDetails(runId)
        setRun(details)
        if (isTerminal(details.status)) {
          if (eventPollRef.current) clearInterval(eventPollRef.current)
          if (runPollRef.current) clearInterval(runPollRef.current)
          // One final event fetch
          void pollEvents()
        }
      } catch {
        // Silently handle polling errors
      }
    }

    // Initial fetches
    void pollEvents()
    void pollRun()

    eventPollRef.current = setInterval(() => void pollEvents(), 2000)
    runPollRef.current = setInterval(() => void pollRun(), 5000)
  }, [])

  const handleStartChat = async () => {
    const trimmed = message.trim()
    if (!trimmed) return

    setIsLaunching(true)
    setLaunchError(null)

    try {
      // 1. Fetch full content for selected skills
      const skillContents: string[] = []
      for (const skillId of selectedSkillIds) {
        const skill = await getSkill(skillId)
        if (skill?.content) {
          skillContents.push(`## Skill: ${skill.name}\n\n${skill.content}`)
        }
      }

      // 2. Build task description
      let description = trimmed
      if (skillContents.length > 0) {
        description += '\n\n---\n\n# Context (Skills)\n\n' + skillContents.join('\n\n---\n\n')
      }

      // 3. Create task
      const task = await createTask({
        title: trimmed.slice(0, 100) + (trimmed.length > 100 ? '...' : ''),
        description,
        scopePath: '.',
      })

      // 4. Create run
      const newRun = await createRun({ taskId: task.id })
      setRun(newRun)
      setPhase('active')

      // 5. Start polling
      startPolling(newRun.id)
    } catch (err) {
      setLaunchError(err instanceof Error ? err.message : 'Failed to start chat')
    } finally {
      setIsLaunching(false)
    }
  }

  const handleContinue = async (msg: string) => {
    if (!run) return false
    // Reuse one id per logical turn so a retried send is at most once; clear it
    // only after the owner accepted the turn.
    const requestId = pendingTurnRequestRef.current ?? newConversationRequestId()
    pendingTurnRequestRef.current = requestId
    await continueRun(run.id, msg, { requestId })
    pendingTurnRequestRef.current = null
    return true
  }

  const handleClose = () => {
    if (eventPollRef.current) clearInterval(eventPollRef.current)
    if (runPollRef.current) clearInterval(runPollRef.current)
    onClose()
  }

  const toggleSkill = (id: string) => {
    setSelectedSkillIds((prev) => {
      const next = new Set(prev)
      if (next.has(id)) {
        next.delete(id)
      } else {
        next.add(id)
      }
      return next
    })
  }

  const filteredSkills = allSkills.filter((s) => {
    if (!skillFilter) return true
    const lower = skillFilter.toLowerCase()
    return s.name.toLowerCase().includes(lower) || s.description.toLowerCase().includes(lower)
  })
  const configureActions = [
    { id: 'start-chat', label: isLaunching ? 'Starting...' : 'Start Chat', onSelect: () => void handleStartChat(), disabled: !message.trim() || isLaunching, primary: true },
    { id: 'cancel', label: 'Cancel', onSelect: handleClose },
  ] satisfies OverlayActionList

  return (
    <Dialog
      open={isOpen}
      onClose={() => { if (!isLaunching) handleClose() }}
      title={phase === 'configure' ? 'Start Agent Chat' : 'Agent Chat'}
      panelClassName={`max-w-2xl ${phase === 'active' ? 'flex flex-col h-[80vh]' : ''}`}
      testId="prompt-manager-dialog"
      closeLabel="Close dialog"
    >
      {phase === 'configure' ? (
        <div className="space-y-4">
          {/* Message input */}
          <div>
            <label className="block text-sm font-medium text-app-muted-foreground mb-1">
              Message
            </label>
            <textarea
              value={message}
              onChange={(e) => setMessage(e.target.value)}
              placeholder="What would you like to discuss?"
              rows={3}
              className={cn(
                'w-full rounded-lg border border-white/10 bg-app-surface px-3 py-2 text-sm text-white',
                'placeholder:text-app-muted-foreground focus:outline-none focus:ring-2 focus:ring-primary',
              )}
              autoFocus
            />
          </div>

          {/* Skill selector */}
          <div>
            <label className="block text-sm font-medium text-app-muted-foreground mb-1">
              Skills for context ({selectedSkillIds.size} selected)
            </label>
            <div className="relative mb-2">
              <Search className="absolute left-3 top-1/2 -translate-y-1/2 h-4 w-4 text-app-muted-foreground" />
              <input
                type="text"
                value={skillFilter}
                onChange={(e) => setSkillFilter(e.target.value)}
                placeholder="Filter skills..."
                className={cn(
                  'w-full rounded-lg border border-white/10 bg-app-surface pl-9 pr-3 py-2 text-sm text-white',
                  'placeholder:text-app-muted-foreground focus:outline-none focus:ring-2 focus:ring-primary',
                )}
              />
            </div>
            <div className="max-h-48 overflow-y-auto space-y-1 rounded-lg border border-white/10 bg-app-surface/50 p-2">
              {filteredSkills.map((skill) => (
                <label
                  key={skill.id}
                  className={cn(
                    'flex items-center gap-2 px-2 py-1.5 rounded cursor-pointer hover:bg-white/5',
                    selectedSkillIds.has(skill.id) && 'bg-primary/10',
                  )}
                >
                  <input
                    type="checkbox"
                    checked={selectedSkillIds.has(skill.id)}
                    onChange={() => toggleSkill(skill.id)}
                    className="rounded border-white/20"
                  />
                  <span className="text-sm text-app-muted-foreground truncate">{skill.name}</span>
                  {skill.id === initialSkill.id && (
                    <span className="text-xs text-primary ml-auto flex-shrink-0">current</span>
                  )}
                </label>
              ))}
              {filteredSkills.length === 0 && (
                <p className="text-sm text-app-muted-foreground text-center py-2">No skills match filter</p>
              )}
            </div>
          </div>

          {/* Error */}
          {launchError && (
            <div className="px-3 py-2 bg-destructive/20 text-destructive text-sm rounded-lg">
              {launchError}
            </div>
          )}

          {/* Actions */}
          <OverlayActionBar actions={configureActions} className="prompt-overlay-actions--secondary-left" />
        </div>
      ) : (
        <div className="flex-1 overflow-hidden -m-6">
          <ChatPanel
            run={run}
            events={events}
            eventsLoading={false}
            onContinue={handleContinue}
          />
        </div>
      )}
    </Dialog>
  )
}
