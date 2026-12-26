import { Checkbox as RclCheckbox } from "@vrooli/react-component-library/Checkbox/1";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/1";
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import clsx from 'clsx'
import { format } from 'date-fns'
import {
  AlertTriangle,
  Filter,
  GitBranch,
  History,
  Lock,
  RefreshCw,
  Settings,
  Shield,
  Unlock
} from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { apiService } from '../services/api'
import { AutomatedFix, AutomatedFixConfig, AutomatedFixJobSnapshot, AutomatedFixRescanResult, AutomationTriggerSummary } from '../types/api'
import { Badge } from './common/BadgeAdapter'
import { Card } from "@vrooli/react-component-library/Card/1"
import { DataTable } from "@vrooli/react-component-library/DataTable/1"

type AutomationFormConfig = Pick<AutomatedFixConfig, 'violation_types' | 'severities' | 'strategy' | 'loop_delay_seconds' | 'timeout_seconds' | 'max_fixes' | 'model'>

type FixStrategy = 'critical_first' | 'security_first' | 'standards_first' | 'low_first'

const STRATEGY_OPTIONS: Array<{ value: FixStrategy; label: string; description: string }> = [
  { value: 'critical_first', label: 'Critical first', description: 'Address the highest severity findings first each loop.' },
  { value: 'security_first', label: 'Security first', description: 'Fix security vulnerabilities before standards violations.' },
  { value: 'standards_first', label: 'Standards first', description: 'Fix standards violations before security vulnerabilities.' },
  { value: 'low_first', label: 'Low priority first', description: 'Work upward from low severity issues for gradual clean-up.' },
]

const selectDefaultModel = (options: Array<{ value: string }>, fallback: string) => {
  const freeOption = options.find(option => option.value.toLowerCase().endsWith(':free'))
  return freeOption?.value ?? fallback
}

const FALLBACK_AUTOMATION_MODEL = 'openrouter/x-ai/grok-code-fast-1'

const MODEL_OPTION_BLUEPRINT = [
  { value: FALLBACK_AUTOMATION_MODEL, label: 'x-ai/grok-code-fast-1' },
  { value: 'openrouter/google/gemini-2.5-flash', label: 'google/gemini-2.5-flash' },
  { value: 'openrouter/openai/gpt-5', label: 'openai/gpt-5' },
  { value: 'openrouter/x-ai/grok-4-fast:free', label: 'x-ai/grok-4-fast:free' },
]

const DEFAULT_AUTOMATION_MODEL = selectDefaultModel(MODEL_OPTION_BLUEPRINT, FALLBACK_AUTOMATION_MODEL)

const MODEL_OPTIONS = MODEL_OPTION_BLUEPRINT.map(option =>
  option.value === DEFAULT_AUTOMATION_MODEL
    ? { ...option, label: `${option.label} (default)` }
    : option,
)

