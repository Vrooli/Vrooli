import { timestampDate } from '@bufbuild/protobuf/wkt';
import type { DeviceGraph, GraphDevice, GraphSubsystem, RungState } from '../../../types';
import { Skeleton } from '@vrooli/react-component-library/Skeleton/1';
import { LOADING_INDICATOR_DELAY_MS } from '../../../shared/asyncPresentation';
import { usePendingIndicator } from '../../../shared/hooks/usePendingIndicator';
import { ActionButton } from '../../../shared/components/ActionButton';
import './DeviceGraphPanel.css';

interface DeviceGraphPanelProps {
  graph: DeviceGraph | null;
  error?: string;
  loading?: boolean;
  onRetry?: () => void | Promise<void>;
}

const RUNG_LABELS = ['identity', 'telemetry', 'evidence', 'control', 'anticipation'];
const GRADE_LABELS: Record<number, string> = {
  0: 'unspecified',
  1: 'measured',
  2: 'unmeasurable',
  3: 'unavailable',
  4: 'not applicable',
};

function rungLabel(rung: RungState): string {
  return RUNG_LABELS[rung.rung] ?? 'unknown rung';
}

function RungList({ rungs }: { rungs: RungState[] }) {
  return (
    <ul className="device-graph-panel__rungs flex-col-gap-sm m-0 p-0">
      {rungs.map((rung, index) => (
        <li className="flex flex-wrap gap-sm text-xs" key={`${rung.rung}-${index}`}>
          <span>{rungLabel(rung)}</span>
          <strong className="text-accent">{GRADE_LABELS[rung.grade] ?? 'unknown'}</strong>
          {rung.reason ? <small className="text-muted">{rung.reason}</small> : null}
        </li>
      ))}
    </ul>
  );
}

function DeviceEntry({ device }: { device: GraphDevice }) {
  const readings = Object.entries(device.readings);
  return (
    <article className="device-graph-panel__device min-w-0 flex-col-gap-sm">
      <div>
        <strong>{device.model || device.vendor || device.id || 'Unnamed device'}</strong>
        <span className="text-dim-xs">{device.class || 'device'} · {device.id}</span>
      </div>
      {readings.length > 0 ? (
        <dl className="device-graph-panel__readings flex-col-gap-sm m-0 font-mono">
          {readings.map(([name, value]) => <div className="flex-row-between gap-sm text-xs" key={name}><dt>{name}</dt><dd className="text-accent">{value}</dd></div>)}
        </dl>
      ) : null}
      <RungList rungs={device.rungs} />
    </article>
  );
}

function SubsystemEntry({ subsystem }: { subsystem: GraphSubsystem }) {
  return (
    <article className="device-graph-panel__device min-w-0 flex-col-gap-sm">
      <strong>{subsystem.name}</strong>
      <span className="text-dim-xs">graded subsystem</span>
      <RungList rungs={subsystem.rungs} />
    </article>
  );
}

export const DeviceGraphPanel = ({ graph, error, loading = false, onRetry }: DeviceGraphPanelProps) => {
  const showPending = usePendingIndicator(loading, LOADING_INDICATOR_DELAY_MS);
  const collectedAt = graph?.collectedAt ? timestampDate(graph.collectedAt).toLocaleTimeString() : undefined;
  return (
    <section className="device-graph-panel flex-col-gap-md p-md" data-initial-loading={loading && !graph ? '' : undefined} aria-label="Device graph">
      {graph ? <div className="device-graph-panel__header flex-row-between flex-wrap gap-sm"><span className="text-dim-xs">{graph.platform || 'unknown platform'} · collected {collectedAt ?? 'unknown'}</span></div> : null}
      {loading && !graph && showPending ? <div className="device-graph-panel__loading flex-col-gap-md" role="status" aria-label="Loading device graph" aria-busy="true">
        <Skeleton aria-hidden="true" label="Loading device inventory" />
        <Skeleton aria-hidden="true" label="Loading device inventory" />
        <Skeleton aria-hidden="true" label="Loading device inventory" />
      </div> : null}
      {error ? <div className="flex-row-between flex-wrap gap-sm">
        <p className="m-0" role="status">Refresh failed: {error}{graph ? ' Showing the last received graph.' : ''}</p>
        {onRetry && <ActionButton type="button" variant="secondary" disabled={loading} onClick={() => { void onRetry(); }} pending={showPending} pendingLabel="Retrying…">Retry</ActionButton>}
      </div> : null}
      {graph && !graph.available ? <p role="status">Device graph unavailable: {graph.unavailableReason || 'the host did not provide a graph'}.</p> : null}
      {graph?.available ? (
        <div className="device-graph-panel__list flex-col-gap-sm">
          {graph.devices.map(device => <DeviceEntry key={device.id} device={device} />)}
          {graph.subsystems.map(subsystem => <SubsystemEntry key={subsystem.name} subsystem={subsystem} />)}
          {graph.devices.length === 0 && graph.subsystems.length === 0 ? <p>No graded devices were observed.</p> : null}
        </div>
      ) : null}
    </section>
  );
};
