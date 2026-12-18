import { renderHook, screen } from '@testing-library/react';
import { renderWithProviders as render } from "../../test-utils/renderWithProviders";
import { describe, expect, it } from 'vitest';
import { useTimeRange } from './TimeRangeContext';

function Probe() {
  const { range } = useTimeRange();
  return <output>{range.label}</output>;
}

describe('TimeRangeProvider', () => {
  it('requires its provider instead of silently returning inert defaults', () => {
    expect(() => renderHook(useTimeRange)).toThrow('useTimeRange must be used within TimeRangeProvider');
  });

  it('supplies the selected shared range to consumers', () => {
    render(<Probe />);
    expect(screen.getByText('1 hour')).toBeInTheDocument();
  });
});
