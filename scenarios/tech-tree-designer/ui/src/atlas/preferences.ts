import {useEffect, useLayoutEffect, useState} from 'react'
import {useTheme} from '../theme/ThemeProvider'
import type {Metric} from './model'
export interface Preferences {
  motion: boolean; compact:boolean; largeLabels:boolean; showValues:boolean; tooltips:boolean;
  reviewer:string; refreshSource:boolean
}
const defaults:Preferences = {motion:true,compact:false,largeLabels:false,showValues:true,tooltips:true,reviewer:'',refreshSource:false}
function stored<T>(name:string, fallback:T):T {
  try {const raw=localStorage.getItem('atlas.'+name);return raw?JSON.parse(raw) as T:fallback}
  catch {return fallback}
}
function store(name:string,data:unknown) {
  try {localStorage.setItem('atlas.'+name,JSON.stringify(data))} catch { /* Private browsing may disallow preferences. */ }
}
export function usePreferences(){
  const [prefs,set]=useState(()=>({...defaults,...stored('prefs',defaults)}))
  const [reduced,reduce]=useState(()=>window.matchMedia('(prefers-reduced-motion: reduce)').matches)
  const {resolved}=useTheme()
  useEffect(()=>{
    const mq=window.matchMedia('(prefers-reduced-motion: reduce)')
    const update=()=>reduce(mq.matches)
    mq.addEventListener('change',update)
    return ()=>mq.removeEventListener('change',update)
  },[])
  useLayoutEffect(()=>{
    document.body.dataset.theme=resolved
    document.body.dataset.motion=prefs.motion&&!reduced?'on':'off'
    document.body.dataset.density=prefs.compact?'compact':'comfortable'
    store('prefs',prefs)
  },[prefs,resolved,reduced])
  return {prefs,updatePrefs:(values:Partial<Preferences>)=>set(prev=>({...prev,...values})),restore:()=>set(defaults)}
}
export function useLocalView(world:string){
  const key=world+'.map'
  const [metric,select] = useState<Metric>(()=>stored(key, world==='learning'?'tam':'count'))
  const [pinned,setPinned] = useState<string[]>(()=>stored(world+'.pins',[]))
  const setMetric=(value:Metric)=>{ select(value); store(key,value) }
  const pin=(id:string)=>{
    const updated=pinned.includes(id)?pinned.filter(p=>p!==id):[...pinned,id]
    setPinned(updated);store(world+'.pins',updated)
  }
  return {metric,setMetric,pinned,pin}
}
