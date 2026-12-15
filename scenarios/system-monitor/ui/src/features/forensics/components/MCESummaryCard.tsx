import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import type { ForensicsEnvelope, MCEReport } from '../types';
import { NotProvisionedCard } from './NotProvisionedCard';

interface MCESummaryCardProps {
  envelope: ForensicsEnvelope<MCEReport>;
}

export const MCESummaryCard = ({ envelope }: MCESummaryCardProps) => {
  if (!envelope.available || !envelope.data) {
    return <NotProvisionedCard title="Machine Check Errors" reason={envelope.reason} />;
  }
  const { window, uncorrected, corrected, rawSummary } = envelope.data;
  const errorClass = uncorrected > 0
    ? 'text-error'
    : corrected > 0
      ? 'text-warning'
      : 'text-success';
  return (
    <SurfaceCard className="p-md">
      <div className="font-bold mb-sm">
        Machine Check Errors
      </div>
      <div className="text-xs text-muted mb-sm">
        Window: {window}
      </div>
      <div className="flex-row-center gap-md">
        <div>
          <div className="text-xs text-muted">Uncorrected</div>
          <div className={`text-xl font-bold ${errorClass}`}>
            {uncorrected}
          </div>
        </div>
        <div>
          <div className="text-xs text-muted">Corrected</div>
          <div className="mce-summary__corrected">{corrected}</div>
        </div>
      </div>
      {rawSummary && (
        <details className="mce-summary__raw">
          <summary className="text-xs text-muted mce-summary__toggle">
            Raw summary
          </summary>
          <pre
            className="text-xs forensics-raw-summary"
          >
            {rawSummary}
          </pre>
        </details>
      )}
    </SurfaceCard>
  );
};
