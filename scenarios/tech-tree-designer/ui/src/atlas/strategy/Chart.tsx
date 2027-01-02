import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { useId, useLayoutEffect, useRef, useState } from 'react'
import { exact, money } from './model'
import type { Step } from './solver'

const markers = ['#9ee6df', '#b8ed8c', '#88adff', '#d8a6ff', '#ffb47e', '#ef9ba6']
interface ChartProps {
  series: number[]
  steps: Step[]
  other: number[]
  legend: string
}
export function Chart({ series, steps, other, legend }: ChartProps) {
  const ref = useRef<HTMLDivElement>(null)
  const shade = useId()
  const [width, setWidth] = useState(600)
  const end = series.length - 1
  const [cursor, setCursor] = useState(end)
  useLayoutEffect(() => {
    const node = ref.current
    if (!node) return
    const measure = () => setWidth(Math.max(200, node.clientWidth))
    measure()
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(measure)
    observer.observe(node)
    return () => observer.disconnect()
  }, [])
  const small = width < 480
  const height = small ? 195 : 248
  const left = small ? 54 : 67, right = width - 12, top = 25, bottom = height - 29
  const low = Math.min(0, ...series, ...other)
  const high = Math.max(0, ...series, ...other) || (low === 0 ? 100 : 0)
  const span = high - low
  const x = (w: number) => left + (right - left) * w / end
  const y = (v: number) => top + (bottom - top) * (high - v) / span
  const line = (values: number[]) => values.map((v, i) => (i ? 'L' : 'M') + x(i).toFixed(2) + ' ' + y(v).toFixed(2)).join(' ')
  const ticks = [high, high - span / 3, high - 2 * span / 3, low].filter(v => Math.abs(v) / span > .11).concat(0)
  const week = Math.min(end, cursor)
  const at = series[week] ?? 0
  const second = other[week]
  let lastLabel = -100
  return <>
    <div className="econ-chart" ref={ref}>
      <svg width="100%" height={height} viewBox={`0 0 ${width} ${height}`} aria-hidden="true">
        <defs><linearGradient id={shade} x1="0" y1="0" x2="0" y2="1">
          <stop stopColor="var(--accent)" stopOpacity=".32" /><stop offset="1" stopColor="var(--accent)" stopOpacity=".01" />
        </linearGradient></defs>
        {ticks.map(v => <g key={v}>
          <path stroke={v === 0 ? 'var(--muted)' : 'var(--line)'} d={`M${left} ${y(v)}H${right}`} />
          <text x={left - 7} y={y(v) + 4} textAnchor="end">{money(v / 100)}</text>
        </g>)}
        {[0, .25, .5, .75, 1].map(q => {
          const w = Math.round(end * q)
          return <text key={q} x={x(w)} y={height - 5} textAnchor={q === 1 ? 'end' : q ? 'middle' : 'start'}>{w ? `W${w}` : 'Now'}</text>
        })}
        {!!other.length && <path fill="none" stroke="var(--econ-other)" strokeWidth="2.2" strokeDasharray="5 4" d={line(other)} />}
        <path fill={'url(#' + shade + ')'} d={`${line(series)} L${right} ${bottom} H${left}Z`} />
        <path fill="none" stroke="var(--accent)" strokeWidth="2.6" d={line(series)} />
        {steps.map((s, i) => {
          const cx = x(s.finish), cy = y(series[s.finish] ?? 0), color = markers[i % markers.length]
          const label = cx - lastLabel > 22
          if (label) lastLabel = cx
          return <g key={s.id}>
            <path stroke="var(--muted)" strokeDasharray="2 5" d={`M${cx} ${cy}V${bottom}`} />
            <circle cx={cx} cy={cy} r="4.5" fill={color} stroke="#10151f" strokeWidth="2" />
            {label && <text className="econ-marker" x={cx} y={cy - 11} textAnchor="middle" style={{ fill: color }}>{i + 1}</text>}
          </g>
        })}
        <line x1={x(week)} x2={x(week)} y1="16" y2={bottom} stroke="var(--ink)" opacity=".5" />
        <circle cx={x(week)} cy={y(at)} r="4" fill="var(--ink)" />
      </svg>
      <input type="range" min={0} max={end} value={week} aria-label={i18n.t(strings.atlas.strategy.projectedValueByWeek)}
        aria-valuetext={`Week ${week}, ` + exact(at / 100) + (second === undefined ? '' : ', ' + legend + ' ' + exact(second / 100))}
        style={{ left: left - 7, width: right - left + 14 }}
        onChange={e => setCursor(+e.target.value)}
        onPointerMove={e => {
          if (e.pointerType !== 'mouse') return
          const offset = e.clientX - e.currentTarget.getBoundingClientRect().left
          setCursor(Math.max(0, Math.min(end, Math.round((offset - 7) / (right - left) * end))))
        }}
        onPointerLeave={e => { if (e.pointerType === 'mouse') setCursor(end) }} />
    </div>
    <div className="econ-caption">
      <span>{i18n.t(strings.atlas.strategy.selected)}</span>{!!other.length && <span>{legend}</span>}
      <output>{i18n.t(strings.atlas.strategy.w)}{week} · {exact(at / 100)} {second !== undefined && <em>{exact(second / 100)}</em>}</output>
    </div>
  </>
}
