import type { ReactNode } from 'react';
import { useTheme } from '../../../shared/theme/ThemeProvider';
import { useTimeRange } from '../../../shared/time/TimeRangeContext';
import { SignalDial } from '../../monitoring/components/SignalDial';

interface Props {
  value?: number | null;
  label: string;
  count?: boolean;
  children: ReactNode;
}

export function DetailInstrument({ value, label, count, children }: Props) {
  const { motionEnabled } = useTheme();
  const { paused } = useTimeRange();
  const known = typeof value === 'number' && Number.isFinite(value) && value >= 0 && (count || value <= 100);
  const percent = known && !count ? value : undefined;
  return <div className="detail-instrument">
    <SignalDial animated={motionEnabled && !paused} percent={percent}>
      <span>{label}</span>
      <strong>{known ? count ? value.toLocaleString() : Number(value.toFixed(1)) : '—'}{percent !== undefined && <em>%</em>}</strong>
      <small>{!known ? 'No reading' : paused ? 'Last reading' : count ? 'Connections' : 'Usage'}</small>
    </SignalDial>
    <div className="detail-instrument__plot">{children}</div>
  </div>;
}
