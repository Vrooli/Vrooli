import {useAtlas} from '../context'
import {Inactive, NewSystem, Providers, ReleaseEditor, Remove, Shortlist} from './Editor'
import {Impact, Inspect, Inventory} from './Inventory'
import {Planned} from './Planned'
import {Simulation} from './Sketch'
import './systems.css'

export function SystemsView() {
  const {system} = useAtlas()
  return system ? <Inventory/> : <Planned/>
}

export function SystemsPanel() {
  const {panel,focus,target,world,system} = useAtlas()
  const id = focus || target
  const key = world.id + '/' + panel + '/' + id
  switch (panel) {
    case 'shortlist': return <Shortlist key={key}/>
    case 'new-system': return <NewSystem key={key}/>
    case 'release': return <ReleaseEditor key={key} id={id}/>
    case 'unlist': return <Remove id={id}/>
    case 'inactive': return <Inactive/>
    case 'providers': return <Providers id={id}/>
    case 'simulate':
    case 'fixture': return <Simulation key={key} id={id} fixture={panel === 'fixture'}/>
    case 'inspect': return <Inspect id={focus || system}/>
    case 'impact': return <Impact key={key} id={focus || system}/>
    default: return null
  }
}
