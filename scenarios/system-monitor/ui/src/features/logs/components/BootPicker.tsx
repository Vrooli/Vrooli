import type { BootRecord } from '../types';
import { Select } from '@vrooli/react-component-library/Select/2';

interface BootPickerProps {
  boots: BootRecord[];
  value: string;
  onChange: (boot: string) => void;
}

export const BootPicker = ({ boots, value, onChange }: BootPickerProps) => (
  <label className="logs-compact-filter text-xs text-muted">
    Boot
    <Select
      aria-label="Boot"
      data-testid="logs-boot-filter"
      variant="compact"
      value={value}
      onValueChange={onChange}
      placeholder="All boots"
      options={boots.map((boot) => ({
        value: boot.bootId || String(boot.index),
        label: boot.index === 0 ? 'Current boot' : `${boot.index} · ${boot.bootId.slice(0, 8) || '—'}`,
      }))}
    />
  </label>
);
