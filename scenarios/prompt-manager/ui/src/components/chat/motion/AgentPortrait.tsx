import { PortraitCovered, usePortraitMotion } from './portraitMotion'
import { reduceMotion } from '@/worlds/world/playPreferences'
import './portrait.css'


import { useContext, useEffect, useRef, useState } from 'react'
import type { mountPortrait } from './portraitPlayer'

// The motion export has one gold suit. Match its hue to the resting art
// without fetching separate artboards or mounting a player per roster row.
const suits = [
  ['#ffb034', 0], ['#ff8684', -40], ['#61d6be', 128], ['#b592f8', 232],
  ['#ff92cf', -76], ['#abd958', 52], ['#6cbffb', 175],
] as const

/** Stable FNV-1a hash used to pick a consistent suit color per agent. */
function hashString(value: string) {
  let hash = 2166136261
  for (let index = 0; index < value.length; index++) {
    hash ^= value.charCodeAt(index)
    hash = Math.imul(hash, 16777619)
  }
  return hash >>> 0
}

function suit(id?: string) {
  return suits[id ? hashString(id) % suits.length : 0] ?? suits[0]
}
/** No network or animation before a visible, motion-enabled mount. */
export function AgentPortrait({ agentId, working, stale }: { agentId?: string; working: boolean; stale: boolean }) {
  const enabled = usePortraitMotion()
  const reducedLocally = reduceMotion.useChoice() === 'true'
  const covered = useContext(PortraitCovered)
  const canvas = useRef<HTMLCanvasElement>(null)
  const player = useRef<ReturnType<typeof mountPortrait> | undefined>(undefined)
  const active = useRef(working)
  const [visible, setVisible] = useState(false)

  useEffect(() => {
    const element = canvas.current
    if (!element || typeof IntersectionObserver === 'undefined' || typeof ResizeObserver === 'undefined' ||
      typeof window.crypto.subtle === 'undefined' || new URLSearchParams(location.search).get('motion') === 'off') return
    const reduced = matchMedia('(prefers-reduced-motion: reduce), (forced-colors: active)')
    let onscreen = false
    const sync = () => setVisible(onscreen && !document.hidden && !reduced.matches)
    const observer = new IntersectionObserver(entries => {
      onscreen = entries[entries.length - 1]?.isIntersecting ?? false
      sync()
    })
    observer.observe(element)
    document.addEventListener('visibilitychange', sync)
    reduced.addEventListener('change', sync)
    return () => {
      observer.disconnect()
      document.removeEventListener('visibilitychange', sync)
      reduced.removeEventListener('change', sync)
    }
  }, [])

  useEffect(() => {
    active.current = working
    player.current?.update(working)
  }, [working])

  useEffect(() => {
    const element = canvas.current
    if (!element || !visible || stale || covered || !enabled || reducedLocally) return
    const lifetime = new AbortController()
    const cancelled = () => lifetime.signal.aborted
    void import('./portraitPlayer').then(async runtime => {
      if (cancelled()) return
      const art = await runtime.loadPortrait()
      if (!cancelled()) player.current = runtime.mountPortrait(element, art, active.current)
    }).catch(() => {
      if (!cancelled()) element.dataset.motionError = 'unavailable'
    })
    return () => {
      lifetime.abort()
      player.current?.dispose()
      player.current = undefined
      delete element.dataset.motionError
    }
  }, [visible, stale, covered, enabled, reducedLocally])

  return (
    <span className="pm-portrait" aria-hidden="true">
      <canvas ref={canvas} style={{ filter: `hue-rotate(${suit(agentId)[1]}deg)` }} />
      <PortraitIcon agentId={agentId} />
    </span>
  )
}

// The directory uses the same resting artwork without a Rive player per row.
export function PortraitIcon({ agentId }: { agentId?: string }) {
  const [accent] = suit(agentId)
  return (
      <svg aria-hidden="true" viewBox="0 0 160 160" fill={accent} stroke="#233356" strokeWidth="6">
        <path d="M80 32V19" />
        <circle cx="80" cy="20" r="9" />
        <rect x="53" y="122" width="21" height="20" rx="10" fill="#233356" />
        <rect x="86" y="122" width="21" height="20" rx="10" fill="#233356" />
        <rect x="29" y="98" width="102" height="31" rx="15" />
        <rect x="49" y="92" width="62" height="41" rx="17" />
        <path d="M72 115h16" strokeLinecap="round" />
        <rect x="27" y="32" width="106" height="71" rx="31" fill={accent} />
        <rect x="41" y="44" width="78" height="44" rx="21" fill="#182442" stroke="#fffdf1" />
        <path d="M64 60v10m32-10v10" stroke="#86ffff" strokeWidth="8" strokeLinecap="round" />
      </svg>
  )
}
