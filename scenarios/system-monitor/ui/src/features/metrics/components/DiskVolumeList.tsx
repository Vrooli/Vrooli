import { Progress } from '@vrooli/react-component-library/Progress/1';
import { HardDrive, CheckCircle2 } from 'lucide-react';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { getUtilizationTone } from '../../../shared/utils/formatters';
import './DiskProgress.css';
import type { DiskPartitionInfo } from '../../../types';
import { diskUsageEvidenceIssue, observationMetadataIssue } from '../metricEvidence';

interface DiskVolumeListProps {
  partitions: DiskPartitionInfo[];
  selectedMount: string;
  loading: boolean;
  hasResponse: boolean;
  error?: string | null;
  onSelect: (mount: string) => void;
}

/** Current capacity by mounted filesystem. Historical I/O remains a separate physical-device signal. */
export function DiskVolumeList({ partitions, selectedMount, loading, hasResponse, error, onSelect }: DiskVolumeListProps) {
  if (partitions.length === 0) {
    return (
      <SurfaceCard className="text-muted" role={error ? 'alert' : 'status'}>
        {!hasResponse && loading
          ? 'Loading mounted volumes…'
          : error
            ? `Volume inventory unavailable: ${error}`
            : hasResponse
              ? 'No mounted volumes were returned.'
              : 'Mounted volume data has not been received.'}
      </SurfaceCard>
    );
  }

  return (
    <div className="disk-volumes" role="group" aria-label="Mounted volumes">
      {partitions.map(partition => {
        const isActive = partition.mountPoint === selectedMount;
        const issue = diskUsageEvidenceIssue({
          used: partition.usedBytes,
          total: partition.sizeBytes,
          percent: partition.usePercent,
          available: partition.availableBytes,
          status: partition.status,
          provenance: partition.provenance,
          observedAt: partition.observedAt,
          freshnessBudgetSeconds: partition.freshnessBudgetSeconds,
        });
        const measured = partition.status === 'measured' && !issue;
        const percent = measured ? partition.usePercent : 0;
        const identity = [partition.device, partition.filesystemType].filter(Boolean).join(' · ');
        return (
          <button
            key={`${partition.device}-${partition.mountPoint}`}
            type="button"
            className="disk-partition-button"
            aria-pressed={isActive}
            onClick={() => { onSelect(partition.mountPoint); }}
            disabled={loading && isActive}
          >
            <span className="disk-volume-title">
              {isActive ? <CheckCircle2 size={18} aria-hidden="true" /> : <HardDrive size={18} aria-hidden="true" />}
              <span className="text-bright font-semibold">{partition.mountPoint}</span>
              <span className={`text-sm ${measured ? 'text-bright' : 'text-muted'} utilization-percent`} data-utilization={measured ? getUtilizationTone(percent) ?? 'neutral' : undefined}>
                {measured ? `${percent.toFixed(1)}%` : partition.reason ? 'Unavailable' : 'Not sampled'}
              </span>
            </span>
            {identity && <span className="text-dim-xs">{identity}</span>}
            {measured && (
              <Progress
                className="disk-detail__utilization"
                label={`${partition.mountPoint} disk utilization`}
                value={percent}
                showValue={false}
                size="sm"
                tone={getUtilizationTone(percent) ?? 'accent'}
              />
            )}
            <span className="disk-volume-space text-dim-xs">
              {measured
                ? <><span>{partition.usedHuman} of {partition.sizeHuman} used</span><span>{partition.availableHuman} available</span></>
                : <span role="status">{partition.reason || issue || observationMetadataIssue(partition.observedAt, partition.provenance) || 'Capacity not measured'}</span>}
            </span>
          </button>
        );
      })}
    </div>
  );
}
