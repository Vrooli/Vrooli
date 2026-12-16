import { DetailRow } from '../../../shared/components/DetailRow';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { Progress } from '@vrooli/react-component-library/Progress/1';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import { formatTimeLabel, getUtilizationTone } from '../../../shared/utils/formatters';
import { formatMetricValueLabel, observationMetadataIssue, platformInapplicableReason } from '../metricEvidence';
import { DetailSection } from './MetricDetailViews';
import type { DetailedMetrics, StorageIOInfo } from '../../../types';
import './DiskProgress.css';

const storageMetricLabel = (metric: StorageIOInfo['readRate'], unit: string): string =>
  formatMetricValueLabel(metric, {
    decimals: 2,
    suffix: unit ? ` ${unit}` : '',
    missing: 'Not yet sampled',
    waiting: 'Waiting',
    unsupported: 'Not collected',
    failed: 'Unavailable',
    includeProvenance: false,
    expectedUnit: unit,
  });

export function DiskStorageOverview({ detailedMetrics, storageIO }: {
  detailedMetrics: DetailedMetrics | null;
  storageIO?: StorageIOInfo | null;
}) {
  const fileDescriptors = detailedMetrics?.systemDetails?.fileDescriptors;
  const showFileDescriptors = Boolean(fileDescriptors && !platformInapplicableReason(fileDescriptors.reason));
  const fileDescriptorsMeasured = fileDescriptors?.status === 'measured'
    && !observationMetadataIssue(fileDescriptors.observedAt, fileDescriptors.provenance)
    && Number.isInteger(fileDescriptors.used) && fileDescriptors.used >= 0
    && Number.isInteger(fileDescriptors.max) && fileDescriptors.max > 0 && fileDescriptors.used <= fileDescriptors.max
    && getUtilizationTone(fileDescriptors.percent) !== undefined;
  const watchers = detailedMetrics?.systemDetails?.inotifyWatchers;
  const showWatchers = Boolean(watchers && !platformInapplicableReason(watchers.reason));
  const watchersMeasured = watchers?.supported === true && watchers.status === 'measured'
    && !observationMetadataIssue(watchers.observedAt, watchers.provenance)
    && Number.isInteger(watchers.watchesUsed) && watchers.watchesUsed >= 0
    && Number.isInteger(watchers.watchesMax) && watchers.watchesMax > 0 && watchers.watchesUsed <= watchers.watchesMax
    && Number.isInteger(watchers.instancesUsed) && watchers.instancesUsed >= 0
    && Number.isInteger(watchers.instancesMax) && watchers.instancesMax > 0 && watchers.instancesUsed <= watchers.instancesMax
    && getUtilizationTone(watchers.watchesPercent) !== undefined
    && getUtilizationTone(watchers.instancesPercent) !== undefined;
  const watchPercent = watchers && getUtilizationTone(watchers.watchesPercent) !== undefined ? watchers.watchesPercent : undefined;
  const instancePercent = watchers && getUtilizationTone(watchers.instancesPercent) !== undefined ? watchers.instancesPercent : undefined;

  return (
    <DetailSection id="storage-overview" title="Storage overview">
      <div className="metric-grid-auto-lg">
        <SurfaceCard className="flex-col-gap-md">
          <h3 className="section-heading">I/O snapshot</h3>
          <div className="card-subtitle">Queue depth sums physical devices · CPU I/O wait unavailable</div>
          {storageIO ? (
            <div className="detail-grid detail-grid-md">
              <DetailRow label="Disk Queue Depth" value={storageMetricLabel(storageIO.diskQueueDepthState, 'requests')} />
              <DetailRow label="I/O Wait" value={storageMetricLabel(storageIO.ioWaitState, '%')} valueColor="var(--color-warning)" />
              <DetailRow label="Read Throughput" value={storageMetricLabel(storageIO.readRate, 'MB/s')} />
              <DetailRow label="Write Throughput" value={storageMetricLabel(storageIO.writeRate, 'MB/s')} />
            </div>
          ) : <div className="text-muted">Storage I/O metrics unavailable.</div>}
        </SurfaceCard>

        {showFileDescriptors && fileDescriptors && (
          <SurfaceCard className="flex-col-gap-md">
            <div>
              <h3 className="section-heading">File Descriptor Utilization</h3>
              <div className="card-subtitle">
                {fileDescriptorsMeasured
                  ? `Tracks open file handles across the host · ${fileDescriptors.provenance} · ${fileDescriptors.observedAt ? formatTimeLabel(timestampDate(fileDescriptors.observedAt).toISOString()) : 'time unavailable'}`
                  : `Unavailable: ${fileDescriptors.reason || 'a current, sourced observation is missing'}`}
              </div>
            </div>
            {fileDescriptorsMeasured ? <>
              <div className="utilization-header flex-row-between gap-sm">
                <div className="utilization-value-lg text-xl font-semibold">{fileDescriptors.used.toLocaleString()} / {fileDescriptors.max.toLocaleString()}</div>
                <div className="utilization-percent text-lg font-semibold" data-utilization={getUtilizationTone(fileDescriptors.percent) ?? 'neutral'}>{fileDescriptors.percent.toFixed(1)}%</div>
              </div>
              <Progress className="disk-detail__utilization" label="File descriptor utilization" value={fileDescriptors.percent} showValue={false} size="sm" tone={getUtilizationTone(fileDescriptors.percent) ?? 'accent'} />
              <div className="text-dim-xs">Sustained values above 80% risk "too many open files" errors during heavy disk activity.</div>
            </> : <div className="text-muted" role="status">File descriptor capacity is unavailable.</div>}
          </SurfaceCard>
        )}

        {showWatchers && watchers && (
          <SurfaceCard className="flex-col-gap-md">
            <div>
              <h3 className="section-heading">Inotify Watcher Utilization</h3>
              <div className="card-subtitle">Kernel file watcher instances and watch descriptors in use</div>
            </div>
            {watchersMeasured ? <>
              <div className="utilization-header flex-row-between gap-sm">
                <div className="utilization-value-lg text-lg">{watchers.watchesUsed.toLocaleString()} / {watchers.watchesMax.toLocaleString()} watches</div>
                <div className="utilization-percent text-lg font-semibold" data-utilization={watchPercent === undefined ? 'neutral' : getUtilizationTone(watchPercent) ?? 'neutral'}>
                  {watchPercent !== undefined ? `${watchPercent.toFixed(1)}%` : '—'}
                </div>
              </div>
              {watchPercent !== undefined && <Progress className="disk-detail__utilization" label="Inotify watch utilization" value={watchPercent} showValue={false} size="sm" tone={getUtilizationTone(watchPercent) ?? 'accent'} />}
              <div className="utilization-header flex-row-between gap-sm text-dim-xs">
                <span>Instances: {watchers.instancesUsed.toLocaleString()} / {watchers.instancesMax.toLocaleString()}</span>
                <span className="utilization-percent" data-utilization={instancePercent === undefined ? 'neutral' : getUtilizationTone(instancePercent) ?? 'neutral'}>{instancePercent !== undefined ? `${instancePercent.toFixed(1)}%` : '—'}</span>
              </div>
              <div className="text-dim-xs">Keep watcher usage below 80% to avoid hitting Linux inotify limits that break file watchers and dev servers.</div>
            </> : <div className="card-subtitle">{watchers.reason ? `Unavailable: ${watchers.reason}` : 'Inotify watcher metrics are unavailable.'}</div>}
          </SurfaceCard>
        )}
      </div>
    </DetailSection>
  );
}
