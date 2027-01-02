import { useLocation, useNavigate } from 'react-router-dom';
import { wantsPacketHistory } from '../navigationState';
import { DetailInstrument } from './DetailInstrument';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { useMemo, useState } from 'react';
import { Select } from '@vrooli/react-component-library/Select/2';
import { StatCard } from '@vrooli/react-component-library/StatCard/1';
import { Progress } from '@vrooli/react-component-library/Progress/1';
import { ArrowDownToLine, ArrowUpToLine, Network } from 'lucide-react';

import { DetailRow } from '../../../shared/components/DetailRow';
import type { MetricsResponse, DetailedMetrics, MetricHistory, ConnectionPool, MetricValue, APIError } from '../../../types';
import { DetailSection, MetricDetailLayout, MetricLineChart } from './MetricDetailViews';
import { formatProtoTimestamp } from '../../../shared/utils/formatters';
import { buildSingleSeriesData } from '../../../shared/utils/chartData';
import { measuredEvidenceIssue, measuredValueInUnit, measuredUnitEvidenceIssue, observationMetadataIssue } from '../metricEvidence';
import { useTimeRange } from '../../../shared/time/TimeRangeContext';
import { Alert } from '@vrooli/react-component-library/Alert/1';
import { metricHistoryChartStatus } from '../metricLineChartModel';

export interface NetworkDetailViewProps { historyLoading?: boolean; metrics: MetricsResponse | null; detailedMetrics: DetailedMetrics | null; metricHistory: MetricHistory | null; historyError?: APIError | null; onBack: () => void; }

const metricLabel = (metric: MetricValue | undefined, unit: string, expectedUnit = unit): string => {
  if (!metric?.state?.case) return 'Not yet sampled';
  if (metric.state.case === 'measured') {
    const value = measuredValueInUnit(metric, expectedUnit);
    return value === undefined ? measuredUnitEvidenceIssue(metric, expectedUnit) ?? 'measured value unavailable' : `${value.toFixed(1)}${unit ? ` ${unit}` : ''}`;
  }
  if (metric.state.case === 'notYetSampledReason') return `Waiting: ${metric.state.value}`;
  return `${metric.state.case}: ${String(metric.state.value || 'unavailable')}`;
};

const observationContext = (metric: MetricValue | undefined): string => {
  if (!metric) return 'Source and observation time unavailable';
  const source = metric.provenance || 'Source unavailable';
  const observed = metric.observedAt ? `Observed ${formatProtoTimestamp(metric.observedAt)}` : 'Observation time unavailable';
  const age = metric.freshnessSeconds > 0 ? `${Math.floor(metric.freshnessSeconds)}s old` : undefined;
  return [source, observed, age].filter(Boolean).join(' · ');
};

const capabilityLabel = (metric: MetricValue | undefined): string => {
  if (!metric?.state?.case) return 'Not yet sampled';
  if (metric.state.case === 'measured') {
    return measuredValueInUnit(metric, 'capability') === undefined
      ? measuredUnitEvidenceIssue(metric, 'capability') ?? measuredEvidenceIssue(metric) ?? 'Unavailable'
      : 'Measured';
  }
  if (metric.state.case === 'notYetSampledReason') return `Waiting: ${metric.state.value}`;
  return `${metric.state.case}: ${String(metric.state.value || 'unavailable')}`;
};

const sectionDescription = (description: string, explanation?: string) => <div className="network-section-heading"><p>{description}</p>{explanation && <details><summary>Chart scope</summary><p>{explanation}</p></details>}</div>;

const TCP_STATE_FIELDS = [
  ['established', 'ESTABLISHED'], ['timeWait', 'TIME_WAIT'], ['closeWait', 'CLOSE_WAIT'],
  ['finWait1', 'FIN_WAIT1'], ['finWait2', 'FIN_WAIT2'], ['synSent', 'SYN_SENT'],
  ['synRecv', 'SYN_RECV'], ['closing', 'CLOSING'], ['lastAck', 'LAST_ACK'],
  ['newSynRecv', 'NEW_SYN_RECV'], ['listen', 'LISTEN'],
] as const;
const EMPTY_INTERFACE_HISTORY: NonNullable<MetricHistory['networkInterfaces']> = {};

function validTcpInventory(total: number | undefined, rows: readonly { value: number }[]): boolean {
  return typeof total === 'number'
    && Number.isSafeInteger(total)
    && total >= 0
    && rows.every(item => Number.isSafeInteger(item.value) && item.value >= 0)
    && rows.reduce((sum, item) => sum + item.value, 0) === total;
}

