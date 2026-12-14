import React, { useEffect, useState, useCallback } from 'react';
import {
  CalendarClock,
  Play,
  Pause,
  PlayCircle,
  Trash2,
  Plus,
  RefreshCw,
  Edit2,
  Clock,
  Loader2,
  XCircle,
  ChevronRight,
  X,
  CalendarDays,
  Globe2,
  List,
} from 'lucide-react';
import {
  useScheduleStore,
  type WorkflowSchedule,
  type CreateScheduleInput,
  type UpdateScheduleInput,
  formatNextRun,
  describeCron,
} from '@stores/scheduleStore';
import { useWorkflowStore } from '@stores/workflowStore';
import { TabEmptyState } from './previews/TabEmptyState';
import { ScheduleModal } from '@/views/SettingsView/sections/schedules';
import { CalendarView } from '@/views/SettingsView/sections/schedules/calendar/CalendarView';
import { AlertDialog } from '@vrooli/react-component-library/AlertDialog/2';

type ViewMode = 'list' | 'calendar';

interface SchedulesTabProps {
  onNavigateToWorkflow?: (projectId: string, workflowId: string) => void;
  onNavigateToExecution?: (executionId: string, workflowId: string) => void;
  onNavigateToHome?: () => void;
}

// Schedule card component
const ScheduleCard: React.FC<{
  schedule: WorkflowSchedule;
  onToggle: () => void;
  onTrigger: () => void;
  onEdit: () => void;
  onDelete: () => void;
  onViewWorkflow?: () => void;
  isLoading?: boolean;
}> = ({ schedule, onToggle, onTrigger, onEdit, onDelete, onViewWorkflow, isLoading }) => {
  const statusColor = schedule.is_active
    ? 'bg-[color:var(--color-success-green-500)]/10 border-[color:var(--color-success-green-500)]/30 text-[color:var(--color-success-green-400)]'
    : 'bg-[color:var(--color-neutral-gray-500)]/10 border-[color:var(--color-neutral-gray-500)]/30 text-[color:var(--color-neutral-gray-400)]';

  const nextRunLabel = schedule.is_active
    ? formatNextRun(schedule.next_run_at, schedule.next_run_human)
    : 'Paused';

  return (
    <div className="group p-4 rounded-lg border border-[color:var(--color-neutral-gray-700)]/50 bg-[color:var(--color-neutral-gray-800)]/50 hover:border-[color:var(--color-neutral-gray-600)] transition-colors">
      <div className="flex items-start justify-between gap-4">
        <div className="flex items-start gap-3 min-w-0 flex-1">
          <div className={`p-2 rounded-lg ${statusColor}`}>
            <CalendarClock size={18} />
          </div>
          <div className="min-w-0 flex-1">
            <div className="font-medium text-surface truncate">{schedule.name}</div>
            {schedule.workflow_name && (
              onViewWorkflow ? (
                <button
                  onClick={onViewWorkflow}
                  className="text-xs text-[color:var(--color-neutral-gray-500)] hover:text-[color:var(--color-neutral-gray-300)] truncate flex items-center gap-1 transition-colors"
                >
                  {schedule.workflow_name}
                  <ChevronRight size={12} />
                </button>
              ) : (
                <span className="text-xs text-[color:var(--color-neutral-gray-500)] truncate">
                  {schedule.workflow_name}
                </span>
              )
            )}
            {schedule.description && (
              <div className="text-xs text-[color:var(--color-neutral-gray-500)] mt-1 line-clamp-1">
                {schedule.description}
              </div>
            )}
            <div className="flex items-center gap-3 mt-2 text-xs text-[color:var(--color-neutral-gray-400)]">
              <span className="flex items-center gap-1">
                <Clock size={12} />
                {describeCron(schedule.cron_expression)}
              </span>
              <span className="flex items-center gap-1">
                <Globe2 size={12} />
                {schedule.timezone}
              </span>
            </div>
            <div className="flex items-center gap-2 mt-2">
              <span
                className={`inline-flex items-center gap-1.5 px-2 py-0.5 rounded text-xs font-medium ${
                  schedule.is_active
                    ? 'bg-[color:var(--color-success-green-500)]/10 text-[color:var(--color-success-green-400)]'
                    : 'bg-[color:var(--color-neutral-gray-500)]/10 text-[color:var(--color-neutral-gray-400)]'
                }`}
              >
                {schedule.is_active ? (
                  <>
                    <div className="w-1.5 h-1.5 rounded-full bg-[color:var(--color-success-green-400)] animate-pulse" />
                    Active
                  </>
                ) : (
                  <>
                    <Pause size={10} />
                    Paused
                  </>
                )}
              </span>
              <span className="text-xs text-[color:var(--color-neutral-gray-500)]">{nextRunLabel}</span>
            </div>
          </div>
        </div>

        <div className="flex items-center gap-1 opacity-0 group-hover:opacity-100 transition-opacity">
          <button
            onClick={onTrigger}
            disabled={isLoading}
            className="p-2 text-[color:var(--color-primary-blue-400)] hover:text-[color:var(--color-primary-blue-300)] hover:bg-[color:var(--color-primary-blue-500)]/10 rounded-lg transition-colors disabled:opacity-50"
            title="Run now"
          >
            <PlayCircle size={16} />
          </button>
          <button
            onClick={onToggle}
            disabled={isLoading}
            className={`p-2 rounded-lg transition-colors disabled:opacity-50 ${
              schedule.is_active
                ? 'text-[color:var(--color-warning-amber-400)] hover:text-[color:var(--color-warning-amber-300)] hover:bg-[color:var(--color-warning-amber-500)]/10'
                : 'text-[color:var(--color-success-green-400)] hover:text-[color:var(--color-success-green-300)] hover:bg-[color:var(--color-success-green-500)]/10'
            }`}
            title={schedule.is_active ? 'Pause schedule' : 'Resume schedule'}
          >
            {schedule.is_active ? <Pause size={16} /> : <Play size={16} />}
          </button>
          <button
            onClick={onEdit}
            disabled={isLoading}
            className="p-2 text-[color:var(--color-neutral-gray-400)] hover:text-[color:var(--color-neutral-gray-300)] hover:bg-[color:var(--color-neutral-gray-700)] rounded-lg transition-colors disabled:opacity-50"
            title="Edit schedule"
          >
            <Edit2 size={16} />
          </button>
          <button
            onClick={onDelete}
            disabled={isLoading}
            className="p-2 text-[color:var(--color-danger-red-400)] hover:text-[color:var(--color-danger-red-300)] hover:bg-[color:var(--color-danger-red-500)]/10 rounded-lg transition-colors disabled:opacity-50"
            title="Delete schedule"
          >
            <Trash2 size={16} />
          </button>
        </div>
      </div>
    </div>
  );
};

