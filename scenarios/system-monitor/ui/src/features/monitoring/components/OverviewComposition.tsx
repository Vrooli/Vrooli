import type { ReactNode } from 'react';
import './OverviewComposition.css';

interface OverviewCompositionProps {
  signals?: ReactNode;
  chronology?: ReactNode;
  workspaces?: ReactNode;
  localOnly?: ReactNode;
  readingsFrozen?: boolean;
}

type Region = 'signals' | 'chronology' | 'workspaces' | 'local';

const slot = (name: Region, content: ReactNode | undefined, frozen = false) =>
  content == null ? null : <div key={name} className={`overview-composition__${name}${frozen ? ' evidence-stale' : ''}`}>{content}</div>;

/** One semantic reading order, arranged as a diagnostic grid on wider screens. */
export function OverviewComposition({ signals, chronology, workspaces, localOnly, readingsFrozen = false }: OverviewCompositionProps) {
  const hasSupport = localOnly != null || workspaces != null;
  return (
    <div
      className="overview-composition"
      data-testid="overview-composition"
    >
      {slot('signals', signals, readingsFrozen)}
      {slot('chronology', chronology, readingsFrozen)}
      {hasSupport && (
        <aside className="overview-composition__context" aria-label="Supporting diagnostics">
          {slot('local', localOnly, readingsFrozen)}
          {slot('workspaces', workspaces)}
        </aside>
      )}
    </div>
  );
}
