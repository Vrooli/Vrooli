import { useCallback, useEffect, useRef, useState } from 'react'
import type { Place, View } from './model'

export type Location = Required<Place>
const views = new Set(['plan','connect','systems'])
function isView(name: string): name is View { return views.has(name) }
const directPanels = ['assessment','contracts','routes','settings','knowledge','proposals','worlds','capture','briefs','history','help','saved','search','proof','value']
export function readPlace(url: URL, lastWorld = ''): Location {
  const screen = url.pathname.split('/').filter(Boolean).pop()
  const world = url.searchParams.has('scale') ? 'scale' : url.searchParams.get('world') || lastWorld || 'learning'
  const [route='', target='', system='', panel='', focus=''] = url.hash.slice(1).replace(/^\//,'').split('/').map(raw=>{
    try {return decodeURIComponent(raw)} catch {return ''}
  })
  if (isView(route)) return {view:route, target, system, panel, focus,world}
  const state: Location = {world,view:'plan', target:'', system:'', panel:'', focus:''}
  if (['bridge','actual','built','network'].includes(route)) return {...state,
    view:route==='bridge'?'connect':'systems',target:target==='428'?'seat-handoff':target==='4'?'instructor-desk':target,system}
  if (directPanels.includes(route)) return {...state,panel:route,focus:target}
  switch(screen) {
    case 'graph': return {...state,view:'systems',system:'inventory'}
    case 'systems': return {...state,view:'systems'}
    case 'ontology': return {...state,world:'repository'}
    case 'planning': return {...state,panel:'proposals',focus:'contracts'}
    case 'connect': return {...state,view:'connect'}
    case 'settings': return {...state,panel:'settings'}
    default: return state
  }
}

export function placeUrl(state: Location, base = new URL(window.location.href)) {
  base.searchParams.delete('scale')
  base.searchParams.set('world',state.world)
  const path = [state.view,state.target,state.system,state.panel,state.focus]
  base.hash = path.map(encodeURIComponent).join('/').replace(/\/+$/,'')
  return base.href
}

export function changePlace(prev:Location, delta: Place): Location {
  const next = {...prev, panel:'', focus:''}
  if (delta.world && delta.world !== prev.world) {
    next.target = ''; next.system = ''; next.view = 'plan'
  }
  return {...next,...delta}
}

export function useNavigation() {
  const [place,set] = useState(()=>{
    let last = ''
    try {last = localStorage.getItem('atlas.world') || ''} catch { /* use the default world */ }
    return readPlace(new URL(window.location.href), last)
  })
  const active = useRef(place)
  const [step,setStep] = useState(0)
  const end = useRef(0)
  const stack = useRef([placeUrl(place)])
  const index = useRef(0)
  useEffect(()=>{
    function receive() {
      active.current = readPlace(new URL(window.location.href))
      const state: unknown = history.state
      const n: unknown = state && typeof state==='object' && 'atlasIndex' in state ? state.atlasIndex : undefined
      if(typeof n !== 'number'){
        stack.current=[window.location.href]
        end.current=0
      }
      index.current = typeof n === 'number' ? n : 0
      setStep(index.current)
      set(active.current)
    }
    history.replaceState({atlasIndex:0},'',placeUrl(active.current))
    window.addEventListener('popstate',receive)
    return ()=>window.removeEventListener('popstate',receive)
  },[])
  const go = useCallback((delta:Place, replace=false)=>{
    const next = changePlace(active.current, delta)
    const url = placeUrl(next)
    if (url===window.location.href) return
    if (replace) history.replaceState({atlasIndex:index.current},'',url)
    else {
      index.current++
      end.current=index.current
      history.pushState({atlasIndex:index.current},'',url)
    }
    stack.current[index.current]=url
    active.current=next
    setStep(index.current)
    set(next)
  },[])
  const close = useCallback(()=>{
    // A directly loaded panel has no prior page. In-app overlays sit on
    // their original place, so dismissing one must not duplicate that stop.
    const previous=stack.current[index.current-1]
    if (previous && previous===placeUrl(changePlace(active.current,{}))) history.back()
    else go({},true)
  },[go])
  const open = useCallback((panel:string,focus='')=>go({panel,focus},!!active.current.panel),[go])
  const back = useCallback(()=>{ if (index.current>0) history.back() },[])
  const forward = useCallback(()=>{ if (index.current<end.current) history.forward() },[])
  return {place,go,open,close,back,forward,canBack:step>0,canForward:step<end.current}
}
