import type { ReactNode } from 'react';
import { ChevronDown, ChevronUp } from 'lucide-react';
import type { InfrastructureMonitorData, SystemHealth, ServiceHealth, ConnectionPool, MetricValue } from '../../../types';
import { getUtilizationTone } from '../../../shared/utils/formatters';
import { measuredValueInUnit } from '../../metrics/metricEvidence';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { MetricSourceFailureNotice } from '../../metrics/components/MetricSourceFailureNotice';
import { LoadingSkeleton } from '../../../shared/components/LoadingSkeleton';
import './monitoring.css';

type InfrastructureTone = 'success' | 'warning' | 'danger' | 'unknown';
const healthTone = (healthy?: boolean): InfrastructureTone => healthy === undefined ? 'unknown' : healthy ? 'success' : 'danger';
const certificateTone = (status: string, daysToExpiry: number): InfrastructureTone => {
  const normalized = status.toLowerCase();
  if (['invalid', 'expired', 'revoked', 'error', 'failed'].includes(normalized)) return 'danger';
  if (!Number.isFinite(daysToExpiry)) return 'unknown';
  if (daysToExpiry < 15) return 'danger';
  if (daysToExpiry < 45 || normalized === 'expiring' || normalized === 'warning') return 'warning';
  return normalized === 'valid' ? 'success' : 'unknown';
};
const count = (value?: MetricValue) => {
  const measured = measuredValueInUnit(value, 'count');
  return measured !== undefined && Number.isSafeInteger(measured) && measured >= 0 ? measured : undefined;
};

const InfrastructureRow = ({ label, detail, tone, status }: {
  label: string;
  detail: string;
  tone: InfrastructureTone;
  status: ReactNode;
}) => (
  <div className="pool-item" data-tone={tone}>
    <div><div>{label}</div><div className="text-dim-xs">{detail}</div></div>
    {status}
  </div>
);

interface InfrastructureMonitorProps {
  state:
    | { kind: 'loading' }
    | { kind: 'unavailable'; message: string }
    | { kind: 'current'; data: InfrastructureMonitorData }
    | { kind: 'stale'; data: InfrastructureMonitorData; message: string };
  isExpanded: boolean;
  onToggle: () => void;
  onRetry: () => void | Promise<void>;
  systemHealth?: SystemHealth | null;
}

