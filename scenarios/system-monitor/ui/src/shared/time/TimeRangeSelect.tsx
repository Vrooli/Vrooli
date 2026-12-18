import { Select } from '@vrooli/react-component-library/Select/2';
import { isTimeRangeKey, TIME_RANGE_OPTIONS, useTimeRange } from './TimeRangeContext';

export function TimeRangeSelect({ short = false }: { short?: boolean }) {
  const { range, setRange } = useTimeRange();
  return (
    <Select
      aria-label={short ? "History time range" : "Shared time range"}
      className={short ? "history-range-select" : "header-range-select"}
      variant="toolbar"
      value={range.key}
      onValueChange={key => { if (isTimeRangeKey(key)) setRange(key); }}
      options={TIME_RANGE_OPTIONS.map(option => ({ value: option.key, label: short ? option.key : option.label }))}
    />
  );
}