export default function AutomatedFixPanel() {
  const [showEnableDialog, setShowEnableDialog] = useState(false)
  const [enableConfig, setEnableConfig] = useState<AutomationFormConfig>({
    violation_types: ['security'] as Array<'security' | 'standards'>,
    severities: ['critical', 'high'] as Array<'low' | 'medium' | 'high' | 'critical'>,
    strategy: 'critical_first' as FixStrategy,
    loop_delay_seconds: 300,
    timeout_seconds: 3600,
    max_fixes: 0,
    model: DEFAULT_AUTOMATION_MODEL,
  })
  const [confirmationChecked, setConfirmationChecked] = useState(false)
  const [lastTriggerSummary, setLastTriggerSummary] = useState<AutomationTriggerSummary | null>(null)
  const [optimisticEnabled, setOptimisticEnabled] = useState<boolean | null>(null)

  const queryClient = useQueryClient()

  const { data: fixConfig, isLoading, refetch } = useQuery({
    queryKey: ['fixConfig'],
    queryFn: apiService.getFixConfig,
    refetchInterval: 30000,
  })

  const { data: fixHistory, isLoading: isFixHistoryLoading } = useQuery({
    queryKey: ['fixHistory'],
    queryFn: apiService.getFixHistory,
  })

  const { data: automationJobs, isLoading: areAutomationJobsLoading } = useQuery({
    queryKey: ['automationJobs'],
    queryFn: apiService.getFixJobs,
    refetchInterval: 5000,
  })

  const enableMutation = useMutation({
    mutationFn: () => apiService.enableAutomatedFixes({
      violation_types: enableConfig.violation_types,
      severities: enableConfig.severities,
      strategy: enableConfig.strategy,
      loop_delay_seconds: Math.max(0, enableConfig.loop_delay_seconds),
      timeout_seconds: Math.max(0, enableConfig.timeout_seconds),
      max_fixes: Math.max(0, enableConfig.max_fixes),
      model: enableConfig.model,
    }),
    onSuccess: (data) => {
      setOptimisticEnabled(true)
      setLastTriggerSummary(data.trigger_summary ?? null)
      queryClient.invalidateQueries({ queryKey: ['fixConfig'] })
      queryClient.invalidateQueries({ queryKey: ['automationJobs'] })
      setShowEnableDialog(false)
      setConfirmationChecked(false)
    },
  })

  const disableMutation = useMutation({
    mutationFn: apiService.disableAutomatedFixes,
    onSuccess: () => {
      setOptimisticEnabled(false)
      setLastTriggerSummary(null)
      queryClient.invalidateQueries({ queryKey: ['fixConfig'] })
    },
  })

  const rollbackMutation = useMutation({
    mutationFn: (fixId: string) => apiService.rollbackFix(fixId),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['fixHistory'] })
    },
  })

  const cancelJobMutation = useMutation({
    mutationFn: (jobId: string) => apiService.cancelFixJob(jobId),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['automationJobs'] })
    },
  })

  const violationTypeOptions = [
    { value: 'security' as const, label: 'Security (vulnerabilities)' },
    { value: 'standards' as const, label: 'Standards (rule violations)' },
  ]

  const severityOptions = useMemo(() => [
    { value: 'critical' as const, label: 'Critical' },
    { value: 'high' as const, label: 'High' },
    { value: 'medium' as const, label: 'Medium' },
    { value: 'low' as const, label: 'Low' },
  ], [])

  const violationTypeLabels: Record<'security' | 'standards', string> = {
    security: 'Security',
    standards: 'Standards',
  }

  const severityBadgeVariant = (severity: string) => {
    switch (severity) {
      case 'critical':
        return 'danger'
      case 'high':
        return 'warning'
      case 'medium':
        return 'default'
      case 'low':
        return 'info'
      default:
        return 'default'
    }
  }

  const statusBadgeVariant = (status: AutomatedFix['status']) => {
    switch (status) {
      case 'applied':
        return 'success'
      case 'in_progress':
        return 'warning'
      case 'rolled_back':
        return 'info'
      case 'failed':
        return 'danger'
      default:
        return 'default'
    }
  }

  const activeSummary = lastTriggerSummary ?? fixConfig?.trigger_summary ?? null
  const skippedSummaryCount = activeSummary?.skipped ? Object.keys(activeSummary.skipped).length : 0

  useEffect(() => {
    if (!fixConfig) {
      return
    }

    const nextConfig = {
      violation_types: [...fixConfig.violation_types],
      severities: [...fixConfig.severities],
      strategy: fixConfig.strategy,
      loop_delay_seconds: fixConfig.loop_delay_seconds,
      timeout_seconds: fixConfig.timeout_seconds,
      max_fixes: fixConfig.max_fixes,
      model: fixConfig.model || DEFAULT_AUTOMATION_MODEL,
    } as AutomationFormConfig

    if (!showEnableDialog) {
      setEnableConfig(nextConfig)
      setLastTriggerSummary(fixConfig.trigger_summary ?? null)
    }

    setOptimisticEnabled(fixConfig.enabled)
  }, [fixConfig, showEnableDialog])

  const currentEnabled =
    optimisticEnabled !== null ? optimisticEnabled : fixConfig?.enabled ?? false

  const automationStatusLabel = isLoading && fixConfig === undefined && optimisticEnabled === null
    ? 'Loading configuration…'
    : currentEnabled
      ? 'Automated Fixes are ENABLED'
      : 'Automated Fixes are DISABLED'

  const automationStatusBody = isLoading && fixConfig === undefined && optimisticEnabled === null
    ? 'Fetching the latest automation settings…'
    : currentEnabled
      ? activeSummary && activeSummary.candidate_count === 0
        ? 'Automation is active but no matching issues are currently queued.'
        : '⚠️ System can automatically apply code fixes based on configuration'
      : '✅ System is in safe mode - no automatic fixes will be applied'

  const automationCardClass = clsx(
    'border-2',
    isLoading
      ? 'border-dark-200 bg-white'
      : currentEnabled
        ? 'border-warning-500 bg-warning-50/30'
        : 'border-success-500 bg-success-50/30'
  )

  const safetyStatusVariant = (status?: string) => {
    switch (status) {
      case 'disabled':
        return 'success'
      case 'guarded':
        return 'default'
      case 'moderate':
        return 'warning'
      case 'high-risk':
        return 'danger'
      default:
        return 'default'
    }
  }

  const jobStatusVariant = (status: AutomatedFixJobSnapshot['status']) => {
    switch (status) {
      case 'running':
        return 'warning'
      case 'pending':
        return 'info'
      case 'completed':
        return 'success'
      case 'failed':
        return 'danger'
      case 'cancelled':
        return 'default'
      default:
        return 'default'
    }
  }

  const latestLoopSummary = (job: AutomatedFixJobSnapshot) => {
    if (!job.loops || job.loops.length === 0) {
      return job.message || 'No loops executed yet'
    }
    const latest = job.loops[job.loops.length - 1]
    if (!latest) {
      return job.message || 'No loops executed yet'
    }
    const parts: string[] = []
    if (latest.message) {
      parts.push(latest.message)
    }
    if (latest.rescan_triggered && latest.rescan_results && latest.rescan_results.length > 0) {
      const rescanText = latest.rescan_results
        .map((result: AutomatedFixRescanResult) => `${result.type}: ${result.status}${result.message ? ` (${result.message})` : ''}`)
        .join('; ')
      parts.push(`Rescan — ${rescanText}`)
    }
    if (parts.length === 0) {
      parts.push('Loop completed')
    }
    return parts.join(' • ')
  }

  return (
    <div className="space-y-6 animate-in">
      {/* Header with Critical Safety Notice */}
      <div>
        <h1 className="text-2xl font-bold text-dark-900">Automated Fix Management</h1>
        <p className="text-dark-500 mt-1">Configure and monitor automated vulnerability fixes</p>
      </div>

      {activeSummary && (
        <Card padding="spacious" className="border border-dark-200 bg-dark-50">
          <div className="flex flex-col gap-2">
            <div className="flex items-center gap-3">
              <History className="h-5 w-5 text-primary-500" />
              <div>
                {activeSummary.candidate_count === 0 ? (
                  <>
                    <p className="text-sm font-semibold text-dark-800">No scenarios matched this configuration</p>
                    <p className="text-xs text-dark-600">
                      Adjust the enabled severities or violation types to schedule automated fixes.
                    </p>
                  </>
                ) : (
                  <>
                    <p className="text-sm font-semibold text-dark-800">
                      Started {activeSummary.jobs_started} job{activeSummary.jobs_started === 1 ? '' : 's'} across {activeSummary.candidate_count}{' '}
                      scenario{activeSummary.candidate_count === 1 ? '' : 's'}
                    </p>
                    <p className="text-xs text-dark-600">
                      {skippedSummaryCount > 0
                        ? `${skippedSummaryCount} scenario${skippedSummaryCount === 1 ? ' was' : 's were'} skipped — most commonly due to already running jobs or no matching violations.`
                        : 'All eligible scenarios were queued for automated fixes.'}
                    </p>
                  </>
                )}
              </div>
            </div>
            {activeSummary.skipped && skippedSummaryCount > 0 && (
              <div className="rounded-md bg-white p-3 text-xs text-dark-600">
                <p className="font-medium text-dark-700 mb-1">Latest skipped scenarios</p>
                <ul className="list-disc pl-5 space-y-1">
                  {Object.entries(activeSummary.skipped)
                    .slice(0, 3)
                    .map(([scenario, reason]) => (
                      <li key={scenario}>
                        <span className="font-semibold text-dark-700">{scenario}</span>: {reason}
                      </li>
                    ))}
                </ul>
                {skippedSummaryCount > 3 && (
                  <p className="mt-2 text-dark-500">{skippedSummaryCount - 3} more scenario{skippedSummaryCount - 3 === 1 ? ' was' : 's were'} skipped.</p>
                )}
              </div>
            )}
          </div>
        </Card>
      )}

      {/* Safety Status Card */}
      <Card padding="spacious" className={automationCardClass}>
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-4">
            {fixConfig?.enabled ? (
              <div className="flex h-12 w-12 items-center justify-center rounded-full bg-warning-500 text-white">
                <Unlock className="h-6 w-6" />
              </div>
            ) : (
              <div className="flex h-12 w-12 items-center justify-center rounded-full bg-success-500 text-white">
                <Lock className="h-6 w-6" />
              </div>
            )}
            <div>
              <h2 className="text-lg font-bold text-dark-900">{automationStatusLabel}</h2>
              <p className="text-sm text-dark-600">{automationStatusBody}</p>
            </div>
          </div>

          <div className="flex gap-2">
            {fixConfig?.enabled ? (
              <RclButton
                onClick={() => disableMutation.mutate()}
                disabled={disableMutation.isPending || isLoading}
                className="flex items-center gap-2 rounded-lg bg-danger-500 px-4 py-2 text-sm font-medium text-white hover:bg-danger-600 transition-colors"
              >
                {disableMutation.isPending ? (
                  <RefreshCw className="h-4 w-4 animate-spin" />
                ) : (
                  <Lock className="h-4 w-4" />
                )}
                Disable Now
              </RclButton>
            ) : (
              <RclButton
                onClick={() => {
                  if (fixConfig) {
                    setEnableConfig({
                      violation_types: [...fixConfig.violation_types],
                      severities: [...fixConfig.severities],
                      strategy: fixConfig.strategy,
                      loop_delay_seconds: fixConfig.loop_delay_seconds,
                      timeout_seconds: fixConfig.timeout_seconds,
                      max_fixes: fixConfig.max_fixes,
                      model: fixConfig.model || DEFAULT_AUTOMATION_MODEL,
                    })
                  }
                  setShowEnableDialog(true)
                }}
                disabled={isLoading}
                className="flex items-center gap-2 rounded-lg bg-dark-700 px-4 py-2 text-sm font-medium text-white hover:bg-dark-800 transition-colors"
              >
                <Settings className="h-4 w-4" />
                Configure & Enable
              </RclButton>
            )}
            <RclButton
              onClick={() => refetch()}
              className="flex items-center justify-center rounded-lg bg-dark-100 p-2 text-dark-700 hover:bg-dark-200 transition-colors"
            >
              <RefreshCw className="h-4 w-4" />
            </RclButton>
          </div>
        </div>
      </Card>

      {/* Active Automation Jobs */}
      <Card padding="spacious">
        <div className="flex items-center justify-between mb-4">
          <h3 className="text-lg font-semibold text-dark-900">Active Automation Jobs</h3>
          <RclButton
            onClick={() => queryClient.invalidateQueries({ queryKey: ['automationJobs'] })}
            className="flex items-center gap-2 rounded-lg bg-dark-100 px-3 py-1 text-sm text-dark-600 hover:bg-dark-200 transition-colors"
          >
            <RefreshCw className="h-4 w-4" />
            Refresh
          </RclButton>
        </div>

        {areAutomationJobsLoading ? (
          <p role="status" className="py-8 text-center text-sm text-dark-600">Loading automation jobs…</p>
        ) : (
          <DataTable
            caption="Active Automation Jobs"
            rows={automationJobs ?? []}
            getRowKey={(job) => job.id}
            hideQueryControls
            hideDensityControl
            emptyMessage="No automation jobs are currently running"
            emptyDetail="Launch an automated fix to see live telemetry"
            columns={[
              { id: 'job', header: 'Job ID', accessor: (job) => job.id.substring(0, 8) + '...', searchValue: (job) => job.id },
              { id: 'run', header: 'Run', accessor: (job) => job.automation_run_id.substring(0, 8) + '...', searchValue: (job) => job.automation_run_id },
              { id: 'model', header: 'Model', accessor: (job) => MODEL_OPTIONS.find(option => option.value === job.model)?.label || job.model || 'Default' },
              { id: 'status', header: 'Status', accessor: (job) => <Badge variant={jobStatusVariant(job.status)} size="sm" className="capitalize">{job.status}</Badge> },
              { id: 'loops', header: 'Loops', accessor: (job) => {
                const latestLoop = job.loops?.at(-1)
                const latestDuration = latestLoop ? `${latestLoop.duration_seconds.toFixed(1)}s` : ''
                return `${job.loops_completed} loop${job.loops_completed === 1 ? '' : 's'}${latestDuration ? ` • ${latestDuration}` : ''}`
              } },
              { id: 'issues', header: 'Issues', accessor: (job) => `${job.issues_attempted}${job.max_fixes ? ` / ${job.max_fixes}` : ''}` },
              { id: 'latest', header: 'Latest Loop', accessor: latestLoopSummary },
              { id: 'started', header: 'Started', accessor: (job) => format(new Date(job.started_at), 'MMM d, HH:mm') },
            ]}
            rowActions={[{
              id: 'cancel',
              label: 'Cancel',
              onSelect: (job) => cancelJobMutation.mutate(job.id),
              disabled: (job) => cancelJobMutation.isPending || (job.status !== 'running' && job.status !== 'pending'),
            }]}
          />
        )}
      </Card>

      {/* Current Configuration */}
      <div className="grid gap-6 lg:grid-cols-2">
        <Card padding="spacious">
          <h3 className="text-lg font-semibold text-dark-900 mb-4">Current Configuration</h3>

          {isLoading ? (
            <div className="space-y-3">
              {[1, 2, 3, 4].map(i => (
                <div key={i} className="h-12 bg-dark-100 rounded animate-pulse" />
              ))}
            </div>
          ) : fixConfig ? (
            <div className="space-y-4">
              <div className="flex items-center justify-between">
                <span className="text-sm font-medium text-dark-700">Safety Posture</span>
                <Badge variant={safetyStatusVariant(fixConfig.safety_status)}>
                  {fixConfig.safety_status || 'unknown'}
                </Badge>
              </div>

              <div>
                <p className="text-sm font-medium text-dark-700 mb-2">Violation Types</p>
                <div className="flex flex-wrap gap-2">
                  {fixConfig.violation_types.map(type => (
                    <Badge key={type} variant="primary" size="sm">{violationTypeLabels[type]}</Badge>
                  ))}
                </div>
              </div>

              <div>
                <p className="text-sm font-medium text-dark-700 mb-2">Target Severities</p>
                <div className="flex flex-wrap gap-2">
                  {fixConfig.severities.map(severity => (
                    <Badge key={severity} variant={severityBadgeVariant(severity)} size="sm">
                      {severity}
                    </Badge>
                  ))}
                </div>
              </div>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div>
                  <p className="text-sm font-medium text-dark-700">Strategy</p>
                  <p className="text-sm text-dark-500">
                    {STRATEGY_OPTIONS.find(option => option.value === fixConfig.strategy)?.label || fixConfig.strategy}
                  </p>
                </div>
                <div>
                  <p className="text-sm font-medium text-dark-700">Loop Delay</p>
                  <p className="text-sm text-dark-500">
                    {fixConfig.loop_delay_seconds ? `${fixConfig.loop_delay_seconds}s between loops` : 'No delay between loops'}
                  </p>
                </div>
                <div>
                  <p className="text-sm font-medium text-dark-700">Job Timeout</p>
                  <p className="text-sm text-dark-500">
                    {fixConfig.timeout_seconds ? `${fixConfig.timeout_seconds}s maximum runtime` : 'No timeout'}
                  </p>
                </div>
                <div>
                  <p className="text-sm font-medium text-dark-700">Auto-disable Threshold</p>
                  <p className="text-sm text-dark-500">
                    {fixConfig.max_fixes ? `${fixConfig.max_fixes} fixes before disabling` : 'Unlimited fixes'}
                  </p>
                </div>
                <div className="sm:col-span-2">
                  <p className="text-sm font-medium text-dark-700">Model</p>
                  <p className="text-sm text-dark-500">
                    {MODEL_OPTIONS.find(option => option.value === fixConfig.model)?.label || fixConfig.model || 'Default'}
                  </p>
                </div>
              </div>

              {fixConfig.updated_at && (
                <div className="flex items-center justify-between">
                  <span className="text-sm font-medium text-dark-700">Last Updated</span>
                  <span className="text-dark-500 text-sm">
                    {new Date(fixConfig.updated_at).toLocaleString()}
                  </span>
                </div>
              )}
            </div>
          ) : null}
        </Card>

        {/* Safety Controls */}
        <Card padding="spacious">
          <h3 className="text-lg font-semibold text-dark-900 mb-4">Safety Controls</h3>

          <div className="space-y-3">
            <div className="flex items-start gap-3 p-3 rounded-lg bg-dark-50">
              <Shield className="h-5 w-5 text-primary-500 mt-0.5" />
              <div className="flex-1">
                <p className="text-sm font-medium text-dark-900">Policy-Based Targeting</p>
                <p className="text-xs text-dark-600 mt-0.5">
                  Automation only runs for the violation types you explicitly select
                </p>
              </div>
            </div>

            <div className="flex items-start gap-3 p-3 rounded-lg bg-dark-50">
              <Filter className="h-5 w-5 text-primary-500 mt-0.5" />
              <div className="flex-1">
                <p className="text-sm font-medium text-dark-900">Severity Guardrails</p>
                <p className="text-xs text-dark-600 mt-0.5">
                  Restrict fixes to high-impact issues or broaden coverage intentionally
                </p>
              </div>
            </div>

            <div className="flex items-start gap-3 p-3 rounded-lg bg-dark-50">
              <History className="h-5 w-5 text-primary-500 mt-0.5" />
              <div className="flex-1">
                <p className="text-sm font-medium text-dark-900">Agent Telemetry</p>
                <p className="text-xs text-dark-600 mt-0.5">
                  Every automated run is tracked with agent IDs and timestamps
                </p>
              </div>
            </div>

            <div className="flex items-start gap-3 p-3 rounded-lg bg-dark-50">
              <GitBranch className="h-5 w-5 text-primary-500 mt-0.5" />
              <div className="flex-1">
                <p className="text-sm font-medium text-dark-900">Git-Based Recovery</p>
                <p className="text-xs text-dark-600 mt-0.5">
                  Rely on Git history or dedicated backup scenarios for full rollbacks
                </p>
              </div>
            </div>
          </div>
        </Card>
      </div>

      {/* Fix History */}
      <Card padding="spacious">
        <h3 className="text-lg font-semibold text-dark-900 mb-4">Fix History</h3>

        {isFixHistoryLoading ? (
          <p role="status" className="py-8 text-center text-sm text-dark-600">Loading fix history…</p>
        ) : (
          <DataTable
            caption="Fix History"
            rows={fixHistory ?? []}
            getRowKey={(fix) => fix.id}
            hideQueryControls
            hideDensityControl
            emptyMessage="No fixes have been applied yet"
            emptyDetail="Automated fixes are currently disabled"
            columns={[
              { id: 'fix', header: 'Fix ID', accessor: (fix) => `${fix.id.substring(0, 8)}...`, searchValue: (fix) => fix.id },
              { id: 'run', header: 'Run', accessor: (fix) => fix.automation_run_id ? `${fix.automation_run_id.substring(0, 8)}...` : '—' },
              { id: 'scenario', header: 'Scenario', accessor: (fix) => fix.scenario_name },
              { id: 'type', header: 'Type', accessor: (fix) => <Badge variant="default" size="sm">{violationTypeLabels[fix.violation_type]}</Badge> },
              { id: 'severity', header: 'Severity', accessor: (fix) => <Badge variant={severityBadgeVariant(fix.severity)} size="sm">{fix.severity}</Badge> },
              { id: 'status', header: 'Status', accessor: (fix) => <Badge variant={statusBadgeVariant(fix.status)} size="sm">{fix.status.replace('_', ' ')}</Badge> },
              { id: 'issues', header: 'Issues', accessor: (fix) => fix.issue_count },
              { id: 'applied', header: 'Applied', accessor: (fix) => fix.applied_at && !isNaN(new Date(fix.applied_at).getTime()) ? format(new Date(fix.applied_at), 'MMM d, HH:mm') : 'N/A' },
            ]}
            rowActions={[{
              id: 'rollback',
              label: 'Rollback',
              onSelect: (fix) => rollbackMutation.mutate(fix.id),
              disabled: (fix) => rollbackMutation.isPending || fix.status !== 'applied',
            }]}
          />
        )}
      </Card>

      {/* Enable Dialog */}
      {showEnableDialog && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 backdrop-blur-sm">
          <div className="w-full max-w-2xl bg-white rounded-xl shadow-xl p-6 m-4">
            <div className="flex items-center gap-3 mb-4">
              <AlertTriangle className="h-8 w-8 text-warning-500" />
              <h2 className="text-xl font-bold text-dark-900">Enable Automated Fixes</h2>
            </div>

            <div className="mb-6 p-4 rounded-lg bg-warning-50 border border-warning-300">
              <p className="text-sm font-medium text-warning-900 mb-2">⚠️ Critical Safety Warning</p>
              <p className="text-sm text-warning-800">
                Enabling automated fixes allows the system to modify your code automatically.
                While policy guardrails are in place, you should understand the risks:
              </p>
              <ul className="mt-2 space-y-1 text-sm text-warning-700 list-disc list-inside">
                <li>Fix agents run with full workspace permissions</li>
                <li>Changes land without human-in-the-loop review</li>
                <li>Always validate scenarios after automation runs</li>
                <li>Use Git or dedicated backup scenarios to recover</li>
              </ul>
            </div>

            <div className="space-y-4 mb-6">
              <div>
                <label className="block text-sm font-medium text-dark-700 mb-2">
                  Violation Types
                </label>
                <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                  {violationTypeOptions.map(option => (
                    <label key={option.value} className="flex items-center gap-2">
                      <RclCheckbox
                        checked={enableConfig.violation_types.includes(option.value)}
                        onChange={(e) => {
                          if (e.target.checked) {
                            setEnableConfig(prev => ({
                              ...prev,
                              violation_types: [...prev.violation_types, option.value]
                            }))
                          } else {
                            setEnableConfig(prev => ({
                              ...prev,
                              violation_types: prev.violation_types.filter(type => type !== option.value)
                            }))
                          }
                        }}
                        className="rounded text-primary-500 focus:ring-primary-500"
                      />
                      <span className="text-sm text-dark-700">{option.label}</span>
                    </label>
                  ))}
                </div>
              </div>

              <div>
                <label className="block text-sm font-medium text-dark-700 mb-2">
                  Target Severities
                </label>
                <div className="grid grid-cols-2 gap-2">
                  {severityOptions.map(option => (
                    <label key={option.value} className="flex items-center gap-2">
                      <RclCheckbox
                        checked={enableConfig.severities.includes(option.value)}
                        onChange={(e) => {
                          if (e.target.checked) {
                            setEnableConfig(prev => ({
                              ...prev,
                              severities: [...prev.severities, option.value]
                            }))
                          } else {
                            setEnableConfig(prev => ({
                              ...prev,
                              severities: prev.severities.filter(sev => sev !== option.value)
                            }))
                          }
                        }}
                        className="rounded text-primary-500 focus:ring-primary-500"
                      />
                      <span className="text-sm text-dark-700">{option.label}</span>
                    </label>
                  ))}
                </div>
                <p className="text-xs text-dark-500 mt-2">
                  Tip: keep automation restricted to high / critical issues unless you need deeper coverage.
                </p>
              </div>

              <div>
                <label className="block text-sm font-medium text-dark-700 mb-2">
                  Strategy
                </label>
                <RclSelect
                  value={enableConfig.strategy}
                  onChange={(e) => setEnableConfig(prev => ({ ...prev, strategy: e.target.value as FixStrategy }))}
                  options={STRATEGY_OPTIONS}
                  aria-label="Strategy"
                  className="w-full"
                />
                <p className="text-xs text-dark-500 mt-2">
                  {STRATEGY_OPTIONS.find(option => option.value === enableConfig.strategy)?.description}
                </p>
              </div>

              <div>
                <label className="block text-sm font-medium text-dark-700 mb-2">
                  Model
                </label>
                <RclSelect
                  value={enableConfig.model}
                  onChange={(e) => setEnableConfig(prev => ({ ...prev, model: e.target.value }))}
                  options={MODEL_OPTIONS}
                  aria-label="Model"
                  className="w-full"
                />
                <p className="text-xs text-dark-500 mt-2">Pick which model automated fix agents will use.</p>
              </div>

              <div className="grid gap-4 sm:grid-cols-2">
                <div>
                  <label className="block text-sm font-medium text-dark-700 mb-2">
                    Loop Delay (seconds)
                  </label>
                  <RclInput
                    type="number"
                    min={0}
                    value={enableConfig.loop_delay_seconds}
                    onChange={(e) => setEnableConfig(prev => ({ ...prev, loop_delay_seconds: Number(e.target.value) }))}
                    className="w-full rounded-lg border border-dark-300 bg-white px-4 py-2 text-dark-900 focus:border-primary-500 focus:ring-2 focus:ring-primary-500/20"
                  />
                  <p className="text-xs text-dark-500 mt-1">0 = no delay between automation loops.</p>
                </div>
                <div>
                  <label className="block text-sm font-medium text-dark-700 mb-2">
                    Timeout (seconds)
                  </label>
                  <RclInput
                    type="number"
                    min={0}
                    value={enableConfig.timeout_seconds}
                    onChange={(e) => setEnableConfig(prev => ({ ...prev, timeout_seconds: Number(e.target.value) }))}
                    className="w-full rounded-lg border border-dark-300 bg-white px-4 py-2 text-dark-900 focus:border-primary-500 focus:ring-2 focus:ring-primary-500/20"
                  />
                  <p className="text-xs text-dark-500 mt-1">0 = no maximum runtime.</p>
                </div>
              </div>

              <div>
                <label className="block text-sm font-medium text-dark-700 mb-2">
                  Auto-disable after (fix count)
                </label>
                <RclInput
                  type="number"
                  min={0}
                  value={enableConfig.max_fixes}
                  onChange={(e) => setEnableConfig(prev => ({ ...prev, max_fixes: Number(e.target.value) }))}
                  className="w-full rounded-lg border border-dark-300 bg-white px-4 py-2 text-dark-900 focus:border-primary-500 focus:ring-2 focus:ring-primary-500/20"
                />
                <p className="text-xs text-dark-500 mt-1">0 = unlimited automated fixes before disabling.</p>
              </div>
            </div>

            <div className="mb-6 p-4 rounded-lg bg-danger-50 border border-danger-300">
              <label className="flex items-start gap-2">
                <RclCheckbox
                  checked={confirmationChecked}
                  onChange={(e) => setConfirmationChecked(e.target.checked)}
                  className="rounded text-danger-500 mt-1"
                />
                <span className="text-sm text-danger-900">
                  I understand the risks and confirm that I want to enable automated fixes
                  with the above configuration. I have backups of my code and will test
                  thoroughly after any fixes are applied.
                </span>
              </label>
            </div>

            <div className="flex gap-3 justify-end">
              <RclButton
                onClick={() => {
                  setShowEnableDialog(false)
                  setConfirmationChecked(false)
                }}
                className="px-4 py-2 text-sm font-medium text-dark-700 hover:bg-dark-100 rounded-lg transition-colors"
              >
                Cancel
              </RclButton>
              <RclButton
                onClick={() => enableMutation.mutate()}
                disabled={!confirmationChecked || enableConfig.violation_types.length === 0 || enableConfig.severities.length === 0 || enableMutation.isPending}
                className="flex items-center gap-2 px-4 py-2 text-sm font-medium text-white bg-danger-500 hover:bg-danger-600 rounded-lg disabled:opacity-50 disabled:cursor-not-allowed transition-colors"
              >
                {enableMutation.isPending ? (
                  <>
                    <RefreshCw className="h-4 w-4 animate-spin" />
                    Enabling...
                  </>
                ) : (
                  <>
                    <Unlock className="h-4 w-4" />
                    Enable Automated Fixes
                  </>
                )}
              </RclButton>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
