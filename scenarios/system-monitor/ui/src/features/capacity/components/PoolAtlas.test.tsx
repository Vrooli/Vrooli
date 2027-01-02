import { describe, expect, it } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { create } from '@bufbuild/protobuf';
import { GpuCapacitySchema } from '@vrooli/proto-types/system-monitor/v1/capacity/capacity_pb';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { PoolAtlas } from './PoolAtlas';
import { GiB, emptyWeek, poolUsage, weekFrom, withHours } from '../../../test-utils/factories/capacity';
import { expectNoA11yViolations } from '../../../test-utils/a11y';
import { expectNoMissingValueText } from '../../../test-utils/renderedText';
import type { GpuCapacity, PoolUsage } from '../types';

const defaults = { pools: [] as PoolUsage[], gpus: [] as GpuCapacity[], sensingAvailable: true, overviewLoaded: true, warnings: [] as string[] };
const now = (used: bigint, total: bigint, held = 0n) => ({ measured: used, used, held, firm: used, free: total > used ? total - used : 0n });

const memory = (used = 26n * GiB) => poolUsage({ pool: 'ram', resourceKind: 'ram', total: 64n * GiB, now: now(used, 64n * GiB) });
const processor = (pool = 'cpu', total = 24_000n, used = 9_000n) => poolUsage({ pool, resourceKind: 'cpu', total, now: now(used, total) });
const graphics = (index: number, total: bigint, used: bigint) => poolUsage({
  pool: `vram:index-${String(index)}`, resourceKind: 'vram', gpuIndex: index, total, now: now(used, total),
  week: weekFrom(withHours(emptyWeek(), [[1, 9, 40]])),
});
const card = (index: number, name: string, total = 24n * GiB, used = 10n * GiB) => create(GpuCapacitySchema, { index, name, totalBytes: total, usedBytes: used });

const tile = (name: string) => {
  const found = screen.getByRole('button', { name }).closest('li');
  if (!found) throw new Error(`no tile called ${name}`);
  return within(found);
};

describe('What is free on one computer', () => {
  it('says how much of each part is free, in the part’s own unit', () => {
    const { container } = render(<PoolAtlas {...defaults} gpus={[card(0, 'RTX 4080', 16n * GiB, 12n * GiB)]} pools={[processor(), memory(), graphics(0, 16n * GiB, 12n * GiB)]} />);

    expect(tile('Processor').getByText('15')).toBeInTheDocument();
    expect(tile('Processor').getByText('cores free of 24')).toBeInTheDocument();
    expect(tile('Memory').getByText('38')).toBeInTheDocument();
    expect(tile('Memory').getByText('GB free of 64')).toBeInTheDocument();
    expect(tile('Graphics memory').getByText('GB free of 16')).toBeInTheDocument();
    expectNoMissingValueText(container);
  });

  it('opens the full breakdown, and gives the focus back when it closes', async () => {
    const user = userEvent.setup();
    render(<PoolAtlas {...defaults} gpus={[card(0, 'RTX 4090')]} pools={[memory(), graphics(0, 24n * GiB, 14n * GiB)]} />);

    await user.click(screen.getByRole('button', { name: 'Graphics memory' }));
    const dialog = within(screen.getByRole('dialog'));
    expect(dialog.getAllByText('RTX 4090').length).toBeGreaterThan(0);
    for (const [label, value] of Object.entries({ Measured: '14.0 GiB', Free: '10.0 GiB', Total: '24.0 GiB' })) {
      expect(dialog.getByText(label, { selector: 'dt' }).nextElementSibling).toHaveTextContent(value);
    }
    await user.click(dialog.getByText('Its usual week'));
    expect(dialog.getByRole('gridcell', { name: 'Monday 9 AM, 40% in use' })).toBeInTheDocument();

    await user.click(dialog.getByRole('button', { name: 'Close pool details' }));
    expect(screen.getByRole('button', { name: 'Graphics memory' })).toHaveFocus();
  });

  it('adds several cards up in one tile and still tells them apart', async () => {
    const user = userEvent.setup();
    render(<PoolAtlas
      {...defaults}
      gpus={[card(0, 'RTX 4080', 16n * GiB), card(1, 'RTX A5000')]}
      pools={[memory(), graphics(0, 16n * GiB, 9n * GiB), graphics(1, 24n * GiB, 6n * GiB)]}
    />);
    expect(tile('Graphics memory').getByText('25')).toBeInTheDocument();
    expect(tile('Graphics memory').getByText('GB free of 40')).toBeInTheDocument();

    await user.click(tile('Graphics memory').getByRole('button', { name: /RTX A5000.*18 GB free/ }));
    expect(within(screen.getByRole('dialog')).getAllByText('RTX A5000').length).toBeGreaterThan(0);
  });

  it('shows a part without a reading as unknown, never as empty or full', () => {
    render(<PoolAtlas {...defaults} gpus={[card(0, 'RTX 3060', 12n * GiB, 4n * GiB)]} pools={[memory(), poolUsage({ pool: 'vram:index-0', resourceKind: 'vram', gpuIndex: 0, total: 12n * GiB })]} />);
    expect(tile('Graphics memory').getByText('No reading')).toBeInTheDocument();
    expect(tile('Graphics memory').queryByText('0')).not.toBeInTheDocument();
    expect(tile('Graphics memory').queryByText(/free/)).not.toBeInTheDocument();
  });

  it('counts only the cards it can read, and says how many it can’t', () => {
    render(<PoolAtlas
      {...defaults}
      gpus={[card(0, 'RTX 4080', 16n * GiB), card(1, 'RTX A5000')]}
      pools={[graphics(0, 16n * GiB, 9n * GiB), poolUsage({ pool: 'vram:index-1', resourceKind: 'vram', gpuIndex: 1, total: 24n * GiB })]}
    />);
    expect(tile('Graphics memory').getByText(/1 with no reading/)).toBeInTheDocument();
  });

  it('has no graphics tile on a computer without a card', () => {
    render(<PoolAtlas {...defaults} pools={[processor(), memory()]} />);
    expect(screen.queryByRole('button', { name: 'Graphics memory' })).not.toBeInTheDocument();
    expect(screen.queryByText('Graphics can’t be read here')).not.toBeInTheDocument();
  });

  it('says so when it can’t tell whether there is a card', () => {
    render(<PoolAtlas {...defaults} sensingAvailable={false} pools={[memory()]} warnings={['nvidia-smi was not found']} />);
    expect(screen.getByText('Graphics can’t be read here')).toBeInTheDocument();
    expect(screen.getByText('nvidia-smi was not found')).toBeInTheDocument();
  });

  it('shows nothing free, not less than nothing, on a computer that is over its limit', () => {
    render(<PoolAtlas {...defaults} pools={[memory(70n * GiB)]} />);
    expect(tile('Memory').getByText('0')).toBeInTheDocument();
    expect(tile('Memory').getByText('GB free of 64')).toBeInTheDocument();
  });

  it('is usable with a screen reader', async () => {
    const { container } = render(<main><h1>Plan</h1><PoolAtlas {...defaults} pools={[processor(), memory()]} /></main>);
    await expectNoA11yViolations(container);
  });
});
