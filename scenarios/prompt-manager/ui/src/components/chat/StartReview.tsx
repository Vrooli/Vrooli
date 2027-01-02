import { useEffect, useRef, useState } from 'react'

interface Route {
  profileKey: string
  roleRef: string
  maxTurns: number
  profileRevision?: string
}

export type PreviewStart = (agentId: string, teamId: string | undefined, signal: AbortSignal) => Promise<Route>

export function StartReview({ agentId, teamId, message, preview, cancel, confirm }: {
  agentId: string
  teamId?: string
  message: string
  preview: PreviewStart
  cancel: () => void
  confirm: (profileKey: string) => void
}) {
  const [route, setRoute] = useState<Route | null>()
  const [attempt, retry] = useState(0)
  const heading = useRef<HTMLHeadingElement>(null)
  useEffect(() => {
    heading.current?.focus()
    const request = new AbortController()
    setRoute(undefined)
    void preview(agentId, teamId, request.signal).then(result => {
      if (!request.signal.aborted) setRoute(result)
    }).catch(() => {
      if (!request.signal.aborted) setRoute(null)
    })
    return () => request.abort()
  }, [agentId, teamId, preview, attempt])

  return <section className="pm-start-review" aria-label="Review first message" onKeyDown={event => {
    if (event.key === 'Escape') {
      event.stopPropagation()
      event.preventDefault()
      cancel()
    }
  }}>
    <div>
      <h3 tabIndex={-1} ref={heading}>Start this conversation?</h3>
      <blockquote dir="auto">{message}</blockquote>
      {route === undefined ? <p role="status">Checking the execution profile…</p> :
        route === null ? <p role="alert">Couldn’t verify the agent’s execution profile. Your message hasn’t been sent.</p> :
          <>
            <dl>
              <div><dt>Profile</dt><dd><bdi>{route.profileKey}</bdi></dd></div>
              {route.roleRef && <div><dt>Role</dt><dd><bdi>{route.roleRef}</bdi></dd></div>}
              <div><dt>Turn limit</dt><dd>{route.maxTurns || 'No profile limit'}</dd></div>
            </dl>
            <p>This starts an agent run. The provider may charge for this message and follow-ups. The model and price aren’t known yet. A turn limit doesn’t cap spending.</p>
          </>}
      <footer>
        <button type="button" onClick={cancel}>Edit message</button>
        {route === null ? <button type="button" onClick={() => retry(n => n+1)}>Check again</button> :
          route && <button type="button" onClick={() => confirm(JSON.stringify({ profileKey: route.profileKey, roleRef: route.roleRef, maxTurns: route.maxTurns, ...(route.profileRevision && { profileRevision: route.profileRevision }) }))}>Start and send</button>}
      </footer>
    </div>
  </section>
}
