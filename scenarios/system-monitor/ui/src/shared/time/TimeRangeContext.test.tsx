import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { TimeRangeProvider, useTimeRange } from './TimeRangeContext';

function Probe() {
  const { range } = useTimeRange();
  return <output>{range.label}</output>;
}

describe('TimeRangeProvider', () => {
  it('requires its provider instead of silently returning inert defaults', () => {
    expect(() => render(<Probe />)).toThrow('useTimeRange must be used within TimeRangeProvider');
  });

  it('supplies the selected shared range to consumers', () => {
    render(<TimeRangeProvider><Probe /></TimeRangeProvider>);
    expect(screen.getByText('1 hour')).toBeInTheDocument();
  });
});
