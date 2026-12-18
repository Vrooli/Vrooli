// UI-specific types for React components
import type { InvestigationScript, ScriptExecution, DiskInfo, StorageIOInfo, GPUMetrics } from './api';

export type AlertSeverity = 'low' | 'medium' | 'warning' | 'high' | 'critical';

export type CardType = 'cpu' | 'memory' | 'network' | 'disk' | 'gpu';

export type PanelType = 'process' | 'infrastructure';

export interface PressureContributor {
  name: string;
  owner: string;
  pid: number;
  faults?: number;
  swapKiB?: number;
}

export interface Alert {
  pressure?: { observedAt: string; contributors: PressureContributor[] };
  acknowledged?: boolean;
  operatorAck?: boolean;
  sourceAlertId?: string;
  id: string;
  timestamp: string;
  severity: AlertSeverity;
  category: string;
  message: string;
  resolved: boolean;
  details?: string;
}

export interface TerminalLine {
  id: string;
  timestamp: string;
  message: string;
  type: 'info' | 'success' | 'warning' | 'error';
}

export interface ModalState {
  reportModal: {
    isOpen: boolean;
    reportId?: string;
    loading: boolean;
  };
  scriptEditor: {
    isOpen: boolean;
    scriptId?: string;
    mode: 'create' | 'edit' | 'view';
    script?: InvestigationScript;
    scriptContent?: string;
  };
  scriptResults: {
    isOpen: boolean;
    executionId?: string;
    scriptId?: string;
    execution?: ScriptExecution;
  };
}

export interface ChartDataPoint {
  timestamp: string;
  /** Collection identity; timestamps are display coordinates, not row keys. */
  cycleId?: string;
  value: number;
  /** An intervening collection cycle did not measure this series. */
  gapBefore?: boolean;
  /** Series that missed an interval when other lines remain continuous. */
  gapBeforeKeys?: string[];
  label?: string;
}

/** A process timeline row may be explicitly unavailable for one signal. */
export interface ProcessCountPoint {
  timestamp: string;
  cycleId?: string;
  value: number | null;
  gapBefore?: boolean;
}

export interface NetworkInterfaceHistory {
  receiveBytes: ChartDataPoint[];
  transmitBytes: ChartDataPoint[];
  receivePackets: ChartDataPoint[];
  transmitPackets: ChartDataPoint[];
}

export interface DiskCardDetails {
  diskUsage: DiskInfo;
  storageIO?: StorageIOInfo;
  lastUpdated?: string;
}

export interface GPUCardDetails {
  metrics: GPUMetrics;
  lastUpdated?: string;
}

export interface MetricHistory {
  /** Timeline cycles omitted from plots because their timestamp was absent. */
  missingTimestampCount?: number;
  invalidTimestampCount?: number;
  windowStart?: string;
  windowEnd?: string;
  windowSeconds: number;
  sampleIntervalSeconds: number;
	cpu: ChartDataPoint[];
	cpuContextSwitches?: ChartDataPoint[];
	cpuInterrupts?: ChartDataPoint[];
	cpuNormalizedLoad1?: ChartDataPoint[];
	cpuNormalizedLoad5?: ChartDataPoint[];
	cpuRunQueue?: ChartDataPoint[];
	cpuStallSome?: ChartDataPoint[];
	cpuStallFull?: ChartDataPoint[];
	cpuCoreImbalance?: ChartDataPoint[];
	cpuModeIowait?: ChartDataPoint[];
	cpuModeSteal?: ChartDataPoint[];
  processTotalCount?: ProcessCountPoint[];
  processZombieCount?: ProcessCountPoint[];
  processHighThreadCount?: ProcessCountPoint[];
  processLeakCandidateCount?: ProcessCountPoint[];
  memory: ChartDataPoint[];
  /** Swap utilisation %, projected separately from memory. */
  swap: ChartDataPoint[];
  swapTraffic?: ChartDataPoint[];
  majorFaults?: ChartDataPoint[];
  fragmentation?: ChartDataPoint[];
  kernelSlab?: ChartDataPoint[];
  kernelReclaimable?: ChartDataPoint[];
  kernelUnreclaimable?: ChartDataPoint[];
  network: ChartDataPoint[];
  networkBandwidthIn?: ChartDataPoint[];
  networkBandwidthOut?: ChartDataPoint[];
  networkInterfaces?: Record<string, NetworkInterfaceHistory>;
  gpu?: ChartDataPoint[];
  diskUsage?: ChartDataPoint[];
  diskRead?: ChartDataPoint[];
  diskWrite?: ChartDataPoint[];
}

export interface InvestigationAgentState {
  id: string;
  status: string;
  startTime: string;
  autoFix: boolean;
  operationMode?: string;
  model?: string;
  resource?: string;
  progress?: number;
  riskLevel?: string;
  note?: string;
  label?: string;
  anomalyId?: string;
  details?: Record<string, unknown>;
  lastUpdated?: string;
  completedAt?: string;
  error?: string;
}
