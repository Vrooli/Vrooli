import { useEffect, useRef, useState } from 'react'
import { Hexagon, RotateCcw, Star } from 'lucide-react'
import { Dialog } from '@vrooli/react-component-library/Dialog/1'
import {
  createConstellationDeck,
  createHoneyCells,
  fireflyLabels,
  miniGameMeta,
  nextFireflySequence,
  type MiniGameWorld,
} from './miniGames'

const bestKey = (world: MiniGameWorld) => `prompt-manager.minigame.${world}`

function readBest(world: MiniGameWorld) {
  try { return Number(localStorage.getItem(bestKey(world))) || 0 } catch { return 0 }
}
function writeBest(world: MiniGameWorld, score: number) {
  try { localStorage.setItem(bestKey(world), String(score)) } catch { /* Optional local score. */ }
}

export function MiniGameDialog({ world, onClose }: { world: MiniGameWorld; onClose: () => void }) {
  const meta = miniGameMeta[world]
  const [best, setBest] = useState(() => readBest(world))
  const score = (value: number) => {
    setBest(previous => {
      if (value <= previous) return previous
      writeBest(world, value)
      return value
    })
  }
  return (
    <Dialog open onClose={onClose} title={meta.title} closeLabel={`Close ${meta.title}`} fullScreenMobile
      panelClassName="pm-world-dialog pm-minigame-dialog">
      <div className="pm-minigame" data-world={world}>
        <p className="pm-minigame-intro">{meta.intro}</p>
        <p className="pm-minigame-hint">{meta.hint}{best > 0 ? ` · Best ${best}` : ''}</p>
        {world === 'meadow' && <FireflyEcho onScore={score} />}
        {world === 'orbit' && <ConstellationMatch onScore={score} />}
        {world === 'honeywood' && <HoneycombHunt onScore={score} />}
      </div>
    </Dialog>
  )
}

function FireflyEcho({ onScore }: { onScore: (score: number) => void }) {
  const [sequence, setSequence] = useState<number[]>(() => nextFireflySequence())
  const [input, setInput] = useState<number[]>([])
  const [active, setActive] = useState<number | null>(null)
  const [playing, setPlaying] = useState(true)
  const [score, setScore] = useState(0)
  const [message, setMessage] = useState('Watch the fireflies…')
  const timers = useRef<number[]>([])

  const clearTimers = () => {
    for (const timer of timers.current) window.clearTimeout(timer)
    timers.current = []
  }

  useEffect(() => {
    clearTimers()
    setInput([])
    setPlaying(true)
    setMessage('Watch the fireflies…')
    let delay = 380
    sequence.forEach(value => {
      timers.current.push(window.setTimeout(() => setActive(value), delay))
      timers.current.push(window.setTimeout(() => setActive(null), delay + 360))
      delay += 640
    })
    timers.current.push(window.setTimeout(() => {
      setPlaying(false)
      setMessage('Your turn — repeat the glow')
    }, delay))
    return clearTimers
  }, [sequence])

  useEffect(() => clearTimers, [])

  const tap = (value: number) => {
    if (playing) return
    setActive(value)
    timers.current.push(window.setTimeout(() => setActive(null), 190))
    const next = [...input, value]
    if (value !== sequence[next.length - 1]) {
      setPlaying(true)
      setMessage('The fireflies scattered. Starting a gentler round…')
      timers.current.push(window.setTimeout(() => {
        setScore(0)
        setSequence(nextFireflySequence())
      }, 900))
      return
    }
    setInput(next)
    if (next.length === sequence.length) {
      const nextScore = score + 1
      setScore(nextScore)
      onScore(nextScore)
      setMessage('Perfect glow! One more firefly joins the dance…')
      timers.current.push(window.setTimeout(() => {
        setSequence(previous => nextFireflySequence(previous))
      }, 760))
    }
  }

  const reset = () => {
    clearTimers()
    setScore(0)
    setSequence(nextFireflySequence())
  }

  return (
    <>
      <div className="pm-minigame-fireflies" role="group" aria-label="Fireflies">
        {fireflyLabels.map((label, index) => (
          <button key={label} type="button" className="pm-minigame-firefly"
            data-active={active === index || undefined} aria-pressed={active === index}
            aria-label={`Firefly ${label}`} disabled={playing}
            onClick={() => tap(index)}>
            <span aria-hidden="true">✦</span>{label}
          </button>
        ))}
      </div>
      <div className="pm-minigame-status" role="status" aria-live="polite">
        <span>{message}</span><strong>Level {score}</strong>
      </div>
      <button type="button" className="pm-worlds-button" data-variant="quiet" onClick={reset}>
        <RotateCcw size={15} />Restart
      </button>
    </>
  )
}

