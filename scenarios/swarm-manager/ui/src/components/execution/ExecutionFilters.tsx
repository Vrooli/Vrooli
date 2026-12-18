import { Input } from "@vrooli/react-component-library/Input/1";
import { Select } from "@vrooli/react-component-library/Select/2";
import {
  EXECUTION_MODES,
  EXECUTION_STATUSES,
  formatExecutionMode,
  formatExecutionStatus,
  type ExecutionMode,
  type ExecutionStatus,
} from "../../types";

export interface ExecutionFilterValues {
  statusFilter: ExecutionStatus | "";
  modeFilter: ExecutionMode | "";
  operationFilter: "generator" | "improver" | "";
  startedByFilter: string;
  backlogFilter: string;
  fromFilter: string;
  toFilter: string;
}

export interface ExecutionFiltersProps extends ExecutionFilterValues {
  activeFilterCount: number;
  onStatusFilterChange: (value: ExecutionStatus | "") => void;
  onModeFilterChange: (value: ExecutionMode | "") => void;
  onOperationFilterChange: (value: "generator" | "improver" | "") => void;
  onStartedByFilterChange: (value: string) => void;
  onBacklogFilterChange: (value: string) => void;
  onFromFilterChange: (value: string) => void;
  onToFilterChange: (value: string) => void;
  onClearAll: () => void;
}

export function ExecutionFilters({
  statusFilter,
  modeFilter,
  operationFilter,
  startedByFilter,
  backlogFilter,
  fromFilter,
  toFilter,
  activeFilterCount,
  onStatusFilterChange,
  onModeFilterChange,
  onOperationFilterChange,
  onStartedByFilterChange,
  onBacklogFilterChange,
  onFromFilterChange,
  onToFilterChange,
  onClearAll,
}: ExecutionFiltersProps) {
  return (
    <div className="absolute left-0 top-full z-10 mt-2 w-80 space-y-3 rounded-lg border border-white/10 bg-app-surface-muted p-3 shadow-xl">
      <div className="mb-2 flex items-center justify-between">
        <span className="text-sm font-medium text-slate-200">Filters</span>
        {activeFilterCount > 0 ? (
          <button onClick={onClearAll} className="text-xs text-app-muted-foreground hover:text-slate-200">
            Clear all
          </button>
        ) : null}
      </div>

      <div className="grid grid-cols-2 gap-2">
        <div className="space-y-1">
          <label htmlFor="execution-status-filter" className="text-xs text-app-muted-foreground">Status</label>
          <Select
            id="execution-status-filter"
            options={[
              { value: "", label: "All statuses" },
              ...EXECUTION_STATUSES.map((value) => ({ value, label: formatExecutionStatus(value) })),
            ]}
            value={statusFilter}
            onChange={(event) => onStatusFilterChange(event.target.value as ExecutionStatus | "")}
            variant="toolbar"
          />
        </div>

        <div className="space-y-1">
          <label htmlFor="execution-mode-filter" className="text-xs text-app-muted-foreground">Mode</label>
          <Select
            id="execution-mode-filter"
            options={[
              { value: "", label: "All modes" },
              ...EXECUTION_MODES.map((value) => ({ value, label: formatExecutionMode(value) })),
            ]}
            value={modeFilter}
            onChange={(event) => onModeFilterChange(event.target.value as ExecutionMode | "")}
            variant="toolbar"
          />
        </div>
      </div>

      <div className="space-y-1">
        <label htmlFor="execution-operation-filter" className="text-xs text-app-muted-foreground">Operation</label>
        <Select
          id="execution-operation-filter"
          options={[
            { value: "", label: "All operations" },
            { value: "generator", label: "Generator" },
            { value: "improver", label: "Improver" },
          ]}
          value={operationFilter}
          onChange={(event) => onOperationFilterChange(event.target.value as "generator" | "improver" | "")}
          variant="toolbar"
        />
      </div>

      <div className="space-y-1">
        <label htmlFor="execution-started-by-filter" className="text-xs text-app-muted-foreground">Started by</label>
        <Input
          id="execution-started-by-filter"

          placeholder="team source"
          value={startedByFilter}
          onChange={(event) => onStartedByFilterChange(event.target.value)}
        />
      </div>

      <div className="space-y-1">
        <label htmlFor="execution-backlog-filter" className="text-xs text-app-muted-foreground">Scenario/backlog</label>
        <Input
          id="execution-backlog-filter"

          placeholder="kind/name"
          value={backlogFilter}
          onChange={(event) => onBacklogFilterChange(event.target.value)}
        />
      </div>

      <div className="grid grid-cols-2 gap-2">
        <div className="space-y-1">
          <label htmlFor="execution-created-from" className="text-xs text-app-muted-foreground">Created from</label>
          <Input
            id="execution-created-from"
            type="datetime-local"

            value={fromFilter}
            onChange={(event) => onFromFilterChange(event.target.value)}
          />
        </div>
        <div className="space-y-1">
          <label htmlFor="execution-created-to" className="text-xs text-app-muted-foreground">Created to</label>
          <Input
            id="execution-created-to"
            type="datetime-local"

            value={toFilter}
            onChange={(event) => onToFilterChange(event.target.value)}
          />
        </div>
      </div>
    </div>
  );
}
