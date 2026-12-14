/**
 * WorkflowInfoCard Component
 *
 * Displays workflow information in a "ready to run" state when a workflow
 * is selected but not yet executing. Shows workflow details, execution
 * history stats, and provides actions to run or change the workflow.
 *
 * Features:
 * - Workflow name and description
 * - Execution statistics (run count, success rate, last run, avg duration)
 * - Collapsible execution settings panel
 * - Run and Change Workflow actions
 */

import { useEffect, useState, useCallback } from 'react';
import { Play, RefreshCw, CheckCircle2, XCircle, Clock, BarChart3 } from 'lucide-react';
import { toJson } from '@bufbuild/protobuf';
import { WorkflowSummarySchema } from '@vrooli/proto-types/browser-automation-studio/v1/api/service_pb';
import { getWorkflowViaApi } from '@/domains/workflows/services/workflowApi';
import { ExecutionConfigPanel, type ExecutionConfigSettings } from './ExecutionConfigPanel';
import { DEFAULT_EXECUTION_SETTINGS } from './executionConfigConstants';
import type { NavigationWaitUntil } from '@/types/workflow';

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === 'object' && value !== null;

interface WorkflowStats {
  execution_count: number;
  last_execution?: string;
  success_rate?: number;
  avg_duration_ms?: number;
}

interface WorkflowSettings {
  viewport_width?: number;
  viewport_height?: number;
  timeout_ms?: number;
  entry_selector_timeout_ms?: number;
  navigation_wait_until?: NavigationWaitUntil;
  continue_on_error?: boolean;
}

interface WorkflowDetails {
  id: string;
  name: string;
  description?: string;
  node_count?: number;
  stats?: WorkflowStats;
  definition?: {
    settings_typed?: WorkflowSettings;
  };
}

const parseWorkflowStats = (value: unknown): WorkflowStats | null => {
  if (!isRecord(value)) return null;
  if (typeof value.execution_count !== 'number') return null;
  const stats: WorkflowStats = { execution_count: value.execution_count };
  if (typeof value.last_execution === 'string') stats.last_execution = value.last_execution;
  if (typeof value.success_rate === 'number') stats.success_rate = value.success_rate;
  if (typeof value.avg_duration_ms === 'number') stats.avg_duration_ms = value.avg_duration_ms;
  return stats;
};

const parseWorkflowSettings = (value: unknown): WorkflowSettings | null => {
  if (!isRecord(value)) return null;
  const settings: WorkflowSettings = {};
  if (typeof value.viewport_width === 'number') settings.viewport_width = value.viewport_width;
  if (typeof value.viewport_height === 'number') settings.viewport_height = value.viewport_height;
  if (typeof value.timeout_ms === 'number') settings.timeout_ms = value.timeout_ms;
  if (typeof value.entry_selector_timeout_ms === 'number') settings.entry_selector_timeout_ms = value.entry_selector_timeout_ms;
  if (typeof value.navigation_wait_until === 'string') {
    settings.navigation_wait_until = value.navigation_wait_until as NavigationWaitUntil;
  }
  if (typeof value.continue_on_error === 'boolean') settings.continue_on_error = value.continue_on_error;
  return settings;
};

const parseWorkflowDetails = (value: unknown): WorkflowDetails | null => {
  if (!isRecord(value)) return null;
  if (typeof value.id !== 'string' || typeof value.name !== 'string') return null;
  const details: WorkflowDetails = { id: value.id, name: value.name };
  if (typeof value.description === 'string') details.description = value.description;
  if (typeof value.node_count === 'number') details.node_count = value.node_count;
  if (value.stats) {
    const stats = parseWorkflowStats(value.stats);
    if (stats) details.stats = stats;
  }
  if (isRecord(value.definition) && value.definition.settings_typed) {
    const settings = parseWorkflowSettings(value.definition.settings_typed);
    if (settings) {
      details.definition = { settings_typed: settings };
    }
  }
  return details;
};

interface WorkflowInfoCardProps {
  workflowId: string;
  workflowName: string;
  /** Callback when Run is clicked, optionally with execution config overrides */
  onRun: (overrides?: ExecutionConfigSettings) => void;
  onChangeWorkflow: () => void;
}

export type { ExecutionConfigSettings };

