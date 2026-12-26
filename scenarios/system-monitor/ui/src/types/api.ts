// API Response Types for System Monitor
// Re-exported from proto-generated types (single source of truth)

export type {
  DetailedMetrics,
  CPUMetrics,
  MemoryMetrics,
  NetworkMetrics,
  SystemHealth,
  ProcessInfo,
  TCPConnectionStates,
  ConnectionPool,
  NetworkStatistics,
  NetworkOwnership,
  NetworkOwner,
  NetworkEndpoint,
  NetworkCapabilities,
  NetworkVerdict,
  NetworkDiagnosticSnapshot,
  ServiceHealth,
  CertificateInfo,
  SwapInfo,
  DiskInfo,
  DiskPartitionInfo,
  DiskUsageEntry,
  DiskDetailResponse,
  GPUMetrics,
  GPUSummary,
  GPUDeviceMetrics,
  GPUProcessInfo,
  PortUsageInfo,
  FileDescriptorInfo,
  InotifyWatcherInfo,
  ProcessMonitorData,
  ProcessHealthInfo,
  InfrastructureMonitorData,
  MessageQueueInfo,
  RedisPubSubInfo,
  BackgroundJobsInfo,
  StorageIOInfo,
} from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_pb';

export type {
  MetricsResponse,
  MetricTimelineSample,
  MetricsTimelineResponse,
  MetricValue,
  NetworkInterface,
  KernelMemoryMetrics,
} from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_snapshot_pb';

export type {
  Graph as DeviceGraph,
  Device as GraphDevice,
  Subsystem as GraphSubsystem,
  RungState,
} from '@vrooli/proto-types/system-monitor/v1/devicegraph/devicegraph_pb';

export type {
  Investigation,
  InvestigationStep,
  InvestigationFinding,
  RootCause,
  TimelineEvent,
  ImpactAssessment,
  ResolutionPlan,
  ResolutionStep,
  CooldownStatus,
  Anomaly,
} from '@vrooli/proto-types/system-monitor/v1/investigations/investigations_pb';

export {
  InvestigationStatus,
  InvestigationStepStatus,
  FindingType,
  Severity,
  Relevance,
  TriggerCondition,
  RiskLevel,
} from '@vrooli/proto-types/system-monitor/v1/investigations/investigation_enums_pb';

// Script types — now proto-backed
export type {
  InvestigationScript,
  ScriptExecution,
} from '@vrooli/proto-types/system-monitor/v1/scripts/scripts_pb';

export {
  ScriptExecutionStatus,
} from '@vrooli/proto-types/system-monitor/v1/scripts/scripts_pb';

// Report types — now proto-backed
export type {
  SystemReport,
  ReportSummary,
  ReportMetrics,
  ReportAlert,
  EnhancedSystemReport,
} from '@vrooli/proto-types/system-monitor/v1/reports/reports_pb';

// Settings — now proto-backed
export type {
  SystemSettings,
} from '@vrooli/proto-types/system-monitor/v1/settings/settings_pb';

// Structured error codes returned by the Go backend
export type ErrorCode = 'validation' | 'unauthorized' | 'forbidden' | 'not_found' | 'conflict' | 'cooldown' | 'unavailable' | 'internal' | 'network';

// Recovery hints tell the UI what corrective action is appropriate.
export type RecoveryAction = 'fix_input' | 'authenticate' | 'wait' | 'check_config' | 'contact_admin' | 'none';

export interface ErrorDetail {
  code: ErrorCode;
  message: string;
  retryable: boolean;
  retry_after_seconds?: number;
  field?: string;
  recovery?: RecoveryAction;
  request_id?: string;
}

// API Error Response
export interface APIError {
  error: string;
  detail?: ErrorDetail;
  timestamp?: string;
}

// Generic API Response Wrapper
export interface APIResponse<T> {
  data?: T;
  error?: APIError;
  status: number;
}

export interface FleetRental {
  provider: 'hetzner' | 'digitalocean' | 'adopted-vps';
  region?: string;
  monthly_minor: number;
  currency: string;
  tax_basis: 'pre-tax' | 'tax-inclusive';
  price_observed_at: string;
  cleanup_due_at?: string;
}

export interface MachineBridge {
  id: string;
  name: string;
  online: boolean;
  heartbeat_fresh: boolean;
  heartbeat_age_seconds?: number;
  dispatchable: boolean;
  status: string;
  read_access: boolean;
  grant_level?: 'none' | 'read' | 'operate' | 'full';
  grant?: string;
  scopes?: string[];
  readiness?: Array<{ identity: string; passed: boolean; detail?: string; recovery_action?: string }>;
}

export interface Machine {
  remote_unavailable?: boolean;
  rental?: FleetRental;
  rental_unavailable?: boolean;
  bridge?: MachineBridge;
  read_access?: boolean;
  comparison_binding?: string;
  grant_level?: 'none' | 'read' | 'operate' | 'full';
  id: string;
  name: string;
  os?: string;
  arch?: string;
  online: boolean;
  heartbeat_fresh: boolean;
  heartbeat_age_seconds?: number;
  dispatchable: boolean;
  status: string;
  grant?: string;
  scopes?: string[];
  readiness?: Array<{ identity: string; passed: boolean; detail?: string; recovery_action?: string }>;
}

/** Terminal statuses for investigations — lowercase strings matching the API contract. */
export const INVESTIGATION_TERMINAL_STATUSES = new Set([
  'completed',
  'failed',
  'cancelled',
  'stopped',
]);
