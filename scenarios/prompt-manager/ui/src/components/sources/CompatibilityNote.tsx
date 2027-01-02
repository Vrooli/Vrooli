import { useState } from 'react'
import { Copy } from 'lucide-react'

export function CompatibilityNote({ question, evidence }: { question: string; evidence?: string }) {
  const [notice, setNotice] = useState('')
  const note = [
    'Help me check compatibility with Prompt Manager. Answer from information already available to you. Do not open files, run commands, contact services or change anything.',
    question,
    'Report your runtime and version if known. Distinguish what you can verify from what is unknown. Omit credentials, addresses, IDs, file paths and conversation content.',
    'Suggest one read-only next step I could take and explain what permission it requires.',
    evidence,
  ].filter(Boolean).join('\n\n')
  async function copy() {
    try {
      await navigator.clipboard.writeText(note)
      setNotice('Copied. Paste into the agent you want to check.')
    } catch {
      setNotice('Select the note above and copy it manually.')
    }
  }
  return <div className="pm-source-note">
    <p>Review the note before sharing. Nothing is sent automatically.</p>
    <textarea aria-label="Compatibility note" readOnly rows={7} value={note} onFocus={event => event.target.select()} />
    <button onClick={() => void copy()}><Copy size={18}/>Copy note</button>
    {notice && <p role="status">{notice}</p>}
  </div>
}
