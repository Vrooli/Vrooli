import { lazy } from 'react';
import type { ReactNode } from 'react';
import { Route, Routes } from 'react-router-dom';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import type { CardType, DetailedMetrics, MetricHistory, MetricsResponse, ProcessMonitorData, InfrastructureMonitorData, APIError } from '../../../types';
import { MetricSourceFailureNotice } from '../components/MetricSourceFailureNotice';
import type { MetricSourceFailure } from '../components/MetricSourceFailureNotice';
import { RouteBoundary } from '../../../shared/components/RouteBoundary';
import { LocalOnlyRouteNotice } from '../../machines/components/LocalOnlyRouteNotice';

const loadCpuDetail = () => import('../components/CpuDetailView').then(module => ({ default: module.CpuDetailView }));
const loadMemoryDetail = () => import('../components/MemoryDetailView').then(module => ({ default: module.MemoryDetailView }));
const loadNetworkDetail = () => import('../components/NetworkDetailView').then(module => ({ default: module.NetworkDetailView }));
const loadDiskDetail = () => import('../components/DiskDetailView').then(module => ({ default: module.DiskDetailView }));
const loadGpuDetail = () => import('../components/GpuDetailView').then(module => ({ default: module.GpuDetailView }));
const detailLoaders = {
  cpu: loadCpuDetail,
  memory: loadMemoryDetail,
  network: loadNetworkDetail,
  disk: loadDiskDetail,
  gpu: loadGpuDetail,
} satisfies Record<CardType, () => Promise<unknown>>;

export function preloadMetricDetail(type: CardType) {
  return detailLoaders[type]();
}

const CpuDetailView = lazy(loadCpuDetail);
const MemoryDetailView = lazy(loadMemoryDetail);
const NetworkDetailView = lazy(loadNetworkDetail);
const DiskDetailView = lazy(loadDiskDetail);
const GpuDetailView = lazy(loadGpuDetail);

interface MetricDetailData {
  historyLoading?: boolean;
  subject: { name: string; remote: boolean };
  metrics: MetricsResponse | null;
  detailedMetrics: DetailedMetrics | null;
  detailedMetricsError: APIError | null;
  processMonitorData: ProcessMonitorData | null;
  infrastructureData: InfrastructureMonitorData | null;
  metricHistory: MetricHistory | null;
  historyError: APIError | null;
  processError: APIError | null;
  currentFailures: MetricSourceFailure[];
  detailFailures: MetricSourceFailure[];
}

interface MetricDetailActions {
  retry: () => void | Promise<void>;
  back: () => void;
  returnToLocal: () => void;
}

export function MetricDetailRoutes({ data, actions }: { data: MetricDetailData; actions: MetricDetailActions }) {
  const failureNotice = (failures: MetricSourceFailure[]) => (
    <MetricSourceFailureNotice failures={failures} onRetry={actions.retry} />
  );
  const detailPage = (name: string, failures: MetricSourceFailure[], view: ReactNode) => (
    <RouteBoundary message={`${name} detail view failed to render.`}>
      {failureNotice(failures)}{view}
    </RouteBoundary>
  );
  const detailRoute = (path: string, name: string, failures: MetricSourceFailure[], view: ReactNode) => (
    <Route
      key={path}
      path={path}
      element={detailPage(name, failures, view)}
    />
  );

  return (
    <Routes>
      {detailRoute('cpu', 'CPU', data.detailFailures, <CpuDetailView
        metrics={data.metrics}
        detailedMetrics={data.detailedMetrics}
        detailedMetricsError={data.detailedMetricsError}
        processMonitorData={data.subject.remote ? null : data.processMonitorData}
        processError={data.processError}
        processUnavailableReason={data.subject.remote ? 'Process detail is not available for remote machines through the current relay.' : null}
        onRetryProcesses={() => { void actions.retry(); }}
        metricHistory={data.metricHistory}
        historyError={data.historyError}
        onBack={actions.back}
      />)}
      {detailRoute('memory', 'Memory', data.detailFailures, <MemoryDetailView
        metrics={data.metrics} detailedMetrics={data.detailedMetrics} metricHistory={data.metricHistory} historyError={data.historyError} onBack={actions.back}
      />)}
      {detailRoute('network', 'Network', data.detailFailures, <NetworkDetailView historyLoading={data.historyLoading}
        metrics={data.metrics} detailedMetrics={data.detailedMetrics} metricHistory={data.metricHistory} historyError={data.historyError} onBack={actions.back}
      />)}
      {detailRoute('gpu', 'GPU', data.detailFailures, <GpuDetailView
        detailedMetrics={data.detailedMetrics} metricHistory={data.metricHistory} historyError={data.historyError} onBack={actions.back}
      />)}
      <Route path="disk" element={data.subject.remote ? (
        <LocalOnlyRouteNotice
          workspace="Disk detail"
          machineName={data.subject.name}
          onViewThisComputer={actions.returnToLocal}
          onBackToOverview={actions.back}
        />
      ) : (
        detailPage('Disk', data.detailFailures, <DiskDetailView
            detailedMetrics={data.detailedMetrics}
            storageIO={data.infrastructureData?.storageIo}
            metricHistory={data.metricHistory}
            historyError={data.historyError}
            diskLastUpdated={data.infrastructureData?.timestamp ? timestampDate(data.infrastructureData.timestamp).toISOString() : undefined}
            onBack={actions.back}
          />)
      )} />
    </Routes>
  );
}
