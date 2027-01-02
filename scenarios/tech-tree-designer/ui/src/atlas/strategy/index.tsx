import { useAtlas } from '../context'
import { ProofPanel } from './Proof'
import { Routes } from './Routes'
import { ValuePanel } from './Value'
import './routes.css'

export { ValueSummary } from './Value'

export function StrategyPanel() {
  const { panel, focus } = useAtlas()
  switch (panel) {
    case 'routes': return <Routes key={focus} />
    case 'value': return <ValuePanel key={focus} />
    case 'proof':
    case 'contracts': return <ProofPanel key={panel + focus} />
    default: return null
  }
}
