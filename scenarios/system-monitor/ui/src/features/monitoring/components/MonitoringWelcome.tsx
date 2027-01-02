import { Play, Terminal } from 'lucide-react';
import { ActionButton } from '../../../shared/components/ActionButton';
import { useSingleFlightAction } from '../../../shared/hooks/useSingleFlightAction';
import { AgentHandoff } from '../../agents/AgentHandoff';
import './MonitoringWelcome.css';

export function MonitoringWelcome({ start, checking }: { start: () => Promise<void>; checking: boolean }) {
  const { pending, run } = useSingleFlightAction(start);
  return <section className="monitor-welcome" aria-labelledby="welcome-title">
    <div className="monitor-welcome__intro">
      <div>
        <span className="monitor-welcome__label">Vega / This machine</span>
        <h1 id="welcome-title">What’s using your machine?</h1>
        <p>Start collecting readings to see which processes use the most CPU and memory. You can pause monitoring from the controls in the header.</p>
        <ActionButton type="button" size="md" variant="primary" icon={<Play size={16} />} disabled={pending || checking} onClick={() => { void run(); }}>
          {pending ? 'Starting…' : 'Start monitoring'}
        </ActionButton>
      </div>
      <svg aria-hidden="true" viewBox="-160 -145 320 290" fill="none" stroke="currentColor" strokeLinecap="round">
        <circle r="128" strokeDasharray="1 7" opacity=".36" />
        <circle r="111" opacity=".19" />
        <circle r="92" opacity=".28" strokeDasharray="1 5" strokeWidth="6" />
        <circle r="76" opacity=".35" />
        <circle r="64" fill="currentColor" fillOpacity=".055" strokeOpacity=".25" />
        <g strokeWidth="2">
          <path d="M-111 0A111 111 0 0 1 0 -111" />
          <path d="M76 0A76 76 0 0 1 0 76" />
        </g>
        <g fill="currentColor"><circle cy="-111" r="4"/><circle cy="76" r="3"/></g>
        <path d="M-45 0h21l11-29 20 58 12-29h26" strokeWidth="5" strokeLinejoin="round" />
      </svg>
    </div>
    <div className="monitor-welcome__guide">
      <Terminal aria-hidden="true" />
      <div><h2>Working with a coding agent?</h2><p>Copy a troubleshooting prompt or a reusable skill.</p></div>
      <div className="monitor-welcome__actions"><AgentHandoff /></div>
    </div>
  </section>;
}
