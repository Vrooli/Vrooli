import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { useMemo, useReducer, useState, useCallback, useEffect, useRef } from 'react';
import { HardDrive } from 'lucide-react';

import { extractErrorMessage, protoFetch } from '../../../shared/api/apiFetch';
import { requestValueWithDeadline } from '../../../shared/asyncRequest';
import { parseDiskDetailResponse } from '../../../shared/api/proto-contracts/metrics-details';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import { create } from '@bufbuild/protobuf';
import { useLocation, useNavigate, useSearchParams } from 'react-router-dom';
import { DiskInfoSchema } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_pb';
import { formatMbPerSecond, formatPercentage, formatTimeLabel } from '../../../shared/utils/formatters';
import type {
  DetailedMetrics,
  MetricHistory,
  StorageIOInfo,
  DiskInfo,
  DiskDetailResponse,
  DiskPartitionInfo,
  APIError
} from '../../../types';
import { DetailSection, MetricDetailLayout, MetricLineChart } from './MetricDetailViews';
import { buildSingleSeriesData, combineDiskSeries } from '../../../shared/utils/chartData';
import { buildDiskUsageCard } from './MetricRenderHelpers';
import { diskScanReducer, initialDiskScanState } from '../diskScanState';
import { diskUsageEvidenceIssue } from '../metricEvidence';
import './DiskDetailView.css';
import { useTimeRange } from '../../../shared/time/TimeRangeContext';
import { metricHistoryChartStatus } from '../metricLineChartModel';
import { DiskVolumeList } from './DiskVolumeList';
import { ProcessReadActivitySection } from './ProcessReadActivitySection';
import { DiskStorageOverview } from './DiskStorageOverview';
import { DiskAnalysisSections } from './DiskAnalysisSections';


export interface DiskDetailViewProps {
  detailedMetrics: DetailedMetrics | null;
  storageIO?: StorageIOInfo | null;
  metricHistory: MetricHistory | null;
  historyError?: APIError | null;
  diskLastUpdated?: string;
  onBack: () => void;
}