export const NetworkDetailView = ({ metrics, detailedMetrics, metricHistory, historyError, historyLoading, onBack }: NetworkDetailViewProps) => {
  const { range } = useTimeRange();
  const historyStatus = metricHistoryChartStatus(metricHistory, Boolean(historyError), range.seconds);
  const location = useLocation();
  const navigate = useNavigate();
  const packetsOpen = wantsPacketHistory(location.search);
  const togglePackets = (open: boolean) => {
    const query = new URLSearchParams(location.search);
    if (open) query.set('packets', '1');
    else query.delete('packets');
    void navigate({ pathname: location.pathname, hash: location.hash, search: query.toString() },
      { replace: true, state: location.state, preventScrollReset: true });
  };
  const [selectedInterface, setSelectedInterface] = useState('');
  const networkChartData = useMemo(() => buildSingleSeriesData(metricHistory?.network), [metricHistory?.network]);
  const bandwidthData = useMemo(() => {
    const points = new Map<string, { timestamp: string; ingress?: number; egress?: number; gapBefore?: boolean }>();
    for (const point of metricHistory?.networkBandwidthIn ?? []) {
      const row = points.get(point.timestamp) ?? { timestamp: point.timestamp };
      row.ingress = point.value;
      if (point.gapBefore) row.gapBefore = true;
      points.set(point.timestamp, row);
    }
    for (const point of metricHistory?.networkBandwidthOut ?? []) {
      const row = points.get(point.timestamp) ?? { timestamp: point.timestamp };
      row.egress = point.value;
      if (point.gapBefore) row.gapBefore = true;
      points.set(point.timestamp, row);
    }
    return [...points.values()].sort((a, b) => a.timestamp.localeCompare(b.timestamp));
  }, [metricHistory?.networkBandwidthIn, metricHistory?.networkBandwidthOut]);
  const details = detailedMetrics?.networkDetails;
  const interfaceHistory = metricHistory?.networkInterfaces ?? EMPTY_INTERFACE_HISTORY;
  const interfaceNames = useMemo(() => Object.keys(interfaceHistory).sort((a, b) => a.localeCompare(b)), [interfaceHistory]);
  const activeInterface = useMemo(() => {
    if (interfaceNames.includes(selectedInterface)) return selectedInterface;
    // Prefer a measured, active series over an alphabetically first idle bridge.
    const active = interfaceNames.find(name => {
      const series = interfaceHistory[name];
      return series?.receivePackets.some(point => point.value > 0) || series?.transmitPackets.some(point => point.value > 0);
    });
    return active ?? interfaceNames.find(name => {
      const series = interfaceHistory[name];
      return series?.receivePackets.length || series?.transmitPackets.length;
    }) ?? interfaceNames[0];
  }, [interfaceHistory, interfaceNames, selectedInterface]);
  const interfacePacketData = useMemo(() => {
    if (!activeInterface) return [];
    const selected = interfaceHistory[activeInterface];
    const points = new Map<string, { timestamp: string; receive?: number; transmit?: number; gapBefore?: boolean }>();
    for (const point of selected?.receivePackets ?? []) {
      const row = points.get(point.timestamp) ?? { timestamp: point.timestamp };
      row.receive = point.value;
      if (point.gapBefore) row.gapBefore = true;
      points.set(point.timestamp, row);
    }
    for (const point of selected?.transmitPackets ?? []) {
      const row = points.get(point.timestamp) ?? { timestamp: point.timestamp };
      row.transmit = point.value;
      if (point.gapBefore) row.gapBefore = true;
      points.set(point.timestamp, row);
    }
    return [...points.values()].sort((a, b) => a.timestamp.localeCompare(b.timestamp));
  }, [activeInterface, interfaceHistory]);
  const chartSeries = useMemo(
    () => [networkChartData, bandwidthData, interfacePacketData],
    [networkChartData, bandwidthData, interfacePacketData],
  );
  const tcpStatesMeasured = measuredValueInUnit(details?.capabilities?.tcpStates, 'capability') !== undefined;
  const stateInventory = details?.tcpStates;
  const tcpStates = tcpStatesMeasured && stateInventory
    ? TCP_STATE_FIELDS.map(([field, label]) => ({ state: label, value: stateInventory[field] }))
    : [];
  const tcpStateTotal = stateInventory?.total;
  const tcpStateInventoryValid = tcpStatesMeasured && validTcpInventory(tcpStateTotal, tcpStates);
  const displayedTcpTotal = tcpStateTotal ?? 0;
  const establishedCount = measuredValueInUnit(metrics?.connections, 'count')
    ?? (tcpStateInventoryValid ? stateInventory?.established : undefined);
  const interfaceCount = details?.interfaces?.length ?? 0;
  const portUsageMeasured = details?.portUsage?.status === 'measured' && !observationMetadataIssue(details.portUsage.observedAt, details.portUsage.provenance);
  const coverage = details?.ownership?.attributionCoveragePercent;
  const subhead = detailedMetrics?.timestamp ? `Updated ${formatProtoTimestamp(detailedMetrics.timestamp)}` : undefined;
  return <MetricDetailLayout layoutId="network" title="Network" icon={<Network size={22} />} headline={establishedCount === undefined ? 'Established connections not measured' : `${establishedCount.toLocaleString()} established TCP connections`} subhead={subhead} onBack={onBack} chartSeries={chartSeries} historyStatus={historyStatus}>
    <DetailSection key="connection-history" id="connection-history" placement="trend" initiallyOpen title="Connection history"><DetailInstrument label="TCP" count value={establishedCount}>
          <MetricLineChart status={historyStatus} seriesLabel="established TCP connection" data={networkChartData} lines={[{ dataKey: 'value', name: 'Established TCP connections', color: 'var(--color-primary)' }]} unit="" yDomain={[0, 'auto']} valueDomains={{ value: [0, Number.MAX_VALUE] }} valueFormatter={value => `${Math.round(value).toLocaleString()} connections`} />
        </DetailInstrument></DetailSection>
    <DetailSection key="network-overview" id="network-overview" placement="summary" initiallyOpen title="Current network evidence"><div className="network-overview detail-grid detail-grid-md">{[
      { label: 'Interfaces', value: interfaceCount ? interfaceCount.toLocaleString() : '—', note: 'Native counters' },
      { label: 'Established rate', value: metricLabel(details?.establishedRate, 'connections/s', 'connections/second'), note: 'Latest sample' },
      { label: 'Attribution', value: coverage === undefined ? 'On demand' : `${coverage.toFixed(0)}%`, note: coverage === undefined ? 'Diagnostic snapshot' : 'Bounded snapshot' },
    ].map(stat => <StatCard key={stat.label} label={stat.label} value={stat.value} trend={stat.note} />)}</div></DetailSection>
    <DetailSection key="bandwidth-history" id="bandwidth-history" title="Interface traffic rate">{sectionDescription('Ingress + egress · Mbps', 'Rates sum host-reported interfaces, including virtual and loopback interfaces. Stacked interfaces can double-count traffic; this is not physical-link utilization. Gaps mark missing or invalid samples.')}<SurfaceCard><MetricLineChart status={historyStatus} seriesLabel="interface traffic rate" data={bandwidthData} lines={[{ dataKey: 'ingress', name: 'Ingress', color: 'var(--color-primary)' }, { dataKey: 'egress', name: 'Egress', color: 'var(--color-info)' }]} unit="Mbps" yDomain={[0, 'auto']} valueDomains={{ ingress: [0, Number.MAX_VALUE], egress: [0, Number.MAX_VALUE] }} valueFormatter={value => `${value.toFixed(2)} Mbps`} /></SurfaceCard></DetailSection>
    <DetailSection key="interface-packet-history" id="interface-packet-history" title="Packet rate by interface"
      initiallyOpen={packetsOpen} onOpenChange={togglePackets}>
      {sectionDescription('Receive + transmit · packets/s', 'Select an interface to compare incoming and outgoing packets. Gaps indicate missing readings.')}
      {interfaceNames.length > 0 && <>
        <label htmlFor="network-interface-history-select">Interface</label>
        <Select id="network-interface-history-select" variant="compact" value={activeInterface ?? ''} onValueChange={setSelectedInterface}
        options={interfaceNames.map(name => ({ value: name, label: name }))} />
      </>}
      {interfaceNames.length || historyLoading || historyError || historyStatus !== 'ready'
        ? <MetricLineChart
            status={interfaceNames.length ? historyStatus : historyLoading ? 'loading' : historyError ? 'error' : historyStatus}
            seriesLabel={activeInterface ? `${activeInterface} packet rate` : 'per-interface packet rate'}
            data={interfacePacketData}
            lines={[{ dataKey: 'receive', name: 'Receive', color: 'var(--color-primary)' }, { dataKey: 'transmit', name: 'Transmit', color: 'var(--color-info)' }]}
            unit="packets/s" yDomain={[0, 'auto']}
            valueDomains={{ receive: [0, Number.MAX_VALUE], transmit: [0, Number.MAX_VALUE] }}
            valueFormatter={value => `${value.toLocaleString()} packets/s`} />
        : <p className="text-muted">No per-interface packet rates were measured in this time range.</p>}
    </DetailSection>
    <DetailSection key="network-state" id="network-state" title="Network state">{sectionDescription('Current TCP connection states', 'Bars show each state as a share of the complete TCP inventory.')}<div className="network-state-layout detail-grid detail-grid-md"><SurfaceCard className="flex-col-gap-sm">{tcpStateInventoryValid ? <><div className="network-state-total text-xl font-bold">{displayedTcpTotal.toLocaleString()}<span className="text-dim-xs">TCP entries · all states</span></div><div className="network-state-bars flex-col-gap-sm">{tcpStates.map(item => {
      const share = displayedTcpTotal > 0 ? item.value / displayedTcpTotal * 100 : 0;
      return <div className="network-state-bar" key={item.state}><div className="flex-row-between text-xs text-secondary"><span>{item.state}</span><strong>{item.value.toLocaleString()}</strong></div><Progress label={`${item.state}: ${share.toFixed(1)}% of TCP state inventory`} value={share} showValue={false} size="sm" /></div>;
    })}</div></> : <div className="text-muted">{tcpStatesMeasured ? 'TCP state inventory is inconsistent.' : 'TCP state inventory unavailable.'}</div>}</SurfaceCard><SurfaceCard className="flex-col-gap-sm"><h3 className="section-heading">Network health</h3>{details ? <div className="detail-grid detail-grid-md"><div><DetailRow label="Ingress bandwidth" value={metricLabel(details.bandwidthIn, 'Mbps', 'Mbps')} /><div className="text-dim-xs">{observationContext(details.bandwidthIn)}</div></div><div><DetailRow label="Egress bandwidth" value={metricLabel(details.bandwidthOut, 'Mbps', 'Mbps')} /><div className="text-dim-xs">{observationContext(details.bandwidthOut)}</div></div><DetailRow label="Packet loss" value="Not measured by host collector" /><DetailRow label="DNS health" value="Owned by network-manager" /><DetailRow label="TCP sockets in ephemeral range" value={portUsageMeasured && details.portUsage && details.portUsage.total > 0 ? `${details.portUsage.used} socket${details.portUsage.used === 1 ? '' : 's'} · ${details.portUsage.total} ports in range` : 'Unavailable'} />{!portUsageMeasured && details.portUsage && <div className="text-dim-xs">{details.portUsage.reason || observationMetadataIssue(details.portUsage.observedAt, details.portUsage.provenance) || 'No current observation is available'}</div>}</div> : <div className="text-muted">Network statistics unavailable.</div>}</SurfaceCard></div></DetailSection>
    <DetailSection key="network-verdict" id="network-verdict" title="Network verdict">{sectionDescription('Collector evidence and limitations')}<Alert tone={details?.verdict?.state === 'warning' ? 'warning' : details?.verdict?.state === 'unavailable' ? 'danger' : 'success'} title={details?.verdict?.summary ?? 'Network verdict unavailable'} description={<>{`State: ${details?.verdict?.state ?? 'unavailable'}`}{details?.verdict?.reasons?.length ? <ul>{details.verdict.reasons.map(reason => <li key={reason}>{reason}</li>)}</ul> : null}</>} /></DetailSection>
    <DetailSection key="connection-rates" id="connection-rates" title="Connection flow rates">{sectionDescription('Counter-derived rates · monotonic samples')}<SurfaceCard className="detail-grid detail-grid-md"><DetailRow label="Established" value={metricLabel(details?.establishedRate, 'connections/s', 'connections/second')} /><DetailRow label="TIME_WAIT" value={metricLabel(details?.timeWaitRate, 'connections/s', 'connections/second')} /><DetailRow label="CLOSE_WAIT" value={metricLabel(details?.closeWaitRate, 'connections/s', 'connections/second')} /><DetailRow label="Opened" value={metricLabel(details?.connectionsOpenedRate, 'connections/s', 'connections/second')} /><DetailRow label="Closed" value={metricLabel(details?.connectionsClosedRate, 'connections/s', 'connections/second')} /></SurfaceCard></DetailSection>
    <DetailSection key="interfaces" id="interfaces" title="Interface health">{sectionDescription(`${interfaceCount} host interfaces`)}<SurfaceCard className="overflow-auto">{details?.interfaces?.length ? <table className="data-table"><caption className="rcl-visually-hidden">Network interface counters and rates</caption><thead><tr><th scope="col">Interface</th><th scope="col">State</th><th scope="col"><span className="inline-flex items-center gap-1"><ArrowDownToLine size={14} />Receive</span></th><th scope="col"><span className="inline-flex items-center gap-1"><ArrowUpToLine size={14} />Transmit</span></th><th scope="col">Errors / drops</th></tr></thead><tbody>{details.interfaces.map(iface => <tr key={iface.name}><th scope="row">{iface.name}</th><td><span className={`network-interface-state ${iface.up ? 'is-up' : 'is-down'}`}>{iface.up ? 'up' : 'down'}</span></td><td><div>{metricLabel(iface.receiveBytesPerSecond, 'bytes/s', 'bytes/second')}</div><div className="text-dim-xs">{observationContext(iface.receiveBytesPerSecond)}</div><div>{metricLabel(iface.receivePacketsPerSecond, 'packets/s', 'packets/second')}</div><div className="text-dim-xs">{observationContext(iface.receivePacketsPerSecond)}</div></td><td><div>{metricLabel(iface.transmitBytesPerSecond, 'bytes/s', 'bytes/second')}</div><div className="text-dim-xs">{observationContext(iface.transmitBytesPerSecond)}</div><div>{metricLabel(iface.transmitPacketsPerSecond, 'packets/s', 'packets/second')}</div><div className="text-dim-xs">{observationContext(iface.transmitPacketsPerSecond)}</div></td><td>{metricLabel(iface.receiveErrors, 'errors', 'errors')} / {metricLabel(iface.receiveDrops, 'drops', 'drops')}</td></tr>)}</tbody></table> : <div className="text-muted">Interface counters unavailable.</div>}</SurfaceCard></DetailSection>
    <DetailSection key="ownership" id="ownership" title="Connection ownership"><SurfaceCard className="flex-col-gap-sm">{details?.ownership ? <><div className="card-subtitle">{details.ownership.attributedConnections} of {details.ownership.totalConnections} connections attributed ({details.ownership.attributionCoveragePercent.toFixed(1)}%).{details.ownership.truncated ? ' Result truncated.' : ''}</div>{details.ownership.owners?.length ? <div className="detail-grid detail-grid-sm">{details.ownership.owners.map(owner => <DetailRow key={`${owner.pid}-${owner.processName}`} label={`${owner.processName} (PID ${owner.pid})`} value={`${owner.connections.toLocaleString()} connections`} />)}</div> : <div className="text-muted">No owners returned.</div>}{details.ownership.reason && <div className="text-muted">{details.ownership.reason}</div>}</> : <div className="text-muted">Ownership is available from the bounded diagnostic snapshot.</div>}</SurfaceCard></DetailSection>
    <DetailSection key="topology" id="topology" title="Endpoint topology"><SurfaceCard className="detail-grid detail-grid-sm">{details?.endpoints?.length ? details.endpoints.map(endpoint => <DetailRow key={`${endpoint.scope}-${endpoint.direction}-${endpoint.port}`} label={`${endpoint.direction} ${endpoint.scope} :${endpoint.port}`} value={`${endpoint.connections.toLocaleString()} connections`} />) : <div className="text-muted">No endpoint summary is currently available.</div>}</SurfaceCard></DetailSection>
    <DetailSection key="capabilities" id="capabilities" title="Transport capabilities"><SurfaceCard className="detail-grid detail-grid-md"><DetailRow label="TCP states" value={capabilityLabel(details?.capabilities?.tcpStates)} /><DetailRow label="Interface counters" value={capabilityLabel(details?.capabilities?.interfaceCounters)} /><DetailRow label="Transport counters" value={capabilityLabel(details?.capabilities?.transportCounters)} /><DetailRow label="Ownership" value={capabilityLabel(details?.capabilities?.ownership)} /><DetailRow label="Endpoints" value={capabilityLabel(details?.capabilities?.endpoints)} /></SurfaceCard></DetailSection>
    {details?.connectionPools && details.connectionPools.length > 0 && <DetailSection key="connection-pools" id="connection-pools" title="Connection pools"><div className="metric-grid-auto">{details.connectionPools.map((pool: ConnectionPool) => <SurfaceCard key={pool.name} variant="inset" padding="compact" data-testid={`connection-pool-${pool.name}`}><div className="text-bright mb-sm">{pool.name}</div><div className="text-dim-xs">Active: {pool.active} · Idle: {pool.idle}</div><div className="text-dim-xs">Waiting: {pool.waiting} / Max {pool.maxSize}</div><div className="text-dim-xs">Leak risk: {pool.leakRisk}</div></SurfaceCard>)}</div></DetailSection>}
  </MetricDetailLayout>;
};
