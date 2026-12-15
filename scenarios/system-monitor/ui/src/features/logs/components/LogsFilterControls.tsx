import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { useEffect, useState } from 'react';
import { Select } from '@vrooli/react-component-library/Select/2';
import { Input } from '@vrooli/react-component-library/Input/1';
import type { BootRecord, LogQueryFilters } from '../types';
import { BootPicker } from './BootPicker';
import { TimeRangePicker } from './TimeRangePicker';
import { parseGrep } from '../utils/parseGrep';

import { ActionButton } from '../../../shared/components/ActionButton';
interface LogsFilterControlsProps {
  filters: LogQueryFilters;
  units: string[];
  boots: BootRecord[];
  onChange: (patch: Partial<LogQueryFilters>) => void;
  onReset: () => void;
}

const PRIORITY_OPTIONS = [
  { value: '', label: 'Any priority' },
  { value: '0', label: '0 emerg' },
  { value: '1', label: '1 alert' },
  { value: '2', label: '2 crit' },
  { value: '3', label: '3 err' },
  { value: '4', label: '4 warn' },
  { value: '5', label: '5 notice' },
  { value: '6', label: '6 info' },
  { value: '7', label: '7 debug' },
];

export const LogsFilterControls = ({ filters, units, boots, onChange, onReset }: LogsFilterControlsProps) => {
  const [grepDraft, setGrepDraft] = useState(filters.grep);
  const [grepError, setGrepError] = useState<string | undefined>(undefined);

  useEffect(() => {
    setGrepDraft(filters.grep);
  }, [filters.grep]);

  const commitGrep = () => {
    const parsed = parseGrep(grepDraft);
    setGrepError(parsed.error);
    if (!parsed.error && parsed.pattern !== filters.grep) onChange({ grep: parsed.pattern });
  };

  const onUnitChange = (e: React.ChangeEvent<HTMLSelectElement>) => {
    const value = e.target.value;
    onChange({ units: value ? [value] : [] });
  };

  return (
    <SurfaceCard
      className="filter-bar logs-filter-bar"
    >
      <label className="logs-unit-filter text-xs text-muted">
        Unit
        <Select
          aria-label="Unit"
          data-testid="logs-unit-filter"
          variant="compact"
          value={filters.units[0] ?? ''}
          onChange={onUnitChange}
          placeholder="All units"
          options={units.map((unit) => ({ value: unit, label: unit }))}
        />
      </label>

      <label className="logs-compact-filter text-xs text-muted">
        Priority
        <Select
          aria-label="Priority"
          data-testid="logs-priority-filter"
          variant="compact"
          value={filters.priority}
          onValueChange={(priority) => { onChange({ priority }); }}
          options={PRIORITY_OPTIONS}
        />
      </label>

      <BootPicker boots={boots} value={filters.boot} onChange={(boot) => { onChange({ boot }); }} />

      <label
        className="logs-grep-filter text-xs text-muted"
      >
        Grep (regex)
        <Input
          data-testid="logs-grep-input"
          type="text"
          value={grepDraft}
          placeholder="oom_killer"
          onChange={(e) => { setGrepDraft(e.target.value); }}
          onBlur={commitGrep}
          onKeyDown={(e) => {
            if (e.key === 'Enter') commitGrep();
          }}
        />
        {grepError && (
          <span className="text-xs logs-filter-error">
            {grepError}
          </span>
        )}
      </label>

      <label className="logs-kernel-filter text-xs text-muted flex-row-center gap-sm">
        <input
          type="checkbox"
          checked={filters.kernel}
          onChange={(e) => { onChange({ kernel: e.target.checked }); }}
        />
        Kernel only
      </label>

      <label className="text-xs text-muted">
        Limit
        <Input data-testid="logs-limit-input" type="number" min={1} max={500} value={filters.limit} onChange={(e) => { onChange({ limit: Number(e.target.value) }); }} />
      </label>

      <TimeRangePicker
        since={filters.since}
        until={filters.until}
        onChange={(patch) => { onChange(patch); }}
      />

      <ActionButton type="button" onClick={onReset} variant="secondary">
        Reset
      </ActionButton>
    </SurfaceCard>
  );
};
