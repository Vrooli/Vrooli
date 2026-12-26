import { hm } from "../../model/time";

/** Quarter hours across the day, plus the saved minute when it is off the grid. */
const QUARTERS = Array.from({ length: 96 }, (_, i) => i * 15);

/**
 * A time of day as a `.field` select in 24-hour "17:00" form, as the design
 * writes times everywhere (native time inputs follow the OS 12/24-hour setting).
 */
export function TimeSelect({ value, label, disabled, onChange }: { value: number | undefined; label: string; disabled?: boolean; onChange: (minute: number) => void }) {
  const options = value === undefined || QUARTERS.includes(value) ? QUARTERS : [...QUARTERS, value].sort((a, b) => a - b);
  return (
    <select className="field" aria-label={label} disabled={disabled || value === undefined} value={value ?? ""} onChange={(e) => onChange(Number(e.target.value))}>
      {value === undefined ? <option value="">—</option> : null}
      {options.map((m) => <option key={m} value={m}>{hm(m)}</option>)}
    </select>
  );
}