function ConstellationMatch({ onScore }: { onScore: (score: number) => void }) {
  const [deck, setDeck] = useState<string[]>(() => createConstellationDeck())
  const [flipped, setFlipped] = useState<number[]>([])
  const [matched, setMatched] = useState<Set<number>>(() => new Set())
  const [moves, setMoves] = useState(0)
  const [message, setMessage] = useState('Tap two stars that share a sign.')
  const timer = useRef<number | null>(null)

  useEffect(() => () => { if (timer.current !== null) window.clearTimeout(timer.current) }, [])

  const choose = (index: number) => {
    if (matched.has(index) || flipped.includes(index) || flipped.length >= 2) return
    const next = [...flipped, index]
    setFlipped(next)
    if (next.length < 2) return
    setMoves(previous => previous + 1)
    const [first, second] = next
    if (first !== undefined && second !== undefined && deck[first] === deck[second]) {
      const found = new Set(matched)
      found.add(first)
      found.add(second)
      setMatched(found)
      setFlipped([])
      if (found.size === deck.length) {
        setMessage('Constellation restored!')
        onScore(Math.max(1, 12 - moves))
      } else {
        setMessage('A pair found — keep going.')
      }
    } else {
      setMessage('Not a pair. Watch the signs and try again.')
      timer.current = window.setTimeout(() => setFlipped([]), 720)
    }
  }

  const reset = () => {
    if (timer.current !== null) window.clearTimeout(timer.current)
    setDeck(createConstellationDeck())
    setFlipped([])
    setMatched(new Set())
    setMoves(0)
    setMessage('Tap two stars that share a sign.')
  }

  return (
    <>
      <div className="pm-minigame-stars" role="group" aria-label="Constellation cards">
        {deck.map((symbol, index) => {
          const visible = flipped.includes(index) || matched.has(index)
          return (
            <button key={index} type="button" className="pm-minigame-star-card"
              data-visible={visible || undefined} data-matched={matched.has(index) || undefined}
              aria-label={`Star card ${index + 1}${visible ? `: ${symbol}` : ''}`}
              disabled={matched.has(index)}
              onClick={() => choose(index)}>
              <span aria-hidden="true">{visible ? symbol : <Star size={20} />}</span>
            </button>
          )
        })}
      </div>
      <div className="pm-minigame-status" role="status" aria-live="polite">
        <span>{message}</span><strong>Moves {moves}</strong>
      </div>
      <button type="button" className="pm-worlds-button" data-variant="quiet" onClick={reset}>
        <RotateCcw size={15} />Reshuffle
      </button>
    </>
  )
}

function HoneycombHunt({ onScore }: { onScore: (score: number) => void }) {
  const [honey, setHoney] = useState<number[]>(() => createHoneyCells())
  const [revealed, setRevealed] = useState<Set<number>>(() => new Set())
  const [moves, setMoves] = useState(0)
  const [found, setFound] = useState(0)
  const [message, setMessage] = useState('Three honey cells are hidden among nine comb cells.')

  const choose = (index: number) => {
    if (revealed.has(index)) return
    const isHoney = honey.includes(index)
    const nextRevealed = new Set(revealed)
    nextRevealed.add(index)
    setRevealed(nextRevealed)
    setMoves(previous => previous + 1)
    if (isHoney) {
      const nextFound = found + 1
      setFound(nextFound)
      if (nextFound === honey.length) {
        setMessage('The hive is buzzing happily — honey found!')
        onScore(Math.max(1, 10 - moves))
      } else {
        setMessage(`Golden honey! ${honey.length - nextFound} still hidden.`)
      }
    } else {
      setMessage('Just warm wax. Keep looking.')
    }
  }

  const reset = () => {
    setHoney(createHoneyCells())
    setRevealed(new Set())
    setMoves(0)
    setFound(0)
    setMessage('Three honey cells are hidden among nine comb cells.')
  }

  return (
    <>
      <div className="pm-minigame-honeycomb" role="group" aria-label="Honeycomb cells">
        {Array.from({ length: 9 }, (_, index) => {
          const open = revealed.has(index)
          const isHoney = honey.includes(index)
          return (
            <button key={index} type="button" className="pm-minigame-comb"
              data-revealed={open || undefined} data-honey={open && isHoney ? 'true' : undefined}
              aria-label={`Honeycomb cell ${index + 1}${open ? (isHoney ? ': honey' : ': empty') : ''}`}
              disabled={open}
              onClick={() => choose(index)}>
              <span aria-hidden="true">{open ? (isHoney ? '🍯' : '·') : <Hexagon size={20} />}</span>
            </button>
          )
        })}
      </div>
      <div className="pm-minigame-status" role="status" aria-live="polite">
        <span>{message}</span><strong>{found}/{honey.length} found</strong>
      </div>
      <button type="button" className="pm-worlds-button" data-variant="quiet" onClick={reset}>
        <RotateCcw size={15} />New hive
      </button>
    </>
  )
}
