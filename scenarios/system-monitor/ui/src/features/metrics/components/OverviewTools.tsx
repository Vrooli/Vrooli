import { useState, type MouseEventHandler, type ReactNode } from 'react';
import { Database, Search } from 'lucide-react';
import './OverviewTools.css';

export interface OverviewToolsProps {
  announcement?: string;
  deviceGraph?: ReactNode;
  deviceGraphStatus?: string;
  showRoutes?: boolean;
  onInfrastructureClick?: MouseEventHandler<HTMLAnchorElement>;
  onInvestigationsClick?: MouseEventHandler<HTMLAnchorElement>;
}

/** Secondary investigation paths, kept available without competing with live evidence. */
export function OverviewTools({
  announcement,
  deviceGraph,
  deviceGraphStatus,
  showRoutes = true,
  onInfrastructureClick,
  onInvestigationsClick,
}: OverviewToolsProps) {
  const [hasOpened, setHasOpened] = useState(false);
  return (
    <section aria-labelledby="dashboard-workspaces-heading" className="overview-workspaces flex-col-gap-sm m-0 text-sm">
      <h3 id="dashboard-workspaces-heading" className="rcl-visually-hidden">Diagnosis tools</h3>
      {showRoutes && <nav className="overview-workspaces__links" aria-label="Diagnosis tools">
        <a className="flex-row-center gap-sm min-w-0" href="#infrastructure-workspace" onClick={onInfrastructureClick}>
          <Database aria-hidden="true" /><span>Infrastructure</span>
        </a>
        <a className="flex-row-center gap-sm min-w-0" href="#investigations-workspace" onClick={onInvestigationsClick}>
          <Search aria-hidden="true" /><span>Investigations</span>
        </a>
      </nav>}
      {deviceGraph && <details className="overview-workspaces__inventory" onToggle={event => { if (event.currentTarget.open) setHasOpened(true); }}>
        <summary className="flex-row-between gap-md text-secondary">
          <span>Device inventory</span>
          {deviceGraphStatus && <span className="overview-workspaces__status text-dim-xs text-right" aria-live="polite" aria-atomic="true">{deviceGraphStatus}</span>}
        </summary>
        {hasOpened && <div className="overview-workspaces__graph">{deviceGraph}</div>}
      </details>}
      <span className="rcl-visually-hidden" role="status" aria-atomic="true">{announcement}</span>
    </section>
  );
}
