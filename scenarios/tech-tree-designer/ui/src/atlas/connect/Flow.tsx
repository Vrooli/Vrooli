import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { Box, ChevronRight, Globe2, Layers, Network, SquareTerminal } from 'lucide-react'
import { type CSSProperties, type ReactNode } from 'react'
import { useAtlas } from '../context'
import type { Tile } from '../model'
import { hierarchy, labels } from '../plan/hierarchy'
import { LayoutIndex, type Rect } from '../plan/layout'

const tints = ['#6ee4d2','#b09afe','#ffac73','#84bdff','#e3ed7f','#ff92bb']
const icons = [Box,Layers,Network,SquareTerminal]
export interface Branch {
  id: string
  name: string
  label: string
  style?: 'weak' | 'remove'
}

function Fibers({branches,selected,height}:{branches:Branch[];selected:string;height:number}) {
  return <svg aria-hidden="true" viewBox={`0 0 360 ${height}`} preserveAspectRatio="none">
    {branches.map(({id,style},i) => {
      const endpoint = (i+.5)*height/branches.length
      const start = height/2 + (i-(branches.length-1)/2)*22
      const curve = (from:number,to:number) => `M0 ${from} C150 ${from} 210 ${to} 360 ${to}`
      const active = id === selected
      const tint = tints[i % tints.length]
      if (style === 'weak') return <path key={id} d={curve(start,endpoint)}
        fill="none" stroke={tint} strokeWidth="1.6" strokeDasharray="3 6"/>
      return <g key={id} color={tint} opacity={active ? 1 : .47}>
        {style !== 'remove' && <path
          d={`${curve(start-9,endpoint-19)} L360 ${endpoint+19} C210 ${endpoint+19} 150 ${start+9} 0 ${start+9}Z`}
          opacity=".14" fill="currentColor"/>}
        {Array.from({length:9}, (_,j)=>
          <path key={j} fill="none" d={curve(start+(j-4)*2.25, endpoint+(j-4)*4.75)}
            stroke="currentColor" strokeDasharray={style === 'remove' ? '5 6' : undefined}
            opacity={j%4 ? .26 : .84}/>)}
        {active && style !== 'remove' && <path className="cx-pulse" d={curve(start,endpoint)} pathLength="100"
          fill="none" stroke="white" strokeWidth="2" strokeDasharray="5 95"/>}
      </g>
    })}
  </svg>
}

interface FlowProps {
  plan: ReactNode
  branches: Branch[]
  selected: string
  choose:(id:string)=>void
  worlds?: boolean
  empty?: ReactNode
}

export function Flow({plan,branches,selected,choose,worlds,empty}:FlowProps) {
  const height = Math.max(282,branches.length*91)
  const dimensions: CSSProperties & Record<'--height',string> = {'--height':String(height)+'px'}
  return <div className="cx-flow" style={dimensions}>
    <div className="cx-plan">{plan}</div>
    {empty ? <><div className="cx-gap"/><div className="cx-empty">{empty}</div></> : <>
      <Fibers branches={branches} selected={selected} height={height}/>
      <div className="cx-branches">
        {branches.map((branch,i)=>{
          const Icon = worlds ? Globe2 : icons[i%icons.length] ?? Box
          const accent: CSSProperties & Record<'--tint-color',string> = {'--tint-color':tints[i%tints.length] ?? '#6ee4d2'}
          return <button key={branch.id} aria-pressed={selected===branch.id} style={accent}
            title={branch.name+' · '+branch.label} onClick={()=>choose(branch.id)}>
            <i><Icon size={18}/></i>
            <span>{branch.name}<em>{branch.label}</em></span>
            <ChevronRight size={16} strokeWidth={3}/>
          </button>
        })}
      </div>
    </>}
  </div>
}

export function PlanCard({tile}:{tile:Tile}) {
  const atlas = useAtlas()
  const tree = hierarchy(atlas)
  const ancestors = tree.path(tile.id)
  const path = ancestors.slice(0,-1).map(t=>t.name).join(' / ')
  const sector = ancestors[0]
  const cells: ReactNode[] = []
  // Locate the target within its sector. Stop subdividing when the next
  // level would produce subpixel marks or thousands of children.
  function draw(parent: Tile, bounds: Rect, inside: boolean) {
    const {x,y,w,h} = bounds
    const children = tree.children(parent.id)
    if (children.length > 0 && children.length <= 200 && w*h / children.length >= 26 && w>8 && h>8) {
      new LayoutIndex(tree,{w,h}).overview((child, rect)=>{
        draw(child,{...rect,x:x+rect.x,y:y+rect.y},inside || child.id===tile.id)
      },parent.id)
      return
    }
    const selected = inside || ancestors.some(t=>t.id===parent.id)
    cells.push(<rect key={parent.id} x={x} y={y} width={Math.max(.5,w-1.5)} height={Math.max(.5,h-1.5)}
      rx="1.6" fill={tree.color(parent)} opacity={selected ? 1 : .46 + .15*((parent.order ?? 0)%3)}
      stroke={selected && !inside ? '#e6feff' : undefined}/>)
  }
  if (sector && tree.children(tile.id).length) draw(sector, {x:0,y:0,w:180,h:95},sector.id===tile.id)
  return <>
    {cells.length > 0 && <svg role="img" aria-label={i18n.t(strings.atlas.connect.planPlacementsByArea)} viewBox="0 0 180 95">{cells}</svg>}
    <div className="eyebrow">{labels[tile.kind]}</div>
    <h2>{tile.name}</h2>
    <p>{path || atlas.world.name}</p>
    <button className="btn" onClick={()=>atlas.go({view:'plan', target:tile.id})}>{i18n.t(strings.atlas.connect.showOnMap)}</button>
  </>
}
