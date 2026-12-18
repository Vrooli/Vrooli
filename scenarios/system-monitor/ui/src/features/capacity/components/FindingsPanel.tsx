import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { formatBytes } from '../../../shared/utils/formatters';
import type { CapacityFinding } from '../types';
import { ActionButton } from '../../../shared/components/ActionButton';
import { Alert } from '@vrooli/react-component-library/Alert/1';
import { StatusBadge } from '@vrooli/react-component-library/StatusBadge/1';
import './FindingsPanel.css';


interface FindingsPanelProps {
  findings: CapacityFinding[];
  available: boolean;
  error?: string | null;
  hasPreviousRead: boolean;
  onRetry: () => void;
}

const CLASS_LABEL: Record<string, string> = {
  unclaimed: 'Not reserved',
  over_claim: 'Over reserved',
  claimed: 'Reserved',
};

// Classification, worker membership and measured bytes can change on one claim.
// Bind rows to the logical claim/process rather than those mutable observations.
const findingKey = (finding: CapacityFinding) => JSON.stringify([
  finding.resourceKind,
  finding.gpuIndex ?? null,
  finding.claimId
    ? ['claim', finding.claimId]
    : finding.pid
      ? ['process', finding.pid]
      : ['owner', finding.ownerKind, finding.ownerId, finding.class, finding.processName, [...finding.pids].sort((a, b) => a - b)],
]);

/**
 * The reconciliation panel: observed GPU consumers classified against the
 * ledger. Unclaimed/over-claim findings are warnings (the adoption-tracker
 * signal); claimed findings are informational. Surfaces sensing unavailability
 * honestly rather than implying "no consumers".
 */
export const FindingsPanel = ({ findings, available, error, hasPreviousRead, onRetry }: FindingsPanelProps) => {
  if (error && !hasPreviousRead) {
    return (
      <Alert
        tone="danger"
        title="Reconciliation unavailable"
        description={`${error} No successful read; consumer status is unknown.`}
        actions={<ActionButton type="button" onClick={onRetry}>Retry</ActionButton>}
      />
    );
  }

  if (!available) {
    return <Alert tone="info" title="GPU sensing unavailable" description="Consumer status is unknown on this host." />;
  }

  return (
    <SurfaceCard className="p-md">
      {error && (
        <Alert
          tone="warning"
          title="Showing previous read"
          description={`${error} This result may be stale.`}
          actions={<ActionButton type="button" onClick={onRetry}>Retry</ActionButton>}
        />
      )}
      {findings.length === 0
        ? <p className="text-sm text-muted">{error ? 'No findings in the previous read.' : 'No GPU consumers above the tracking threshold.'}</p>
        : <ul className="findings-panel__list">
        {findings.map((finding) => {
          const isWarn = finding.severity === 'warn';
          return (
            <li
              key={findingKey(finding)}
              className="finding-item"
            >
              <StatusBadge tone={isWarn ? 'warning' : 'neutral'}>
                {CLASS_LABEL[finding.class] ?? finding.class}
              </StatusBadge>
              <span className="findings-panel__message">
                {finding.message || `${finding.ownerId} — ${formatBytes(Number(finding.observedBytes))}`}
              </span>
            </li>
          );
        })}
      </ul>}
    </SurfaceCard>
  );
};