export function WorkflowInfoCard({
  workflowId,
  workflowName,
  onRun,
  onChangeWorkflow,
}: WorkflowInfoCardProps) {
  const [workflow, setWorkflow] = useState<WorkflowDetails | null>(null);
  const [isLoading, setIsLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  // Execution config state
  const [configDefaults, setConfigDefaults] = useState<ExecutionConfigSettings>(DEFAULT_EXECUTION_SETTINGS);
  const [configSettings, setConfigSettings] = useState<ExecutionConfigSettings>(DEFAULT_EXECUTION_SETTINGS);
  const [configCollapsed, setConfigCollapsed] = useState(true);

  useEffect(() => {
    const fetchWorkflowDetails = async () => {
      setIsLoading(true);
      setError(null);
      try {
        const resp = await getWorkflowViaApi(workflowId);
        if (!resp.workflow) {
          throw new Error('Workflow not found');
        }
        const payload = toJson(WorkflowSummarySchema, resp.workflow, { useProtoFieldName: true }) as Record<string, unknown>;
        // Expose definition.settings_typed at the top-level key the parser
        // expects (the proto returns flow_definition rather than definition).
        if (isRecord(payload.flow_definition)) {
          payload.definition = payload.flow_definition;
        }
        const data = parseWorkflowDetails(payload);
        if (!data) {
          throw new Error('Invalid workflow response');
        }
        setWorkflow(data);

        // Extract workflow settings for config defaults
        const settings = data.definition?.settings_typed;
        if (settings) {
          const defaults: ExecutionConfigSettings = {
            navigationWaitUntil: settings.navigation_wait_until ?? DEFAULT_EXECUTION_SETTINGS.navigationWaitUntil,
            actionTimeoutSeconds: settings.entry_selector_timeout_ms
              ? Math.round(settings.entry_selector_timeout_ms / 1000)
              : DEFAULT_EXECUTION_SETTINGS.actionTimeoutSeconds,
            viewportWidth: settings.viewport_width ?? DEFAULT_EXECUTION_SETTINGS.viewportWidth,
            viewportHeight: settings.viewport_height ?? DEFAULT_EXECUTION_SETTINGS.viewportHeight,
            continueOnError: settings.continue_on_error ?? DEFAULT_EXECUTION_SETTINGS.continueOnError,
            artifactProfile: DEFAULT_EXECUTION_SETTINGS.artifactProfile,
          };
          setConfigDefaults(defaults);
          setConfigSettings(defaults);
        }
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Failed to load workflow');
      } finally {
        setIsLoading(false);
      }
    };

    fetchWorkflowDetails();
  }, [workflowId]);

  const handleConfigChange = useCallback((settings: ExecutionConfigSettings) => {
    setConfigSettings(settings);
  }, []);

  const handleRun = useCallback(() => {
    onRun(configSettings);
  }, [onRun, configSettings]);

  const formatDuration = (ms?: number) => {
    if (!ms) return null;
    if (ms < 1000) return `${ms}ms`;
    if (ms < 60000) return `${(ms / 1000).toFixed(1)}s`;
    return `${(ms / 60000).toFixed(1)}m`;
  };

  const formatLastExecution = (dateStr?: string) => {
    if (!dateStr) return 'Never';
    const date = new Date(dateStr);
    if (Number.isNaN(date.getTime())) return 'Never';
    const now = new Date();
    const diffMs = now.getTime() - date.getTime();
    const diffDays = Math.floor(diffMs / (1000 * 60 * 60 * 24));
    if (diffDays === 0) return 'Today';
    if (diffDays === 1) return 'Yesterday';
    if (diffDays < 7) return `${diffDays} days ago`;
    return date.toLocaleDateString();
  };

  if (isLoading) {
    return (
      <div className="flex-1 flex items-center justify-center bg-[color:var(--color-neutral-gray-50)] dark:bg-[color:var(--color-neutral-gray-900)]">
        <div className="w-8 h-8 border-2 border-[color:var(--color-neutral-gray-300)] border-t-flow-accent rounded-full animate-spin" />
      </div>
    );
  }

  if (error) {
    return (
      <div className="flex-1 flex flex-col items-center justify-center bg-[color:var(--color-neutral-gray-50)] dark:bg-[color:var(--color-neutral-gray-900)] p-8">
        <div className="w-16 h-16 rounded-full bg-[color:var(--color-danger-red-100)] dark:bg-[color:var(--color-danger-red-900)]/30 flex items-center justify-center mb-4">
          <XCircle size={32} className="text-[color:var(--color-danger-red-500)]" />
        </div>
        <h3 className="text-lg font-semibold text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-contrast-light)] mb-2">
          Failed to Load Workflow
        </h3>
        <p className="text-sm text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] mb-4">{error}</p>
        <button
          onClick={onChangeWorkflow}
          className="px-4 py-2 text-sm font-medium text-flow-accent hover:underline"
        >
          Select a different workflow
        </button>
      </div>
    );
  }

  const stats = workflow?.stats;
  const successRate = stats?.success_rate ?? 0;

  return (
    <div className="flex-1 flex flex-col items-center justify-center bg-[color:var(--color-neutral-gray-50)] dark:bg-[color:var(--color-neutral-gray-900)] p-8">
      {/* Workflow icon and name */}
      <div className="w-20 h-20 rounded-2xl bg-gradient-to-br from-flow-accent/20 to-[color:var(--color-primary-blue-500)]/20 flex items-center justify-center mb-6 shadow-lg">
        <Play size={40} className="text-flow-accent" />
      </div>

      <h2 className="text-2xl font-bold text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-contrast-light)] mb-2 text-center">
        {workflow?.name ?? workflowName}
      </h2>

      {workflow?.description && (
        <p className="text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] text-center max-w-md mb-6">
          {workflow.description}
        </p>
      )}

      {/* Stats grid */}
      {stats && stats.execution_count > 0 && (
        <div className="grid grid-cols-2 md:grid-cols-4 gap-4 mb-8 w-full max-w-lg">
          {/* Execution count */}
          <div className="bg-app-surface dark:bg-[color:var(--color-neutral-gray-800)] rounded-xl p-4 text-center border border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)]">
            <div className="text-2xl font-bold text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-contrast-light)]">
              {stats.execution_count}
            </div>
            <div className="text-xs text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] mt-1">
              Total Runs
            </div>
          </div>

          {/* Success rate */}
          <div className="bg-app-surface dark:bg-[color:var(--color-neutral-gray-800)] rounded-xl p-4 text-center border border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)]">
            <div className={`text-2xl font-bold ${
              successRate >= 80 ? 'text-[color:var(--color-success-green-500)]' :
              successRate >= 50 ? 'text-[color:var(--color-warning-yellow-500)]' :
              'text-[color:var(--color-danger-red-500)]'
            }`}>
              {Math.round(successRate)}%
            </div>
            <div className="text-xs text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] mt-1 flex items-center justify-center gap-1">
              {successRate >= 80 ? <CheckCircle2 size={12} /> : <BarChart3 size={12} />}
              Success
            </div>
          </div>

          {/* Last run */}
          <div className="bg-app-surface dark:bg-[color:var(--color-neutral-gray-800)] rounded-xl p-4 text-center border border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)]">
            <div className="text-lg font-bold text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-contrast-light)]">
              {formatLastExecution(stats.last_execution)}
            </div>
            <div className="text-xs text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] mt-1 flex items-center justify-center gap-1">
              <Clock size={12} />
              Last Run
            </div>
          </div>

          {/* Avg duration */}
          {stats.avg_duration_ms && (
            <div className="bg-app-surface dark:bg-[color:var(--color-neutral-gray-800)] rounded-xl p-4 text-center border border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)]">
              <div className="text-lg font-bold text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-contrast-light)]">
                {formatDuration(stats.avg_duration_ms)}
              </div>
              <div className="text-xs text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] mt-1 flex items-center justify-center gap-1">
                <RefreshCw size={12} />
                Avg Time
              </div>
            </div>
          )}
        </div>
      )}

      {/* No executions yet message */}
      {(!stats || stats.execution_count === 0) && (
        <div className="bg-[color:var(--color-primary-blue-50)] dark:bg-[color:var(--color-primary-blue-900)]/20 rounded-xl p-4 mb-6 max-w-md text-center">
          <p className="text-sm text-app-primary dark:text-[color:var(--color-primary-blue-400)]">
            This workflow hasn't been executed yet. Click Run to start your first execution.
          </p>
        </div>
      )}

      {/* Execution Config Panel */}
      <ExecutionConfigPanel
        defaults={configDefaults}
        value={configSettings}
        onChange={handleConfigChange}
        collapsed={configCollapsed}
        onCollapseChange={setConfigCollapsed}
        showArtifactProfile
        className="w-full max-w-md mb-6"
      />

      {/* Action buttons */}
      <div className="flex items-center gap-4">
        <button
          onClick={handleRun}
          className="flex items-center gap-2 px-6 py-3 bg-flow-accent text-[color:var(--color-contrast-light)] font-medium rounded-xl hover:bg-app-primary transition-colors shadow-lg shadow-flow-accent/25"
        >
          <Play size={20} />
          Run Workflow
        </button>

        <button
          onClick={onChangeWorkflow}
          className="px-4 py-3 text-[color:var(--color-neutral-gray-600)] dark:text-[color:var(--color-neutral-gray-400)] font-medium rounded-xl hover:bg-[color:var(--color-neutral-gray-200)] dark:hover:bg-[color:var(--color-neutral-gray-800)] transition-colors"
        >
          Change Workflow
        </button>
      </div>
    </div>
  );
}
