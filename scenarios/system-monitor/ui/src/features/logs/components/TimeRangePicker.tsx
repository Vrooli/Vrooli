import { Input } from '@vrooli/react-component-library/Input/1';

interface TimeRangePickerProps {
  since: string;
  until: string;
  onChange: (patch: { since?: string; until?: string }) => void;
}

/**
 * Free-text since/until inputs. journalctl accepts both ISO timestamps
 * and human shortcuts (e.g. "10m ago", "yesterday"), so we don't force
 * a date picker — the input passes straight through.
 */
export const TimeRangePicker = ({ since, until, onChange }: TimeRangePickerProps) => (
  <div className="logs-time-filter flex-row-center gap-sm">
    <label className="text-xs text-muted flex-col">
      Since
      <Input
        data-testid="logs-since-input"
        type="text"
        value={since}
        placeholder="10m ago"
        onChange={(e) => { onChange({ since: e.target.value }); }}
        className="logs-time-filter__input"
      />
    </label>
    <label className="text-xs text-muted flex-col">
      Until
      <Input
        data-testid="logs-until-input"
        type="text"
        value={until}
        placeholder="now"
        onChange={(e) => { onChange({ until: e.target.value }); }}
        className="logs-time-filter__input"
      />
    </label>
  </div>
);
