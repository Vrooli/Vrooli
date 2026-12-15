import { useMemo } from 'react';
import { Link } from 'react-router-dom';
import { Cpu, MemoryStick } from 'lucide-react';
import type {
  MetricsResponse,
  DetailedMetrics,
  CardType,
  StorageIOInfo,
} from '../../../types';
import { MetricCard, type MetricCardProps } from './MetricCard';
import { Card } from '@vrooli/react-component-library/Card/1';
import { buildDiskSignal } from '../diskSignalModel';
import './MetricsGrid.css';

interface MetricsGridProps {
  metrics: MetricsResponse | null;
  detailedMetrics?: DetailedMetrics | null;
  currentReadingsLoading?: boolean;
  diskReadingLoading?: boolean;
  storageIO?: StorageIOInfo | null;
  onOpenDetail: (cardType: CardType) => void;
  onPrepareDetails?: (cardType: CardType) => void;
  remoteSubject?: boolean;
  infrastructureUnavailable?: boolean;
  /** Search context for the two high-frequency local diagnosis jumps. */
  diagnosticSearch?: string;
}

export const MetricsGrid = ({
  metrics,
  detailedMetrics,
  currentReadingsLoading = false,
  diskReadingLoading,
  storageIO,
  onOpenDetail,
  onPrepareDetails,
  remoteSubject = false,
  infrastructureUnavailable = false,
  diagnosticSearch,
}: MetricsGridProps) => {
  const diskSignal = useMemo(() => buildDiskSignal({
    storageIO,
    infrastructureUnavailable,
  }), [storageIO, infrastructureUnavailable]);
  const isDiskReadingLoading = diskReadingLoading ?? currentReadingsLoading;
  const signalCard = (
    type: CardType,
    metric: MetricCardProps['metric'],
    options: {
      loading?: boolean;
      unavailableReason?: string;
      quickProcesses?: MetricCardProps['quickProcesses'];
    } = {},
  ): MetricCardProps => {
    const loading = options.loading ?? currentReadingsLoading;
    return {
      type,
      metric,
      currentReadingsLoading: loading,
      ...(remoteSubject || options.quickProcesses === undefined ? {} : { quickProcesses: options.quickProcesses }),
      onOpenDetails: () => { onOpenDetail(type); },
      onPrepareDetails,
      ...(loading || options.unavailableReason === undefined ? {} : { currentUnavailableReason: options.unavailableReason }),
    };
  };

  // Signal-specific differences live in this small map; rendering and behavior
  // stay on one shared path so redesigning a row cannot fork its contracts.
  const cards: MetricCardProps[] = [
    signalCard('cpu', metrics?.cpu, {
      quickProcesses: { items: detailedMetrics?.cpuDetails?.topProcesses ?? [], observedAt: detailedMetrics?.timestamp },
    }),
    signalCard('memory', metrics?.memory, {
      quickProcesses: { items: detailedMetrics?.memoryDetails?.topProcesses ?? [], observedAt: detailedMetrics?.timestamp },
    }),
    signalCard('disk', diskSignal.metric, { loading: isDiskReadingLoading, unavailableReason: diskSignal.unavailableReason }),
    signalCard('network', metrics?.connections),
    signalCard('gpu', metrics?.gpu),
  ];
  return (
    <section className="metrics-grid" aria-labelledby="current-signals-title">
      <header className="metrics-grid__header mb-md">
        <div className="metrics-grid__heading flex-row-between gap-sm">
          <h3 id="current-signals-title" className="section-heading text-lg">Current signals</h3>
          <div className="metrics-grid__context flex flex-wrap gap-lg">
            {diagnosticSearch !== undefined && !remoteSubject && (
              <nav className="metrics-grid__diagnostics flex flex-wrap gap-sm" aria-label="Quick diagnosis">
                <Link className="flex-row-center gap-sm" to={{ pathname: '/metrics/cpu', search: diagnosticSearch, hash: '#process-monitor' }}><Cpu aria-hidden="true" /><span>Top processes</span></Link>
                <Link className="flex-row-center gap-sm" to={{ pathname: '/metrics/memory', search: diagnosticSearch, hash: '#memory-consumers' }}><MemoryStick aria-hidden="true" /><span>Memory consumers</span></Link>
              </nav>
            )}
          </div>
        </div>
      </header>
      <Card className="metrics-grid__surface" variant="default" padding="comfortable">
        <div className="metrics-grid__ledger" role="group" aria-label="Signal readings" aria-busy={currentReadingsLoading || undefined}>
          {cards.map(card => (
            <div key={card.type} className="metrics-grid__signal">
              <MetricCard {...card} />
            </div>
          ))}
        </div>
      </Card>
    </section>
  );
};
