import { describe, expect, it } from 'vitest';
import { screen, within } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import axe from 'axe-core';
import { create } from '@bufbuild/protobuf';
import { GpuCapacitySchema } from '@vrooli/proto-types/system-monitor/v1/capacity/capacity_pb';
import { PoolNowList } from './PoolNowList';
import { GiB, poolUsage } from '../../../test-utils/factories/capacity';
import { expectNoMissingValueText } from '../../../test-utils/renderedText';

const gpu = create(GpuCapacitySchema, { index: 0, name: 'NVIDIA RTX 4090', totalBytes: 24n * GiB, usedBytes: 13n * GiB });

describe('PoolNowList', () => {
  it('distinguishes direct use, overlapping reservations and broker occupancy', () => {
    render(<PoolNowList gpus={[]} pools={[
      poolUsage({ pool: 'ram', resourceKind: 'ram', total: 32n * GiB,
        now: { measured: 12n * GiB, used: 16n * GiB, firm: 15n * GiB, held: 10n * GiB, free: 16n * GiB } }),
    ]} />);
    for (const [label, value] of Object.entries({
      Measured: '12.0 GiB', Reserved: '10.0 GiB', 'Accounted for': '16.0 GiB', Free: '16.0 GiB',
    })) {
      expect(screen.getByText(label, { selector: 'dt' }).nextElementSibling).toHaveTextContent(value);
    }
  });

  it('preserves an explicitly measured empty GPU', () => {
    render(<PoolNowList gpus={[gpu]} pools={[
      poolUsage({ pool: 'vram:index-0', resourceKind: 'vram', gpuIndex: 0, total: 24n * GiB,
        now: { measured: 0n, used: 0n, firm: 0n, held: 0n, free: 24n * GiB } }),
    ]} />);
    expect(screen.getByText('Measured').nextElementSibling).toHaveTextContent('0 B');
    expect(screen.getByText('Free', { selector: 'dt' }).nextElementSibling).toHaveTextContent('24.0 GiB');
  });

  it('splits each pool into firm use, use that gives way, and free, with real amounts', async () => {
    const { container } = render(<PoolNowList
      gpus={[gpu]}
      pools={[
        poolUsage({ pool: 'vram:index-0', resourceKind: 'vram', gpuIndex: 0, total: 24n * GiB, now: { used: 14n * GiB, firm: 10n * GiB, held: 8n * GiB, free: 10n * GiB } }),
        poolUsage({ pool: 'cpu', resourceKind: 'cpu', total: 16_000n, now: { used: 4_000n, firm: 3_000n, held: 2_000n, free: 12_000n } }),
      ]}
    />);

    const gpuRow = screen.getByRole('heading', { name: 'GPU 0 memory' }).closest('li');
    if (!gpuRow) throw new Error('GPU row missing');
    expect(within(gpuRow).getByText('NVIDIA RTX 4090')).toBeInTheDocument();
    expect(within(gpuRow).getByText('58% accounted for')).toBeInTheDocument();
    expect(within(gpuRow).getByRole('img')).toHaveAccessibleName(
      'GPU 0 memory: 10.0 GiB cannot yield, 4.00 GiB can yield, 10.0 GiB free, of 24.0 GiB.',
    );
    expect(within(gpuRow).getByText('Unavailable')).toBeInTheDocument();
    expect(within(gpuRow).getByText('8.00 GiB')).toBeInTheDocument();

    const cpuRow = screen.getByRole('heading', { name: 'CPU' }).closest('li');
    if (!cpuRow) throw new Error('CPU row missing');
    expect(within(cpuRow).getByText('25% accounted for')).toBeInTheDocument();
    expect(within(cpuRow).getByText('12 cores')).toBeInTheDocument();
    expect(within(cpuRow).getByText('1.0 cores')).toBeInTheDocument();
    expect(gpuRow.querySelector('[data-rcl-description-list]')).toBeInTheDocument();
    expect(within(gpuRow).getByText('Cannot yield').tagName).toBe('DT');
    expect((await axe.run(container)).violations).toEqual([]);
    expectNoMissingValueText(container);
  });

  it('keeps an over-full pool inside the bar and still reads the numbers out', () => {
    const { container } = render(<PoolNowList gpus={[]} pools={[
      poolUsage({ pool: 'ram', resourceKind: 'ram', total: 64n * GiB, now: { used: 70n * GiB, firm: 66n * GiB, held: 4n * GiB, free: 0n } }),
    ]} />);
    const bar = screen.getByRole('img');
    const [firm, yields] = Array.from(bar.children);
    expect(firm).toHaveStyle({ width: '100%' });
    expect(yields).toHaveStyle({ width: '0%' });
    expect(screen.getByText('100% accounted for')).toBeInTheDocument();
    expect(screen.getByText('0 B')).toBeInTheDocument();
    expectNoMissingValueText(container);
  });

  it('says a pool could not be read instead of drawing an empty bar', () => {
    const { container } = render(<PoolNowList gpus={[gpu]} pools={[
      poolUsage({ pool: 'vram:index-0', resourceKind: 'vram', gpuIndex: 0, total: 24n * GiB }),
      poolUsage({ pool: 'ram', resourceKind: 'ram', total: 0n }),
    ]} />);
    expect(screen.queryByRole('img')).not.toBeInTheDocument();
    expect(screen.getByText(/Current usage and available capacity are unknown/)).toBeInTheDocument();
    expect(screen.getByText(/Measured on device/)).toHaveTextContent('13.0 GiB. Available capacity is unknown.');
    expectNoMissingValueText(container);
  });

  it('does not interpret a default inventory zero as a measured empty GPU', () => {
    const { container } = render(<PoolNowList gpus={[create(GpuCapacitySchema, { index: 1, name: '', totalBytes: 8n * GiB })]} pools={[]} />);
    expect(screen.getByRole('heading', { name: 'GPU 1 memory' })).toBeInTheDocument();
    expect(screen.getByText('unknown device')).toBeInTheDocument();
    expect(screen.getByText(/GPU memory usage is unavailable/)).toBeInTheDocument();
    expect(container).not.toHaveTextContent('0 B');
    expectNoMissingValueText(container);
  });
});
