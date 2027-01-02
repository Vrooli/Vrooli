import { memo } from 'react'
import Markdown, { type Components } from 'react-markdown'
import remarkGfm from 'remark-gfm'
import './agentOutput.css'

// Agent text is untrusted. Keep media, previews and HTML inert. Only an
// explicit click on an absolute web link can leave the workspace.
const elements: Components = {
  img: ({alt}) => <span>{alt || 'Image omitted'}</span>,
  a: ({href,children}) => href && /^https?:\/\//i.test(href)
    ? <a href={href} target="_blank" rel="noopener noreferrer">{children}</a>
    : <span>{children}</span>,
  table: ({children}) => <div className="pm-output-table"><table>{children}</table></div>,
}

export const AgentOutput = memo(function AgentOutput({ text }: { text: string }) {
  return <div className="pm-agent-output" dir="auto">
    <Markdown components={elements} remarkPlugins={[remarkGfm]}>{text}</Markdown>
  </div>
})
