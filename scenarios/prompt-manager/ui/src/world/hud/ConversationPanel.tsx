import { previewConversation } from '@/lib/api/heartbeat'
import { useLocalProfile } from '../../components/account/localProfile'
import { useEffect, useLayoutEffect, useSyncExternalStore, type ReactNode } from 'react'
import { ConversationHandoff } from '@/components/chat/ConversationHandoff'
import { ChatPanel } from '@/components/chat/ChatPanel'
import { conversationKey, pendingWorldTurn, type ConversationMember, type WorldConversations } from '../data/conversations'

export function ConversationPanel({ member, conversations, preview, onClose, onReport, obscured, docked = false, agentMeta, instanceLabel, headerActions, stampActions, composerActions }: {
  onReport?: () => void; obscured?: boolean
  docked?: boolean; member: ConversationMember; conversations: WorldConversations; preview: boolean; onClose: () => void
  agentMeta?: string; instanceLabel?: string; headerActions?: ReactNode; stampActions?: ReactNode; composerActions?: ReactNode
}) {
  const { profile } = useLocalProfile()
  const snapshot = useSyncExternalStore(conversations.subscribe, conversations.getSnapshot)
  const key = conversationKey(member)
  const conversation = preview ? undefined : snapshot[key]
  const { id, teamId, name } = member
  useLayoutEffect(() => {
    if (!preview) conversations.open({ id, teamId, name })
  }, [conversations, preview, id, teamId, name])
  useEffect(() => {
    if (preview || obscured) return
    const read = () => { if (document.visibilityState === 'visible') conversations.read(key) }
    read()
    document.addEventListener('visibilitychange', read)
    return () => document.removeEventListener('visibilitychange', read)
  }, [conversation?.after, key, conversations, preview, obscured])

  const send = async (message: string, reviewedProfileSnapshot?: string) => {
    if (preview || conversation?.sending) return false
    try {
      await conversations.send(member, message, reviewedProfileSnapshot)
      return true
    } catch (error) {
      if (conversations.getSnapshot()[key]?.error || conversations.getSnapshot()[key]?.unavailable) return false
      throw error
    }
  }

  const handoff = conversation?.run && <ConversationHandoff key={conversation.run.id} runId={conversation.run.id}
    agentId={member.id} teamId={member.teamId} firstRequestId={conversation.requestId} />

  return (
    <section aria-label={`Conversation with ${member.name}`} data-testid="world-conversation"
      className={docked ? "flex h-full w-full flex-col" : "flex h-[min(64dvh,460px)] w-[min(320px,85vw)] flex-col overflow-hidden rounded-2xl border border-border bg-background text-foreground shadow-xl"}
      onFocus={() => { if (document.pointerLockElement) document.exitPointerLock() }}
      onPointerDown={event => { event.stopPropagation(); if (document.pointerLockElement) document.exitPointerLock() }}
      onClick={event => event.stopPropagation()} onWheel={event => event.stopPropagation()}
      onKeyDown={event => { event.stopPropagation(); if (event.key === 'Escape') { event.preventDefault(); onClose() } }}>
      {preview && !docked && <header className="flex items-center justify-between border-b px-3">
        <strong className="truncate text-sm">{member.name}</strong>
        <button type="button" aria-label="Close conversation" onClick={onClose} className="h-11 w-11">×</button>
      </header>}
      {preview ? <p className="p-3 text-sm">Preview agent. Open the live world to send messages.</p> : <>
        {conversation?.error && <p role="alert" className="p-2 text-sm text-destructive">{conversation.error}</p>}
        <div className="min-h-0 flex-1">
          <ChatPanel teamId={member.teamId} previewStart={previewConversation} draftIdentity={key} onClose={docked ? undefined : onClose} key={JSON.stringify([profile?.scope, key])} agentId={member.id} agentName={member.name} agentMeta={agentMeta} instanceLabel={instanceLabel} headerActions={headerActions} stampActions={stampActions} composerActions={composerActions} onReport={onReport} threadTitle={conversation?.run ? conversation.title : undefined} run={conversation?.run ?? null}
            handoff={handoff}
            check={conversation?.unavailable ? {
              recheck: () => void conversations.recheck(key),
              forget: conversation.pendingTurn ? undefined : () => conversations.forget(key),
            } : undefined}
            events={conversation?.messages ?? []} activity={conversation?.activity} eventsLoading={Boolean(conversation?.runId && !conversation.run)}
            greeting={!conversation ? `Hi, I’m ${member.name}. What would you like to work on?` : undefined}
            stale={Boolean(conversation?.error && !pendingWorldTurn(conversation))}
            firstMessage={conversation?.run ? conversation.firstMessage : undefined}
            pendingMessage={pendingWorldTurn(conversation)?.message}
            canStart={!conversation?.runId} onStart={send} onContinue={send} />
        </div>
        {!docked && conversation?.run && conversation.runId && <a href={`/runs/${encodeURIComponent(conversation.runId)}`} className="p-2 text-center text-xs underline">Open full conversation</a>}
      </>}
    </section>
  )
}