// Empty state preview component
const SchedulesEmptyPreview: React.FC = () => {
  return (
    <div className="space-y-3">
      {[
        { name: 'Daily health check', time: '9:00 AM', status: 'active' },
        { name: 'Weekly report', time: 'Monday 8:00 AM', status: 'active' },
        { name: 'Monthly cleanup', time: '1st of month', status: 'paused' },
      ].map((item, idx) => (
        <div
          key={idx}
          className="flex items-center gap-3 p-3 rounded-lg bg-[color:var(--color-neutral-gray-800)]/50 border border-[color:var(--color-neutral-gray-700)]/50"
        >
          <div
            className={`p-1.5 rounded-lg ${
              item.status === 'active'
                ? 'bg-[color:var(--color-success-green-500)]/10 text-[color:var(--color-success-green-400)]'
                : 'bg-[color:var(--color-neutral-gray-500)]/10 text-[color:var(--color-neutral-gray-400)]'
            }`}
          >
            <CalendarClock size={14} />
          </div>
          <div className="flex-1 min-w-0">
            <div className="text-sm text-surface truncate">{item.name}</div>
            <div className="text-xs text-[color:var(--color-neutral-gray-500)]">{item.time}</div>
          </div>
          <div
            className={`w-2 h-2 rounded-full ${
              item.status === 'active' ? 'bg-[color:var(--color-success-green-400)] animate-pulse' : 'bg-[color:var(--color-neutral-gray-500)]'
            }`}
          />
        </div>
      ))}
    </div>
  );
};

