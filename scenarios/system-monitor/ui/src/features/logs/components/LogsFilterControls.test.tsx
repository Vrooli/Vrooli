import { fireEvent, screen } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { describe, expect, it, vi } from 'vitest';
import type { BootRecord, LogQueryFilters } from '../types';
import { LogsFilterControls } from './LogsFilterControls';

vi.mock('./TimeRangePicker', () => ({ TimeRangePicker: () => <div data-testid="time-range" /> }));

const filters: LogQueryFilters = { units: [], priority: '', since: '1h ago', until: 'now', boot: '', grep: '', kernel: false, limit: 200 };
const boots: BootRecord[] = [
  { index: 0, bootId: 'boot-zero', firstEntry: '2026-01-01T00:00:00Z', lastEntry: '2026-01-01T01:00:00Z' },
  { index: 1, bootId: '', firstEntry: '2025-12-31T00:00:00Z', lastEntry: '2025-12-31T01:00:00Z' },
];

describe('LogsFilterControls', () => {
  it('commits valid filters and exposes all interactive controls', () => {
    const onChange = vi.fn();
    const onReset = vi.fn();
    render(<LogsFilterControls filters={filters} units={['systemd', 'kernel']} boots={boots} onChange={onChange} onReset={onReset} />);
    fireEvent.change(screen.getByLabelText('Unit'), { target: { value: 'systemd' } });
    fireEvent.change(screen.getByLabelText('Priority'), { target: { value: '3' } });
    fireEvent.change(screen.getByLabelText('Boot'), { target: { value: 'boot-zero' } });
    const grep = screen.getByPlaceholderText('oom_killer');
    fireEvent.change(grep, { target: { value: 'oom.*' } });
    fireEvent.keyDown(grep, { key: 'Enter' });
    fireEvent.click(screen.getByLabelText('Kernel only'));
    fireEvent.click(screen.getByRole('button', { name: 'Reset' }));
    expect(onChange).toHaveBeenCalledWith({ units: ['systemd'] });
    expect(onChange).toHaveBeenCalledWith({ grep: 'oom.*' });
    expect(onReset).toHaveBeenCalledOnce();
  });

  it('does not recommit an unchanged grep on blur after Enter', () => {
    const onChange = vi.fn();
    const props = { units: [], boots: [], onChange, onReset: vi.fn() };
    const { rerender } = render(<LogsFilterControls {...props} filters={filters} />);
    const input = screen.getByPlaceholderText('oom_killer');
    fireEvent.change(input, { target: { value: 'dbus' } });
    fireEvent.keyDown(input, { key: 'Enter' });
    rerender(<LogsFilterControls {...props} filters={{ ...filters, grep: 'dbus' }} />);
    fireEvent.blur(input);
    expect(onChange).toHaveBeenCalledOnce();
    expect(onChange).toHaveBeenCalledWith({ grep: 'dbus' });
  });

  it('shows invalid regex errors and clears a selected unit', () => {
    const onChange = vi.fn();
    render(<LogsFilterControls filters={{ ...filters, units: ['systemd'] }} units={['systemd']} boots={[]} onChange={onChange} onReset={vi.fn()} />);
    fireEvent.change(screen.getByLabelText('Unit'), { target: { value: '' } });
    const grep = screen.getByPlaceholderText('oom_killer');
    fireEvent.change(grep, { target: { value: '[' } });
    fireEvent.blur(grep);
    expect(screen.getByText(/invalid/i)).toBeInTheDocument();
    expect(onChange).toHaveBeenCalledWith({ units: [] });
  });
});