export const DiskDetailView = ({ detailedMetrics, storageIO, metricHistory, historyError, diskLastUpdated, onBack }: DiskDetailViewProps) => {
  const { range } = useTimeRange();
  const DEFAULT_DEPTH = 2;
  const [searchParams] = useSearchParams();
  const location = useLocation();
  const navigate = useNavigate();
  const searchParamsRef = useRef(searchParams);
  const locationPathRef = useRef(location.pathname);
  const navigateRef = useRef(navigate);
  searchParamsRef.current = searchParams;
  locationPathRef.current = location.pathname;
  navigateRef.current = navigate;
  const [initialDiskRequest] = useState(() => {
    const requestedDepth = Number(searchParams.get('disk_depth'));
    return {
      mount: searchParams.get('disk_mount') || '/',
      depth: Number.isInteger(requestedDepth) && requestedDepth >= 1 && requestedDepth <= 4 ? requestedDepth : DEFAULT_DEPTH,
      includeFiles: searchParams.get('disk_files') === 'true',
    };
  });
  const [diskDetails, setDiskDetails] = useState<DiskDetailResponse | null>(null);
  const [scanState, dispatchScan] = useReducer(diskScanReducer, initialDiskScanState);
  const [selectedMount, setSelectedMount] = useState<string>(initialDiskRequest.mount);
  const [depth, setDepth] = useState<number>(initialDiskRequest.depth);
  const [includeFiles, setIncludeFiles] = useState<boolean>(initialDiskRequest.includeFiles);
  const activeRequestRef = useRef<AbortController | null>(null);

  const diskUsage = detailedMetrics?.memoryDetails?.diskUsage;
  const diskIoHistory = useMemo(
    () => combineDiskSeries(metricHistory?.diskRead, metricHistory?.diskWrite),
    [metricHistory?.diskRead, metricHistory?.diskWrite]
  );
  const diskUsageHistory = useMemo(() => buildSingleSeriesData(metricHistory?.diskUsage), [metricHistory?.diskUsage]);
  const diskUsageChartData = useMemo(
    () => diskUsageHistory.map(point => ({ timestamp: point.timestamp, value: point.value, gapBefore: point.gapBefore })),
    [diskUsageHistory],
  );
  const diskIoChartData = useMemo(
    () => diskIoHistory.map(point => ({ timestamp: point.timestamp, read: point.read, write: point.write, gapBefore: point.gapBefore })),
    [diskIoHistory],
  );
  const historyStatus = metricHistoryChartStatus(metricHistory, Boolean(historyError), range.seconds);
  const chartSeries = useMemo(() => [diskUsageChartData, diskIoChartData], [diskUsageChartData, diskIoChartData]);
  const detailsLoading = scanState.status === 'running';
  const scanFailure = scanState.status === 'failed' || scanState.status === 'stopped' ? scanState : null;
  const detailsError = scanFailure?.message ?? null;
  const fetchDiskDetails = useCallback(
    async (mount: string, nextDepth: number, includeFilesValue: boolean) => {
      const nextSearch = new URLSearchParams(searchParamsRef.current);
      nextSearch.set('disk_mount', mount);
      nextSearch.set('disk_depth', String(nextDepth));
      nextSearch.set('disk_files', String(includeFilesValue));
      searchParamsRef.current = nextSearch;
      const query = nextSearch.toString();
      void navigateRef.current({ pathname: locationPathRef.current, search: query ? `?${query}` : '' }, { replace: true });
      if (activeRequestRef.current) {
        activeRequestRef.current.abort();
      }
      const controller = new AbortController();
      activeRequestRef.current = controller;
      dispatchScan({ type: 'start', request: { mount, depth: nextDepth, includeFiles: includeFilesValue } });
      try {
        const params = new URLSearchParams();
        if (mount) {
          params.set('mount', mount);
        }
        params.set('depth', String(nextDepth));
        params.set('limit', '8');
        if (includeFilesValue) {
          params.set('include_files', 'true');
        }

        const data = await requestValueWithDeadline(controller, signal => protoFetch(
          `/metrics/disk/details?${params.toString()}`,
          parseDiskDetailResponse,
          { signal },
        ));
        if (activeRequestRef.current !== controller) return;
        setDiskDetails(data);
        setSelectedMount(data.activeMount || mount);
        setDepth(data.depth);
        setIncludeFiles(includeFilesValue);
        dispatchScan({ type: 'succeed' });
        activeRequestRef.current = null;
      } catch (error) {
        if (activeRequestRef.current !== controller) return;
        activeRequestRef.current = null;
        dispatchScan({ type: 'fail', message: extractErrorMessage(error, 'Disk analysis failed') });
      }
    },
    []
  );

  useEffect(() => {
    void fetchDiskDetails(initialDiskRequest.mount, initialDiskRequest.depth, initialDiskRequest.includeFiles);
    return () => {
      const controller = activeRequestRef.current;
      activeRequestRef.current = null;
      controller?.abort();
    };
  }, [fetchDiskDetails, initialDiskRequest]);

  const partitions = useMemo(() => diskDetails?.partitions ?? [], [diskDetails?.partitions]);
  const activePartition = useMemo<DiskPartitionInfo | null>(() => {
    if (partitions.length === 0) {
      return null;
    }
    return partitions.find(partition => partition.mountPoint === selectedMount) ?? null;
  }, [partitions, selectedMount]);

  const summaryDiskInfo: DiskInfo | undefined = activePartition
    ? create(DiskInfoSchema, {
        ...(activePartition.status === 'measured' ? {
          used: activePartition.usedBytes,
          total: activePartition.sizeBytes,
          percent: activePartition.usePercent,
          available: activePartition.availableBytes,
        } : {}),
        status: activePartition.status || 'not_yet_sampled',
        reason: activePartition.reason,
        provenance: activePartition.provenance,
        observedAt: activePartition.observedAt,
        freshnessBudgetSeconds: activePartition.freshnessBudgetSeconds,
      })
    : selectedMount === '/'
      ? diskUsage
      : undefined;
  const summaryDiskMeasured = summaryDiskInfo?.status === 'measured' && !diskUsageEvidenceIssue(summaryDiskInfo);

  const selectedMountLabel = activePartition?.mountPoint ?? selectedMount;
  const volumeTitle = diskDetails
    ? partitions.length > 0 ? `Volumes · ${String(partitions.length)}` : 'Volumes · none found'
    : detailsLoading ? 'Volumes · loading' : detailsError ? 'Volumes · unavailable' : 'Volumes';
  const deviceLabel = activePartition?.device ? `Device ${activePartition.device}` : undefined;

  const subheadParts: string[] = [];
  if (deviceLabel) {
    subheadParts.push(deviceLabel);
  }
  if (summaryDiskMeasured && summaryDiskInfo.provenance) {
    subheadParts.push(summaryDiskInfo.provenance);
  }
  if (summaryDiskInfo?.observedAt) {
    subheadParts.push(`Usage ${formatTimeLabel(timestampDate(summaryDiskInfo.observedAt).toISOString())}`);
  }
  const scanTimestamp = diskDetails?.timestamp
    ? timestampDate(diskDetails.timestamp).toISOString()
    : diskLastUpdated ?? (detailedMetrics?.timestamp ? timestampDate(detailedMetrics.timestamp).toISOString() : undefined);
  if (scanTimestamp) {
    subheadParts.push(`${diskDetails?.timestamp ? 'Scan' : 'Updated'} ${formatTimeLabel(scanTimestamp)}`);
  }
  const handleMountSelect = (mountPoint: string) => {
    void fetchDiskDetails(mountPoint, depth, includeFiles);
  };

  const handleDepthChange = (value: string) => {
    const nextDepth = Number(value);
    void fetchDiskDetails(selectedMount, nextDepth, includeFiles);
  };

  const handleRefresh = () => {
    void fetchDiskDetails(selectedMount, depth, includeFiles);
  };

  const handleScanLargestFiles = () => {
    void fetchDiskDetails(selectedMount, depth, true);
  };

  const handleRetryScan = () => {
    if (scanState.status === 'failed' || scanState.status === 'stopped') {
      const { mount, depth, includeFiles: retryFiles } = scanState.request;
      void fetchDiskDetails(mount, depth, retryFiles);
    }
  };

  const handleStopScan = () => {
    if (activeRequestRef.current && scanState.status === 'running') {
      activeRequestRef.current.abort();
      activeRequestRef.current = null;
      dispatchScan({ type: 'stop' });
    }
  };

  return (
    <MetricDetailLayout
      layoutId="disk"
      title="Storage"
      icon={<HardDrive size={22} />}
      chartSeries={chartSeries}
      historyStatus={historyStatus}
      headline={summaryDiskMeasured
        ? `${summaryDiskInfo.percent.toFixed(1)}% utilized on ${selectedMountLabel}`
        : summaryDiskInfo?.reason
          ? `Usage for ${selectedMountLabel} is unavailable`
          : selectedMount !== '/' && !activePartition
          ? `Usage for ${selectedMountLabel} is unavailable`
          : 'Awaiting disk telemetry'}
      subhead={subheadParts.length > 0 ? subheadParts.join(' \u2022 ') : undefined}
      onBack={onBack}
    >
      <DetailSection key="disk-usage-history" id="disk-usage-history" title="Root volume history" initiallyOpen>
        <SurfaceCard className="flex-col-gap-sm">
          <MetricLineChart
            status={historyStatus}

            seriesLabel="disk"
            ariaLabel="Root volume usage history"
            data={diskUsageChartData}
            lines={[{ dataKey: 'value', name: 'Root volume', color: 'var(--color-info)' }]}
            unit="%"
            valueFormatter={formatPercentage}
            yDomain={[0, 100]}
            valueDomains={{ value: [0, 100] }}
            height={260}
          />
        </SurfaceCard>
      </DetailSection>
      <DetailSection key="mounted-volumes" id="mounted-volumes" title={volumeTitle}>
        <DiskVolumeList
          partitions={partitions}
          selectedMount={selectedMount}
          loading={detailsLoading}
          hasResponse={diskDetails !== null}
          error={detailsError}
          onSelect={handleMountSelect}
        />
      </DetailSection>
      {partitions.length === 0 && (diskDetails !== null || scanState.status === 'failed') && (
        <DetailSection key="disk-overview" id="disk-overview" title="Capacity">
          {buildDiskUsageCard(summaryDiskInfo, { title: `Capacity · ${selectedMountLabel}` })}
        </DetailSection>
      )}
      <DetailSection key="disk-io-history" id="disk-io-history" title="Disk I/O history"><SurfaceCard className="flex-col-gap-md">
        <div className="card-subtitle">Physical-device total · not assigned to a volume or process</div>
        <MetricLineChart
          status={historyStatus}

          seriesLabel="disk"
          ariaLabel="Disk I/O history"
          data={diskIoChartData}
          lines={[
            { dataKey: 'read', name: 'Read', color: 'var(--color-primary)' },
            { dataKey: 'write', name: 'Write', color: 'var(--color-warning)' }
          ]}
          unit=" MB/s"
          valueFormatter={formatMbPerSecond}
          yDomain={[0, 'auto']}
          valueDomains={{ read: [0, Number.MAX_VALUE], write: [0, Number.MAX_VALUE] }}
          height={260}
        />
      </SurfaceCard></DetailSection>
      <ProcessReadActivitySection mount={selectedMountLabel} />

      <DiskStorageOverview detailedMetrics={detailedMetrics} storageIO={storageIO} />

      <DiskAnalysisSections
        result={diskDetails}
        scan={scanState}
        mount={selectedMountLabel}
        depth={depth}
        includeFiles={includeFiles}
        loading={detailsLoading}
        onDepthChange={handleDepthChange}
        onRefresh={handleRefresh}
        onFindLargeFiles={handleScanLargestFiles}
        onStop={handleStopScan}
        onRetry={handleRetryScan}
        onInspectRoot={() => { setSelectedMount('/'); void fetchDiskDetails('/', depth, false); }}
      />

    </MetricDetailLayout>
  );
};
