import { Link } from 'react-router-dom'
import { Bell, ExternalLink, User } from 'lucide-react'
import { Dialog } from '@vrooli/react-component-library/Dialog/1'
import { PortraitIcon } from '@/components/chat/motion/AgentPortrait'
import type { WorldActor } from './types'
import type { WorldAsk } from './vitality'

export interface AskDialogProps {
  ask: WorldAsk
  actor?: WorldActor
  hubUrl?: string
  onClose: () => void
  onOpenAttention: () => void
}

export function AskDialog({ ask, actor, hubUrl, onClose, onOpenAttention }: AskDialogProps) {
  const sender = ask.sender || ask.source || actor?.name || 'An agent'
  const question = ask.question || ask.title || 'Waiting for a reply'
  return (
    <Dialog open onClose={onClose} title={`Attention from ${sender}`} closeLabel="Close request" fullScreenMobile
      panelClassName="pm-world-dialog pm-ask-dialog">
      <div className="pm-world-ask">
        <div className="pm-world-ask-sender">
          {actor
            ? <span className="pm-world-ask-portrait"><PortraitIcon agentId={actor.id} /></span>
            : <span className="pm-world-ask-portrait" aria-hidden="true"><User size={24} /></span>}
          <span className="pm-world-ask-sender-copy">
            <strong>{actor?.name ?? sender}</strong>
            <small>{actor?.teamName ?? ask.source ?? 'Requesting agent'}</small>
          </span>
          {actor && (
            <Link className="pm-worlds-button" data-variant="quiet" to={`/profile/${encodeURIComponent(actor.id)}`} onClick={onClose}>
              Profile
            </Link>
          )}
        </div>
        <p className="pm-world-ask-question">{question}</p>
        {ask.bigPicture && <p className="pm-world-ask-context">{ask.bigPicture}</p>}
        <p className="pm-world-ask-note">
          Answers and receipts stay in Notification Hub. Reply there and the world will settle when you return.
          Attention is never required to keep exploring.
        </p>
        <div className="pm-world-ask-actions">
          {hubUrl ? (
            <a className="pm-worlds-button" href={`${hubUrl}/asks/${encodeURIComponent(ask.id)}`} target="_blank" rel="noreferrer">
              <ExternalLink size={16} aria-hidden="true" />Open in Notification Hub
            </a>
          ) : (
            <span className="pm-world-ask-unavailable" role="status">Notification Hub isn’t linked right now.</span>
          )}
          <button type="button" className="pm-worlds-button" data-variant="quiet" onClick={onOpenAttention}>
            <Bell size={16} aria-hidden="true" />View all requests
          </button>
        </div>
      </div>
    </Dialog>
  )
}
