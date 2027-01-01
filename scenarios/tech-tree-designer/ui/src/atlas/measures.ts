import { useMemo } from 'react'
import type { Atlas, Measure, Metric } from './model'
import { hierarchy } from './plan/hierarchy'
import { buildInsightMeasures } from './insight/measures'
import { strategyMeasures, valueMetric } from './strategy/model'

// Compute the active lens on demand. Navigating the count view must never
// require economic assumptions, parsing investigations or running a solver.
export function useMeasure({tiles,links,docs,systems,metric,world}:Pick<Atlas,'tiles'|'links'|'docs'|'systems'|'metric'|'world'>) {
  return useMemo(()=>{
    const tree = hierarchy({tiles,links,systems})
    let strategy: ReturnType<typeof strategyMeasures> | undefined
    let insight: ReturnType<typeof buildInsightMeasures> | undefined
    return (id:string, key:Metric=metric):Measure=>{
      if(key==='count'||key==='links'){
        const {apps,mapped} = tree.summary(id)
        if(key==='count') return {value:apps,label:apps.toLocaleString(),detail:apps===1?'app':'apps'}
        const value=apps ? mapped/apps : null
        return {value,label:value===null?'—':`${Math.round(100*value)}%`,detail:`${mapped} of ${apps} apps linked`}
      }
      if(valueMetric(key)){
        strategy ??= strategyMeasures(tiles,docs)
        return strategy(id,key)??{value:null,label:'—'}
      }
      insight ??= buildInsightMeasures({tiles,links,docs,systems,world})
      return insight(id,key)
    }
  },[tiles,links,docs,systems,metric,world])
}
