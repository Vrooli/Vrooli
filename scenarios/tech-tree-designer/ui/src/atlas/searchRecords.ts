import {findPassage,searchableThreads} from './insight/find'
import {title} from './insight/records'
import {hierarchy} from './plan/hierarchy'
import {actions} from './commands'
import type {Atlas,Place} from './model'

interface Hit {label:string; kind:string; detail:string; place:Place; score:number}
function rank(text:string, query:string) {
  const index=text.toLowerCase().indexOf(query)
  return index===-1 ? 0 : index===0 ? text.length===query.length ? 5 : 4 : 2
}
export function searchRecords({tiles,systems,docs,links}:Pick<Atlas,'tiles'|'systems'|'docs'|'links'>, input:string, max:number) {
  const query=input.trim().toLowerCase()
  const bins:Hit[][]=[[],[],[],[],[],[]]
  let total=0
  function match(score:number,label:string,kind:string,detail:string,place:Place){
    const group=bins[score]
    if(!score||!group) return
    if(group.length<max) group.push({score,label,kind,detail,place})
    total++
  }
  for(const [label,,panel,focus] of actions()) match(rank(label,query),label,'Command','',{panel,focus})
  const tree=hierarchy({tiles,systems,links})
  for(const t of tiles) {
    if(!tree.has(t.id)) continue
    const score=Math.max(rank(t.name,query), rank(t.id,query),t.aliases?.some(a=>rank(a,query))?3:0)
      || (t.description?.toLowerCase().includes(query)?1:0)
    if(score) match(score,t.name,t.kind,t.id,{view:'plan',target:t.id,system:''})
  }
  for(const app of systems) match(Math.max(rank(app.name,query),rank(app.id,query)),app.name,app.kind,app.id,{view:'systems',system:app.id})
  if(query) for(const thread of searchableThreads(docs)) {
    const found = findPassage(thread,query)
    if (!found) continue
    match(found.score,found.excerpt,'Thought',found.field+' · '+title(thread),
      {panel:'knowledge',focus:thread.thought.id})
  }
  return {hits:bins.reverse().flat().slice(0,max),total}
}

