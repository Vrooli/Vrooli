import { useEffect, useRef, type ReactNode } from 'react'
import { useLocation } from 'react-router-dom'
import { WorldsHeader, type WorldsSection } from './WorldsHeader'
import { useWorldTheme } from './worldTheme'
import './worlds.css'

/** Full-page surface inside the Worlds shell. The world canvas is not mounted. */
export function PageFrame({
  active,
  children,
  className = '',
  unread,
}: {
  active?: WorldsSection
  children: ReactNode
  className?: string
  unread?: number
}) {
  const theme = useWorldTheme()
  const location = useLocation()
  const main = useRef<HTMLElement>(null)

  // Multi-page surfaces share one scroll container. Reset it on route changes
  // so a phone never lands halfway down the next destination.
  useEffect(() => {
    if (main.current) main.current.scrollTop = 0
  }, [location.pathname])

  return (
    <div className={`pm-world-frame pm-worlds-frame ${className}`.trim()} data-world={theme}>
      <WorldsHeader active={active} unread={unread} />
      <main ref={main} className="pm-worlds-main">
        <div className="pm-worlds-scroll">{children}</div>
      </main>
    </div>
  )
}
