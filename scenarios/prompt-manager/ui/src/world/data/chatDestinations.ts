import type { WorldRoster } from './roster'
import { conversationKey, type ConversationMember } from './conversations'

export function chatDestinations({ teams, agents }: WorldRoster) {
  const people = new Map(agents.filter(a => a.memberType !== 'contractor').map(a => [a.id, a]))
  const destinations = new Map<string, { member: ConversationMember; team: string }>()
  function add(member: ConversationMember, team: string) {
    destinations.set(conversationKey(member), { member, team })
  }
  const assigned = new Set<string>()
  for (const team of teams) {
    for (const id of team.memberIds) {
      const agent = people.get(id)
      if (!agent) continue
      assigned.add(id)
      add({ id, teamId: team.id, name: agent.name }, team.name)
    }
  }
  for (const { id, name } of people.values()) {
    if (!assigned.has(id)) add({ id, name }, 'Independent agent')
  }
  return destinations
}


/** Use only the verified transcript projection. Never index raw events,
 * saved launch text, draft content or an unconfirmed turn. */
export function matchingMessage(chat: import('./conversations').Conversation | undefined, query: string) {
  if (!chat?.run || chat.run.id !== chat.runId || chat.unavailable) return
  for (let i = chat.messages.length - 1; i >= 0; i--) {
    const event = chat.messages[i]
    if (event?.runId !== chat.runId) continue
    const text = event.data.content
    if (typeof text !== 'string' || !text.trim()) continue
    const index = text.toLowerCase().indexOf(query)
    if (index >= 0) {
      const start = index < 40 ? 0 : index - 18
      return (start ? '…' : '') + text.slice(start, start + 120).trim()
    }
  }
}
