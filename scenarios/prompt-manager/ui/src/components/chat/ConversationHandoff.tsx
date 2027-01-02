import { useState } from 'react'
import { copyToClipboard } from '@/lib/clipboard'
import type { ConversationIdentity } from './conversationSession'

interface Destination extends ConversationIdentity {
  runId: string
  firstRequestId: string
}

// Only render a pasteable command when every argument is a literal shell word.
export function ConversationHandoff({ agentId, teamId, runId, firstRequestId }: Destination) {
  const [status, setStatus] = useState('')
  const ids = [agentId, runId, firstRequestId, ...(teamId ? [teamId] : [])]
  if (!ids.every(id => /^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$/.test(id))) return null
  const command = ['prompt-manager agent verify-conversation', agentId, '--run', runId,
    '--first-request', firstRequestId, ...(teamId ? ['--team', teamId] : []), '--json'].join(' ')
  return (
    <details className="pm-handoff" onToggle={() => setStatus('')}>
      <summary>Check with another agent</summary>
      <p>Give this command to an agent with access to the same Prompt Manager. It checks the destination without sending a message or sharing the transcript.</p>
      <code>{command}</code>
      <button type="button" onClick={() => {
        void copyToClipboard(command).then(() => setStatus('Copied')).catch(() => setStatus('Select the command above to copy it.'))
      }}>Copy command</button>
      <span role="status">{status}</span>
    </details>
  )
}
