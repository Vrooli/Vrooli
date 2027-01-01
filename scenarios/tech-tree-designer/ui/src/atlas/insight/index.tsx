import { useMemo } from 'react'
import { useAtlas } from '../context'
import { Capture } from './Capture'
import { Contributors } from './Contributors'
import { Knowledge } from './Knowledge'
import { understand } from './records'
import './insight.css'

function Notebook() {
  const {panel,tiles,links,docs,systems,world} = useAtlas()
  const data = useMemo(() => understand({tiles,links,docs,systems,world}),[tiles,links,docs,systems,world])
  return panel === 'briefs' ? <Contributors data={data}/> : <Knowledge data={data}/>
}

export function InsightPanel() {
  const {panel} = useAtlas()
  if (panel === 'capture') return <Capture/>
  return panel === 'briefs' || panel === 'knowledge' ? <Notebook/> : null
}
