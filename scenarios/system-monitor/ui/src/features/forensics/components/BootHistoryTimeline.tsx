import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import type { BootHistoryReport, ForensicsEnvelope } from '../types';
import { classifyShutdown, shutdownLabel } from '../utils/classifyShutdown';
import { formatBootDuration } from '../utils/formatBootDuration';
import { NotProvisionedCard } from './NotProvisionedCard';
import { Timeline } from '@vrooli/react-component-library/Timeline/1';

interface BootHistoryTimelineProps {
  envelope: ForensicsEnvelope<BootHistoryReport>;
}

export const BootHistoryTimeline = ({ envelope }: BootHistoryTimelineProps) => {
  if (!envelope.available || !envelope.data) {
    return <NotProvisionedCard title="Boot History" reason={envelope.reason} />;
  }
  const { boots } = envelope.data;
  return (
    <SurfaceCard className="p-md">
      <div className="font-bold mb-sm">
        Boot History
      </div>
      {boots.length === 0 ? (
        <div className="text-sm text-muted">No boot records available.</div>
      ) : (
        <Timeline events={boots.map(boot => ({
          label: `Boot ${boot.index}`,
          detail: `${boot.bootId.slice(0, 8) || '—'} · ${formatBootDuration(boot.firstEntry, boot.lastEntry)} · ${shutdownLabel(classifyShutdown(boot))}`,
        }))} />
      )}
    </SurfaceCard>
  );
};