export const InfrastructureMonitor = ({ state, isExpanded, onToggle, onRetry, systemHealth }: InfrastructureMonitorProps) => {
  const currentTone = (tone: InfrastructureTone): InfrastructureTone => state.kind === 'stale' ? 'unknown' : tone;
  const fdInfo = systemHealth?.fileDescriptors;
  const inotifyWatchers = systemHealth?.inotifyWatchers;
  const apiProcessGoroutines = systemHealth?.apiProcessGoroutines;
  const watcherPercent = inotifyWatchers && inotifyWatchers.supported ? inotifyWatchers.watchesPercent : undefined;
  const watcherInstancePercent = inotifyWatchers && inotifyWatchers.supported ? inotifyWatchers.instancesPercent : undefined;

  return (
    <SurfaceCard className="monitoring-panel collapsible" role="region" aria-labelledby="infrastructure-monitor-title">
      <h2 className={`monitor-heading ${isExpanded ? 'monitor-panel-header-expanded' : ''}`}>
        <button id="infrastructure-monitor-title" type="button" className="panel-header monitor-panel-header" aria-expanded={isExpanded} onClick={onToggle}>
          <span>Infrastructure</span>
          <span className="expand-arrow text-accent" aria-hidden="true">
            {isExpanded ? <ChevronUp size={20} /> : <ChevronDown size={20} />}
          </span>
        </button>
      </h2>

      {isExpanded && (
        <div className="panel-content">
          {state.kind === 'loading' ? (
            <div className="monitor-loading" role="status" aria-label="Loading infrastructure" aria-busy="true">
              <LoadingSkeleton variant="simple" label="Loading infrastructure" />
            </div>
          ) : state.kind === 'unavailable' ? (
            <MetricSourceFailureNotice
              failures={[{ source: 'Infrastructure data', message: state.message, hasPreviousData: false }]}
              onRetry={onRetry}
            />
          ) : (
            <>
              {state.kind === 'stale' && <MetricSourceFailureNotice
                failures={[{ source: 'Infrastructure data', message: state.message, hasPreviousData: true }]}
                onRetry={onRetry}
              />}
            <div>
              <div className="monitor-grid">
                {state.data.databasePools?.length ? <div className="monitor-section">
                  <h3 className="monitor-section-heading">Database pools</h3>
                  <div className="pool-list">{state.data.databasePools.map((pool: ConnectionPool) => {
                    const health = typeof pool.healthy === 'boolean' ? pool.healthy : undefined;
                    const tone = currentTone(healthTone(health));
                    return <InfrastructureRow
                      key={pool.name}
                      label={pool.name}
                      detail={`Active: ${pool.active} | Idle: ${pool.idle} | Max: ${pool.maxSize}`}
                      tone={tone}
                      status={<span className="monitoring-tone" role="img" aria-label={`${pool.name} health: ${state.kind === 'stale' ? 'Stale' : health === undefined ? 'Unknown' : health ? 'Healthy' : 'Unhealthy'}`} data-tone={tone}>●</span>}
                    />;
                  })}</div>
                </div> : null}
                {state.data.httpClientPools?.length ? <div className="monitor-section">
                  <h3 className="monitor-section-heading">HTTP client pools</h3>
                  <div className="pool-list">{state.data.httpClientPools.map((pool: ConnectionPool) => {
                    const health = typeof pool.healthy === 'boolean' ? pool.healthy : undefined;
                    const risk = pool.leakRisk?.trim();
                    const riskTone: InfrastructureTone = risk === 'low' ? 'success' : risk === 'high' ? 'danger' : risk === 'medium' ? 'warning' : 'unknown';
                    return <InfrastructureRow
                      key={pool.name}
                      label={pool.name}
                      detail={`Active: ${pool.active} | Waiting: ${pool.waiting}`}
                      tone={currentTone(healthTone(health))}
                      status={<span
                        className="monitoring-tone"
                        data-tone={currentTone(riskTone)}
                        title={risk ? `Last known risk: ${risk}` : undefined}
                      >{state.kind === 'stale' ? 'Stale' : risk || 'Unknown'}</span>}
                    />;
                  })}</div>
                </div> : null}
                <div className="monitor-section">
                  <h3 className="monitor-section-heading">Message queues</h3>
                  <div className="queue-stats">
                    <div className="stat-group"><h4 className="monitor-sub-heading">Redis Pub/Sub</h4>
                      <div className="stat-item"><span className="stat-label">Subscribers:</span><span className="stat-value text-bright">{count(state.data.messageQueues?.redisPubsub?.subscribersState) ?? '—'}</span></div>
                      <div className="stat-item"><span className="stat-label">Channels:</span><span className="stat-value text-bright">{count(state.data.messageQueues?.redisPubsub?.channelsState) ?? '—'}</span></div>
                    </div>
                    <div className="stat-group"><h4 className="monitor-sub-heading">Background Jobs</h4>
                      {(['pending', 'active', 'failed'] as const).map((key) => {
                        const value = count(state.data.messageQueues?.backgroundJobs?.[`${key}State`]);
                        const tone: InfrastructureTone = value === undefined ? 'unknown' : key === 'failed' && value > 0 ? 'danger' : 'success';
                        return <div className="stat-item" key={key}><span className="stat-label">{key.slice(0, 1).toUpperCase() + key.slice(1)}:</span><span className="stat-value monitoring-tone" data-tone={currentTone(tone)}>{value ?? '—'}</span></div>;
                      })}
                    </div>
                  </div>
                </div>

                {(fdInfo || (inotifyWatchers && inotifyWatchers.supported) || apiProcessGoroutines !== undefined) && (
                  <div className="monitor-section">
                    <h3 className="monitor-section-heading">
                      Kernel limits
                    </h3>
                    <div className="flex-col-gap-sm">
                      {fdInfo && (
                        <div className="kernel-resource-card">
                          <div className="kernel-resource-header">
                            <span>File Descriptors</span>
                            <span className="monitoring-tone" data-tone={getUtilizationTone(fdInfo.percent) ?? 'unknown'}>
                              {fdInfo.percent.toFixed(1)}%
                            </span>
                          </div>
                          <div className="text-dim-xs">
                            {fdInfo.used.toLocaleString()} / {fdInfo.max.toLocaleString()}
                          </div>
                        </div>
                      )}

                      {inotifyWatchers && (
                        <div className="kernel-resource-card">
                          <div className="kernel-resource-header">
                            <span>Inotify Watches</span>
                            <span className="monitoring-tone" data-tone={watcherPercent !== undefined ? getUtilizationTone(watcherPercent) ?? 'unknown' : 'unknown'}>
                              {watcherPercent !== undefined ? `${watcherPercent.toFixed(1)}%` : '—'}
                            </span>
                          </div>
                          {inotifyWatchers.supported ? (
                            <>
                              <div className="text-dim-xs">
                                {inotifyWatchers.watchesUsed.toLocaleString()} / {inotifyWatchers.watchesMax.toLocaleString()} watch descriptors
                              </div>
                              <div className="text-dim-xs">
                                Instances: {inotifyWatchers.instancesUsed.toLocaleString()} / {inotifyWatchers.instancesMax.toLocaleString()} ({watcherInstancePercent !== undefined ? `${watcherInstancePercent.toFixed(1)}%` : '—'})
                              </div>
                            </>
                          ) : (
                            <div className="text-dim-xs">
                              Inotify metrics unavailable on this host.
                            </div>
                          )}
                        </div>
                      )}

                      {apiProcessGoroutines !== undefined && (
                        <div className="kernel-resource-card">
                          <div className="kernel-resource-header">
                            <span>System-monitor API goroutines</span>
                            <span className="text-bright">{apiProcessGoroutines.toLocaleString()}</span>
                          </div>
                          <div className="text-dim-xs">Process self-telemetry; not a host CPU signal.</div>
                        </div>
                      )}
                    </div>
                  </div>
                )}
              </div>

                <div className="monitor-grid">
                  <div className="monitor-section">
                      <h3 className="monitor-section-heading">Service dependencies</h3>
                      {systemHealth?.serviceDependencies && systemHealth.serviceDependencies.length > 0 ? (
                        <div className="flex-col-gap-sm">
                          {systemHealth.serviceDependencies.map((service: ServiceHealth, index: number) => {
                            const status = service.status.toLowerCase();
                            const tone: InfrastructureTone = status === 'healthy'
                              ? 'success'
                              : ['unhealthy', 'down', 'failed', 'error'].includes(status)
                                ? 'danger'
                                : 'unknown';
                            return <InfrastructureRow
                              key={`${service.name}-${index}`}
                              label={service.name}
                              detail={tone === 'success' ? 'Operational' : tone === 'danger' ? 'Needs attention' : 'Status unknown'}
                              tone={tone}
                              status={<div className="text-right">
                                <div className="monitoring-tone" data-tone={tone}>{service.status}</div>
                                <div className="text-dim-xs">{service.latencyMs.toFixed(0)} ms</div>
                              </div>}
                            />;
                          })}
                        </div>
                      ) : (
                        <div className="unavailable-notice">
                          Dependency telemetry unavailable.
                        </div>
                      )}
                  </div>

                  <div className="monitor-section">
                      <h3 className="monitor-section-heading">Certificates</h3>
                      {systemHealth?.certificates && systemHealth.certificates.length > 0 ? (
                        <div className="flex-col-gap-sm">
                          {systemHealth.certificates.map((cert, index) => {
                            const expiryTone = certificateTone(cert.status, cert.daysToExpiry);
                            return (
                              <InfrastructureRow
                                key={`${cert.domain}-${index}`}
                                label={cert.domain}
                                detail={`Status: ${cert.status}`}
                                tone={expiryTone}
                                status={<div className="monitoring-tone" data-tone={expiryTone}>
                                  {Number.isFinite(cert.daysToExpiry) ? `${cert.daysToExpiry} days` : '—'}
                                </div>}
                              />
                            );
                          })}
                        </div>
                      ) : (
                        <div className="unavailable-notice">
                          No certificate data reported.
                        </div>
                      )}
                  </div>
                </div>
              </div>
            </>
          )}
        </div>
      )}
    </SurfaceCard>
  );
};