export const SchedulesTab: React.FC<SchedulesTabProps> = ({
  onNavigateToWorkflow,
  onNavigateToExecution,
  onNavigateToHome,
}) => {
  const {
    schedules,
    isLoading,
    error,
    fetchSchedules,
    createSchedule,
    updateSchedule,
    deleteSchedule,
    toggleSchedule,
    triggerSchedule,
    clearError,
  } = useScheduleStore();

  const { workflows, loadWorkflows } = useWorkflowStore();

  const [viewMode, setViewMode] = useState<ViewMode>('list');
  const [isModalOpen, setIsModalOpen] = useState(false);
  const [editingSchedule, setEditingSchedule] = useState<WorkflowSchedule | null>(null);
  const [selectedWorkflowId, setSelectedWorkflowId] = useState<string | null>(null);
  const [defaultDate, setDefaultDate] = useState<Date | null>(null);
  const [isRefreshing, setIsRefreshing] = useState(false);
  const [deleteConfirm, setDeleteConfirm] = useState<string | null>(null);

  useEffect(() => {
    void fetchSchedules();
    void loadWorkflows();
  }, [fetchSchedules, loadWorkflows]);

  const handleRefresh = useCallback(async () => {
    setIsRefreshing(true);
    await fetchSchedules();
    setIsRefreshing(false);
  }, [fetchSchedules]);

  const handleCreateSchedule = (date?: Date) => {
    setEditingSchedule(null);
    setSelectedWorkflowId(null);
    setDefaultDate(date ?? null);
    setIsModalOpen(true);
  };

  const handleEditSchedule = (schedule: WorkflowSchedule) => {
    setEditingSchedule(schedule);
    setSelectedWorkflowId(schedule.workflow_id);
    setDefaultDate(null);
    setIsModalOpen(true);
  };

  // Calendar-specific handlers
  const handleCalendarCreateSchedule = useCallback((date: Date) => {
    handleCreateSchedule(date);
  }, []);

  const handleCalendarEditSchedule = useCallback((scheduleId: string) => {
    const schedule = schedules.find(s => s.id === scheduleId);
    if (schedule) {
      handleEditSchedule(schedule);
    }
  }, [schedules]);

  const handleCloseModal = useCallback(() => {
    setIsModalOpen(false);
    setEditingSchedule(null);
    setSelectedWorkflowId(null);
    setDefaultDate(null);
  }, []);

  const handleSaveSchedule = async (input: CreateScheduleInput | UpdateScheduleInput, workflowId: string) => {
    if (editingSchedule) {
      await updateSchedule(editingSchedule.id, input as UpdateScheduleInput);
    } else if (workflowId) {
      await createSchedule(workflowId, input as CreateScheduleInput);
    }
  };

  const handleToggleSchedule = async (scheduleId: string) => {
    await toggleSchedule(scheduleId);
  };

  const handleTriggerSchedule = async (scheduleId: string) => {
    const result = await triggerSchedule(scheduleId);
    if (result?.execution_id && onNavigateToExecution) {
      const schedule = schedules.find((s) => s.id === scheduleId);
      if (schedule) {
        onNavigateToExecution(result.execution_id, schedule.workflow_id);
      }
    }
  };

  const handleDeleteSchedule = async (scheduleId: string) => {
    await deleteSchedule(scheduleId);
    setDeleteConfirm(null);
  };

  const activeSchedules = schedules.filter((s) => s.is_active);
  const inactiveSchedules = schedules.filter((s) => !s.is_active);

  // Helper to navigate to a workflow from a schedule
  const getWorkflowNavigator = useCallback((workflowId: string) => {
    if (!onNavigateToWorkflow) return undefined;
    const workflow = workflows.find(w => w.id === workflowId);
    if (!workflow?.projectId) return undefined;
    const projectId = workflow.projectId;
    return () => onNavigateToWorkflow(projectId, workflowId);
  }, [onNavigateToWorkflow, workflows]);

  return (
    <div className="space-y-6">
      {/* Header with stats */}
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between bg-gradient-to-r from-[color:var(--color-neutral-gray-900)]/80 via-[color:var(--color-neutral-gray-900)] to-[color:var(--color-accent-purple-900)]/10 border border-[color:var(--color-neutral-gray-800)]/80 rounded-2xl p-4">
        <div className="flex flex-wrap items-center gap-2">
          <div className="inline-flex items-center gap-2 px-3 py-2 rounded-lg bg-[color:var(--color-success-green-500)]/10 border border-[color:var(--color-success-green-500)]/30 text-[color:var(--color-success-green-100)]">
            <div className="w-2 h-2 rounded-full bg-[color:var(--color-success-green-400)] animate-pulse" />
            {activeSchedules.length} active
          </div>
          <div className="inline-flex items-center gap-2 px-3 py-2 rounded-lg bg-[color:var(--color-neutral-gray-700)]/50 text-[color:var(--color-neutral-gray-100)] border border-[color:var(--color-neutral-gray-700)]">
            <Pause size={14} />
            {inactiveSchedules.length} paused
          </div>
          <div className="inline-flex items-center gap-2 px-3 py-2 rounded-lg bg-[color:var(--color-neutral-gray-700)]/50 text-[color:var(--color-neutral-gray-100)] border border-[color:var(--color-neutral-gray-700)]">
            <CalendarDays size={14} />
            {schedules.length} total
          </div>
        </div>
        <div className="flex items-center gap-2">
          {/* View toggle */}
          <div className="flex rounded-lg bg-[color:var(--color-neutral-gray-800)] p-0.5">
            <button
              onClick={() => setViewMode('list')}
              className={`flex items-center gap-1.5 px-3 py-1.5 text-sm font-medium rounded-md transition-colors ${
                viewMode === 'list'
                  ? 'bg-[color:var(--color-neutral-gray-700)] text-[color:var(--color-neutral-gray-100)] shadow-sm'
                  : 'text-[color:var(--color-neutral-gray-400)] hover:text-[color:var(--color-neutral-gray-200)]'
              }`}
            >
              <List size={14} />
              List
            </button>
            <button
              onClick={() => setViewMode('calendar')}
              className={`flex items-center gap-1.5 px-3 py-1.5 text-sm font-medium rounded-md transition-colors ${
                viewMode === 'calendar'
                  ? 'bg-[color:var(--color-neutral-gray-700)] text-[color:var(--color-neutral-gray-100)] shadow-sm'
                  : 'text-[color:var(--color-neutral-gray-400)] hover:text-[color:var(--color-neutral-gray-200)]'
              }`}
            >
              <CalendarDays size={14} />
              Calendar
            </button>
          </div>

          <button
            onClick={handleRefresh}
            disabled={isRefreshing || isLoading}
            className="flex items-center gap-2 px-3 py-1.5 text-sm text-subtle hover:text-surface hover:bg-[color:var(--color-neutral-gray-700)] rounded-lg transition-colors disabled:opacity-50"
          >
            <RefreshCw size={14} className={isRefreshing ? 'animate-spin' : ''} />
            Refresh
          </button>
          <button
            onClick={() => handleCreateSchedule()}
            className="hero-button-primary flex items-center gap-2"
          >
            <Plus size={16} />
            New Schedule
          </button>
        </div>
      </div>

      {/* Error display */}
      {error && (
        <div className="flex items-center justify-between p-3 bg-[color:var(--color-danger-red-500)]/10 border border-[color:var(--color-danger-red-500)]/30 rounded-lg">
          <div className="flex items-center gap-2 text-[color:var(--color-danger-red-400)] text-sm">
            <XCircle size={16} />
            {error}
          </div>
          <button
            onClick={clearError}
            className="text-[color:var(--color-danger-red-400)] hover:text-[color:var(--color-danger-red-300)] transition-colors"
          >
            <X size={16} />
          </button>
        </div>
      )}

      {/* Main content - Calendar or List view */}
      {viewMode === 'calendar' ? (
        <CalendarView
          onCreateSchedule={handleCalendarCreateSchedule}
          onEditSchedule={handleCalendarEditSchedule}
        />
      ) : isLoading && schedules.length === 0 ? (
        <div className="flex items-center justify-center py-12">
          <Loader2 size={24} className="animate-spin text-[color:var(--color-neutral-gray-500)]" />
        </div>
      ) : schedules.length === 0 ? (
        // Empty state
        <TabEmptyState
          icon={<CalendarClock size={22} />}
          title="Automate on autopilot"
          subtitle="Schedule workflows to run automatically at specific times or intervals."
          preview={<SchedulesEmptyPreview />}
          variant="polished"
          primaryCta={{
            label: 'Create your first schedule',
            onClick: () => handleCreateSchedule(),
          }}
          secondaryCta={
            onNavigateToHome
              ? { label: 'Browse workflows', onClick: onNavigateToHome }
              : undefined
          }
          progressPath={[
            { label: 'Create workflow', completed: true },
            { label: 'Add schedule', active: true },
            { label: 'Run automatically' },
          ]}
          features={[
            {
              title: 'Cron scheduling',
              description: 'Use flexible cron expressions or simple presets.',
              icon: <Clock size={16} />,
            },
            {
              title: 'Timezone support',
              description: 'Schedule in any timezone, run reliably.',
              icon: <Globe2 size={16} />,
            },
            {
              title: 'Manual triggers',
              description: 'Run scheduled workflows anytime with one click.',
              icon: <PlayCircle size={16} />,
            },
          ]}
        />
      ) : (
        // Schedule list
        <div className="space-y-6">
          {/* Active schedules */}
          {activeSchedules.length > 0 && (
            <div className="space-y-3">
              <h3 className="text-sm font-medium text-[color:var(--color-neutral-gray-300)] flex items-center gap-2">
                <div className="w-2 h-2 bg-[color:var(--color-success-green-500)] rounded-full animate-pulse" />
                Active Schedules ({activeSchedules.length})
              </h3>
              <div className="space-y-2">
                {activeSchedules.map((schedule) => (
                  <ScheduleCard
                    key={schedule.id}
                    schedule={schedule}
                    onToggle={() => handleToggleSchedule(schedule.id)}
                    onTrigger={() => handleTriggerSchedule(schedule.id)}
                    onEdit={() => handleEditSchedule(schedule)}
                    onDelete={() => setDeleteConfirm(schedule.id)}
                    onViewWorkflow={getWorkflowNavigator(schedule.workflow_id)}
                    isLoading={isLoading}
                  />
                ))}
              </div>
            </div>
          )}

          {/* Inactive schedules */}
          {inactiveSchedules.length > 0 && (
            <div className="space-y-3">
              <h3 className="text-sm font-medium text-[color:var(--color-neutral-gray-400)]">
                Paused Schedules ({inactiveSchedules.length})
              </h3>
              <div className="space-y-2">
                {inactiveSchedules.map((schedule) => (
                  <ScheduleCard
                    key={schedule.id}
                    schedule={schedule}
                    onToggle={() => handleToggleSchedule(schedule.id)}
                    onTrigger={() => handleTriggerSchedule(schedule.id)}
                    onEdit={() => handleEditSchedule(schedule)}
                    onDelete={() => setDeleteConfirm(schedule.id)}
                    onViewWorkflow={getWorkflowNavigator(schedule.workflow_id)}
                    isLoading={isLoading}
                  />
                ))}
              </div>
            </div>
          )}
        </div>
      )}

      {/* Schedule modal */}
      <ScheduleModal
        isOpen={isModalOpen}
        onClose={handleCloseModal}
        onSave={handleSaveSchedule}
        schedule={editingSchedule}
        defaultDate={defaultDate ?? undefined}
        workflowId={selectedWorkflowId ?? undefined}
        workflowName={selectedWorkflowId ? workflows.find(w => w.id === selectedWorkflowId)?.name : undefined}
        workflows={workflows.map(w => ({ id: w.id, name: w.name }))}
      />

      <AlertDialog
        open={Boolean(deleteConfirm)}
        title="Delete schedule?"
        description="This will permanently delete this schedule. The workflow itself will not be affected."
        destructive
        onCancel={() => setDeleteConfirm(null)}
        onConfirm={() => deleteConfirm && handleDeleteSchedule(deleteConfirm)}
        confirmLabel="Delete"
        testId="schedule-delete-confirmation"
      />
    </div>
  );
};

export default SchedulesTab;
