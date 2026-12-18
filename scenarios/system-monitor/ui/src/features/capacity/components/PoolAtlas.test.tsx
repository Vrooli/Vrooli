import { describe, expect, it } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { create } from '@bufbuild/protobuf';
import axe from 'axe-core';
import { GpuCapacitySchema } from '@vrooli/proto-types/system-monitor/v1/capacity/capacity_pb';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { PoolAtlas } from './PoolAtlas';
import { GiB, emptyWeek, poolUsage, weekFrom, withHours } from '../../../test-utils/factories/capacity';
import { expectNoMissingValueText } from '../../../test-utils/renderedText';
import type { GpuCapacity, PoolUsage } from '../types';

const defaults = {
  pools: [] as PoolUsage[],
  gpus: [] as GpuCapacity[],
  sensingAvailable: true,
  overviewLoaded: true,
  usageAvailable: true,
  usageLoading: false,
  usageError: null as string | null,
  warnings: [] as string[],
};

const memoryPool = (overrides: Parameters<typeof poolUsage>[0] = {}) => poolUsage({
  pool: 'ram', resourceKind: 'ram', total: 64n * GiB,
  now: { measured: 20n * GiB, used: 20n * GiB, held: 0n, firm: 12n * GiB, free: 44n * GiB },
  ...overrides,
});

const cpuPool = (name = 'cpu', total = 16_000n, used = 4_000n) => poolUsage({
  pool: name, resourceKind: 'cpu', total,
  now: { measured: used, used, held: 0n, firm: used, free: total - used },
});

const gpuPool = (index: number, total: bigint, used: bigint) => poolUsage({
  pool: `vram:index-${String(index)}`, resourceKind: 'vram', gpuIndex: index, total,
  now: { measured: used, used, held: 0n, firm: used, free: total - used },
  week: weekFrom(withHours(emptyWeek(), [[1, 9, 40]])),
});

const gpuInventory = (index: number, name = `NVIDIA RTX ${String(index)}`, total = 24n * GiB, used = 10n * GiB) =>
  create(GpuCapacitySchema, { index, name, totalBytes: total, usedBytes: used });

