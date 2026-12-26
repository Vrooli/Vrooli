import { create } from '@bufbuild/protobuf';
import { screen, fireEvent } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { it, expect } from 'vitest';
import { DetailedMetricsSchema } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_pb';
import { ProcessSnapshot } from './ProcessSnapshot';

it('ranks measured processes and keeps missing CPU evidence distinct from zero', () => {
  const data = create(DetailedMetricsSchema, {
    memoryDetails: { topProcesses: [
      { pid: 1, name: 'worker', memoryMb: 9 },
      { pid: 2, name: 'compiler', memoryMb: 42, cpuPercent: 99 },
      { pid: 3, name: 'invalid', memoryMb: -1 },
    ] },
    cpuDetails: { topProcesses: [{ pid: 4, name: 'unmeasured', cpuPercent: 77 }] },
  });
  render(<ProcessSnapshot data={data} frozen />);
  expect(screen.getAllByRole('row')[1]).toHaveTextContent('compiler');
  expect(screen.getByText(/Frozen/)).toBeVisible();
  expect(screen.queryByText('invalid')).toBeNull();
  expect(screen.queryByText(/99%/)).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: 'Rank by CPU' }));
  expect(screen.getByText(/No measured CPU/i)).toBeVisible();
  expect(screen.queryByText('unmeasured')).toBeNull();
});
