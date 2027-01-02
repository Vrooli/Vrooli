import { create } from '@bufbuild/protobuf';
import axe from 'axe-core';
import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { CapacityFindingSchema } from '@vrooli/proto-types/system-monitor/v1/capacity/capacity_pb';
import type { CapacityFinding } from '../types';
import { FindingsPanel } from './FindingsPanel';

const ReadyFindings = ({ findings }: { findings: CapacityFinding[] }) => (
  <FindingsPanel available findings={findings} hasPreviousRead={false} onRetry={() => undefined} />
);

// provider-free-exception: read-only findings receive all data through props.
describe('FindingsPanel identity', () => {
  it('keeps a failed first reconciliation explicitly unknown and retryable', () => {
    const retry = vi.fn();
    render(<FindingsPanel findings={[]} available error="probe timeout" hasPreviousRead={false} onRetry={retry} />);

    expect(screen.getByText('Reconciliation unavailable')).toBeTruthy();
    expect(screen.getByText(/No successful read; consumer status is unknown/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    expect(retry).toHaveBeenCalledOnce();
    expect(screen.queryByText('No GPU consumers above the tracking threshold.')).toBeNull();
  });

  it('marks an empty previous result stale after refresh failure', () => {
    render(<FindingsPanel findings={[]} available error="probe timeout" hasPreviousRead onRetry={vi.fn()} />);

    expect(screen.getByText('Showing previous read')).toBeTruthy();
    expect(screen.getByText('No findings in the previous read.')).toBeTruthy();
    expect(screen.queryByText('No GPU consumers above the tracking threshold.')).toBeNull();
  });

  it('keeps same-owner aggregate rows distinct across GPUs through reordered updates', () => {
    const errors = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const gpu0 = create(CapacityFindingSchema, {
      ownerId: 'music-worker', ownerKind: 'resource', resourceKind: 'vram',
      class: 'over_claim', gpuIndex: 0, pid: 0, claimId: 'claim-0',
      message: 'GPU zero aggregate', severity: 'warn',
    });
    const gpu1 = create(CapacityFindingSchema, {
      ...gpu0, gpuIndex: 1, claimId: 'claim-1', message: 'GPU one aggregate',
    });
    const view = render(<ReadyFindings findings={[gpu0, gpu1]} />);
    const zeroRow = screen.getByText('GPU zero aggregate').closest('li');
    const oneRow = screen.getByText('GPU one aggregate').closest('li');

    view.rerender(<ReadyFindings findings={[gpu1, gpu0]} />);

    expect(screen.getAllByRole('listitem')).toHaveLength(2);
    expect(screen.getByText('GPU zero aggregate').closest('li')).toBe(zeroRow);
    expect(screen.getByText('GPU one aggregate').closest('li')).toBe(oneRow);
    expect(errors.mock.calls.filter((args) => args.some((arg) => String(arg).includes('same key')))).toEqual([]);
  });

  it('identifies same-owner aggregates by their represented processes', () => {
    const errors = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const first = create(CapacityFindingSchema, {
      ownerId: 'worker', ownerKind: 'resource', resourceKind: 'vram',
      class: 'unclaimed', gpuIndex: 0, pids: [231, 587], processName: 'worker', message: 'Workers A and B',
    });
    const second = create(CapacityFindingSchema, {
      ...first, pids: [612, 613], message: 'Workers C and D',
    });
    const view = render(<ReadyFindings findings={[first, second]} />);
    const firstRow = screen.getByText('Workers A and B').closest('li');
    const secondRow = screen.getByText('Workers C and D').closest('li');

    view.rerender(<ReadyFindings findings={[
      { ...second, pids: [613, 612] }, { ...first, pids: [587, 231] },
    ]} />);

    expect(screen.getByText('Workers A and B').closest('li')).toBe(firstRow);
    expect(screen.getByText('Workers C and D').closest('li')).toBe(secondRow);
    expect(errors.mock.calls.filter((args) => args.some((arg) => String(arg).includes('same key')))).toEqual([]);
  });

  it('uses accessible released badges for finding severity and classification', async () => {
    const warning = create(CapacityFindingSchema, {
      ownerId: 'worker', ownerKind: 'resource', resourceKind: 'vram',
      class: 'over_claim', severity: 'warn', message: 'Over the declared claim',
    });
    const neutral = create(CapacityFindingSchema, {
      ...warning, class: 'claimed', severity: 'info', message: 'Claim accounted for',
    });

    const { container } = render(<ReadyFindings findings={[warning, neutral]} />);

    const warningBadge = screen.getByText('Over reserved').closest('[data-rcl-status-badge]');
    const neutralBadge = screen.getByText('Reserved').closest('[data-rcl-status-badge]');
    expect(warningBadge).toHaveAttribute('data-tone', 'warning');
    expect(neutralBadge).toHaveAttribute('data-tone', 'neutral');
    expect(screen.getByRole('list').querySelectorAll('li')).toHaveLength(2);
    expect((await axe.run(container)).violations).toEqual([]);
  });

  it('keeps independent claims on one GPU distinct when values and order change', () => {
    const errors = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const first = create(CapacityFindingSchema, {
      ownerId: 'worker', ownerKind: 'resource', resourceKind: 'vram',
      class: 'claimed', gpuIndex: 0, pid: 0, claimId: 'first', message: 'First claim',
    });
    const second = create(CapacityFindingSchema, { ...first, claimId: 'second', message: 'Second claim' });
    const view = render(<ReadyFindings findings={[first, second]} />);
    const firstRow = screen.getByText('First claim').closest('li');
    const secondRow = screen.getByText('Second claim').closest('li');

    view.rerender(<ReadyFindings findings={[
      { ...second, observedBytes: 900n, message: 'Second updated' },
      { ...first, class: 'over_claim', pids: [231, 587], observedBytes: 500n, message: 'First updated' },
    ]} />);

    expect(screen.getByText('First updated').closest('li')).toBe(firstRow);
    expect(screen.getByText('Second updated').closest('li')).toBe(secondRow);
    expect(errors.mock.calls.filter((args) => args.some((arg) => String(arg).includes('same key')))).toEqual([]);
  });
  it('keeps one unclaimed process on two GPUs distinct', () => {
    const errors = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const gpu0 = create(CapacityFindingSchema, {
      ownerId: 'unknown', resourceKind: 'vram', class: 'unclaimed', gpuIndex: 0,
      pid: 231, message: 'Process on GPU zero',
    });
    const gpu1 = create(CapacityFindingSchema, { ...gpu0, gpuIndex: 1, message: 'Process on GPU one' });
    const view = render(<ReadyFindings findings={[gpu0, gpu1]} />);
    const zeroRow = screen.getByText('Process on GPU zero').closest('li');
    const oneRow = screen.getByText('Process on GPU one').closest('li');

    view.rerender(<ReadyFindings findings={[gpu1, gpu0]} />);

    expect(screen.getByText('Process on GPU zero').closest('li')).toBe(zeroRow);
    expect(screen.getByText('Process on GPU one').closest('li')).toBe(oneRow);
    expect(errors.mock.calls.filter((args) => args.some((arg) => String(arg).includes('same key')))).toEqual([]);
  });

  it('keeps unclaimed process rows distinct across reordered attribution updates', () => {
    const errors = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const first = create(CapacityFindingSchema, {
      ownerId: 'unknown', resourceKind: 'vram', class: 'unclaimed', gpuIndex: 0,
      pid: 231, message: 'First process',
    });
    const second = create(CapacityFindingSchema, { ...first, pid: 587, message: 'Second process' });
    const view = render(<ReadyFindings findings={[first, second]} />);
    const firstRow = screen.getByText('First process').closest('li');
    const secondRow = screen.getByText('Second process').closest('li');

    view.rerender(<ReadyFindings findings={[
      second, { ...first, ownerId: 'newly-attributed', message: 'First updated' },
    ]} />);

    expect(screen.getByText('First updated').closest('li')).toBe(firstRow);
    expect(screen.getByText('Second process').closest('li')).toBe(secondRow);
    expect(errors.mock.calls.filter((args) => args.some((arg) => String(arg).includes('same key')))).toEqual([]);
  });
});