describe('PoolAtlas', () => {
  it('shows adaptive family tiles and opens a pool detail drawer with the full breakdown', async () => {
    const user = userEvent.setup();
    const { container } = render(<PoolAtlas
      {...defaults}
      gpus={[gpuInventory(0, 'NVIDIA RTX 4090', 24n * GiB, 14n * GiB)]}
      pools={[
        memoryPool(),
        cpuPool(),
        gpuPool(0, 24n * GiB, 14n * GiB),
      ]}
    />);

    expect(screen.getByRole('heading', { level: 2, name: 'Machine has room' })).toBeInTheDocument();
    expect(screen.getByText('1 GPU · 64.0 GiB RAM · 16 cores')).toBeInTheDocument();
    const families = screen.getAllByRole('heading', { level: 3 }).map(heading => heading.textContent);
    expect(families).toEqual(['Memory', 'CPU', 'GPU memory']);
    expect(screen.getByText('NVIDIA RTX 4090')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: /Inspect GPU 0/ }));
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByRole('heading', { name: 'GPU 0 memory' })).toBeInTheDocument();
    for (const [label, value] of Object.entries({
      Measured: '14.0 GiB', 'Accounted for': '14.0 GiB', Reserved: '0 B', 'Cannot yield': '14.0 GiB',
      'Gives way': '0 B', Free: '10.0 GiB', Total: '24.0 GiB',
    })) {
      expect(within(dialog).getByText(label, { selector: 'dt' }).nextElementSibling).toHaveTextContent(value);
    }
    const week = within(dialog).getByText(/Week rhythm & full grid/).closest('details');
    expect(week).not.toHaveAttribute('open');
    await user.click(within(dialog).getByText(/Week rhythm & full grid/));
    expect(week).toHaveAttribute('open');
    expect(within(dialog).getByRole('table', { name: /Hourly firm use of GPU 0/ })).toBeInTheDocument();

    await user.click(within(dialog).getByRole('button', { name: 'Close pool details' }));
    expect(screen.getByRole('dialog', { hidden: true })).toHaveAttribute('data-state', 'closed');
    expect((await axe.run(container)).violations).toEqual([]);
    expectNoMissingValueText(container);
  });

  it('aggregates several GPUs and several CPU pools with per-pool rows and a family drawer', async () => {
    const user = userEvent.setup();
    const { container } = render(<PoolAtlas
      {...defaults}
      gpus={[
        gpuInventory(0, 'NVIDIA RTX 4080', 16n * GiB, 9n * GiB),
        gpuInventory(1, 'NVIDIA RTX A5000', 24n * GiB, 6n * GiB),
        gpuInventory(2, 'NVIDIA RTX 3070', 8n * GiB, 5n * GiB),
      ]}
      pools={[
        memoryPool(),
        cpuPool('cpu:numa0', 16_000n, 4_500n),
        cpuPool('cpu:numa1', 16_000n, 9_000n),
        gpuPool(0, 16n * GiB, 9n * GiB),
        gpuPool(1, 24n * GiB, 6n * GiB),
        gpuPool(2, 8n * GiB, 5n * GiB),
      ]}
    />);

    expect(screen.getByText('2 pools')).toBeInTheDocument();
    expect(screen.getByText('3 devices')).toBeInTheDocument();
    const cpuTile = screen.getByRole('heading', { name: 'CPU' }).closest('article');
    if (!cpuTile) throw new Error('CPU tile missing');
    expect(within(cpuTile).getByRole('button', { name: /CPU numa0/ })).toBeInTheDocument();
    expect(within(cpuTile).getByRole('button', { name: /CPU numa1/ })).toBeInTheDocument();
    const gpuTile = screen.getByRole('heading', { name: 'GPU memory' }).closest('article');
    if (!gpuTile) throw new Error('GPU tile missing');
    // 28 GiB free of 48 GiB is 42% accounted; the aggregate bar spans the family.
    expect(within(gpuTile).getByText('28.0 GiB')).toBeInTheDocument();
    expect(within(gpuTile).getByText('42% accounted')).toBeInTheDocument();
    expect(within(gpuTile).getByRole('button', { name: /GPU 1 · NVIDIA RTX A5000/ })).toBeInTheDocument();

    await user.click(within(gpuTile).getByRole('button', { name: /Inspect gpu memory/ }));
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByRole('heading', { name: 'GPU memory' })).toBeInTheDocument();
    expect(within(dialog).getAllByRole('heading', { level: 4 })).toHaveLength(3);
    expect(within(dialog).getByRole('heading', { name: /GPU 0 memory/ })).toBeInTheDocument();
    expect(within(dialog).getByRole('heading', { name: /GPU 1 memory/ })).toBeInTheDocument();
    expect(within(dialog).getByRole('heading', { name: /GPU 2 memory/ })).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: 'Inspect GPU 1' }));
    expect(within(dialog).getByRole('heading', { name: 'GPU 1 memory' })).toBeInTheDocument();
    expectNoMissingValueText(container);
  });

  it('omits GPU sections on a machine without GPUs and says so plainly', () => {
    render(<PoolAtlas {...defaults} pools={[memoryPool(), cpuPool()]} />);
    expect(screen.getByRole('heading', { name: 'Memory' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'CPU' })).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: 'GPU memory' })).not.toBeInTheDocument();
    expect(screen.getByText('No GPU · 64.0 GiB RAM · 16 cores')).toBeInTheDocument();
    expect(screen.getByRole('heading', { level: 2, name: 'Machine has room' })).toBeInTheDocument();
  });

  it('handles unknown GPU sensing and device-side measurements honestly', () => {
    const { container } = render(<PoolAtlas
      {...defaults}
      gpus={[gpuInventory(0, 'NVIDIA RTX 3060', 12n * GiB, 4n * GiB)]}
      pools={[memoryPool(), cpuPool(), poolUsage({
        pool: 'vram:index-0', resourceKind: 'vram', gpuIndex: 0, total: 12n * GiB,
      })]}
    />);
    expect(screen.getByRole('heading', { level: 2, name: 'GPU memory capacity is unknown' })).toBeInTheDocument();
    expect(screen.getByText('Partial reading')).toBeInTheDocument();
    const gpuTile = screen.getByRole('heading', { name: 'GPU memory' }).closest('article');
    if (!gpuTile) throw new Error('GPU tile missing');
    expect(within(gpuTile).getByText('Unknown')).toBeInTheDocument();
    expect(within(gpuTile).getByText('—')).toBeInTheDocument();
    expect(within(gpuTile).queryByRole('img')).not.toBeInTheDocument();
    expect(screen.getByText(/Measured on device/)).toHaveTextContent('4.00 GiB. Available capacity is unknown.');
    expectNoMissingValueText(container);
  });

  it('shows an unpooled GPU from inventory with no invented current reading', () => {
    render(<PoolAtlas
      {...defaults}
      gpus={[create(GpuCapacitySchema, { index: 1, name: '', totalBytes: 8n * GiB })]}
      pools={[]}
    />);
    expect(screen.getByRole('heading', { name: 'GPU memory' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Inspect GPU 1' })).toBeInTheDocument();
    expect(screen.getByText(/GPU memory usage is unavailable/)).toBeInTheDocument();
    expect(screen.queryByText('0 B')).not.toBeInTheDocument();
  });

  it('surfaces unreadable GPU contention without claiming the machine has no GPU', () => {
    const { container } = render(<PoolAtlas
      {...defaults}
      sensingAvailable={false}
      gpus={[]}
      pools={[memoryPool(), cpuPool()]}
      warnings={['nvidia-smi binary not found']}
    />);
    expect(screen.getByText('GPU contention unreadable')).toBeInTheDocument();
    expect(screen.getByText(/No GPU probe answered on this host/i)).toBeInTheDocument();
    expect(screen.getByText('nvidia-smi binary not found')).toBeInTheDocument();
    expect(screen.queryByText(/No GPUs detected/i)).not.toBeInTheDocument();
    expectNoMissingValueText(container);
  });

  it('keeps an over-full pool inside the bar and reads the numbers out', () => {
    render(<PoolAtlas {...defaults} pools={[memoryPool({
      now: { measured: 70n * GiB, used: 70n * GiB, held: 4n * GiB, firm: 66n * GiB, free: 0n },
    })]} />);
    const bar = screen.getByRole('img', { name: /Memory: 66.0 GiB cannot yield, 4.00 GiB can yield, 0 B free, of 64.0 GiB/ });
    const [firm, yields] = Array.from(bar.children);
    expect(firm).toHaveStyle({ width: '100%' });
    expect(yields).toHaveStyle({ width: '0%' });
    expect(screen.getByText('100% accounted')).toBeInTheDocument();
  });

  it('reports a failed usage read without pretending capacity is known', () => {
    render(<PoolAtlas
      {...defaults}
      gpus={[gpuInventory(0, 'NVIDIA RTX 4090', 16n * GiB, 13n * GiB)]}
      pools={[]}
      usageAvailable={false}
      usageError="usage store unavailable"
    />);
    expect(screen.getByRole('heading', { level: 2, name: 'Capacity unavailable' })).toBeInTheDocument();
    expect(screen.getByText(/Measured on device/)).toHaveTextContent('13.0 GiB. Available capacity is unknown.');
  });
});
