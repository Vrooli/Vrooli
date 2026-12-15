import { describe, expect, it } from 'vitest';
import { screen, within } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import axe from 'axe-core';
import { DeferredQueuePanel } from './DeferredQueuePanel';
import { describeNeeds, formatWhen } from '../capacityFormat';
import { GiB, deferredJob, finishedJob, queueResponse } from '../../../test-utils/factories/capacity';
import { expectNoMissingValueText } from '../../../test-utils/renderedText';

const inHours = (hours: number) => new Date(Date.now() + hours * 3_600_000).toISOString();
const term = (item: HTMLElement, name: string) => within(item).getByText(name).nextElementSibling?.textContent ?? '';

describe('DeferredQueuePanel', () => {
  it('says how work gets here when nothing waits', () => {
    const { container } = render(<DeferredQueuePanel queue={queueResponse()} />);
    expect(screen.getByText(/Nothing is waiting/)).toBeInTheDocument();
    expect(screen.getByText('vrooli capacity defer -- <command>')).toBeInTheDocument();
    expect(screen.getByText('jobs run --defer')).toBeInTheDocument();
    expect(screen.queryByText('Recently finished')).not.toBeInTheDocument();
    expectNoMissingValueText(container);
  });

  it('words a held job: what it is, what it needs, what it waits for, and that it has no deadline', () => {
    const due = inHours(6);
    const { container } = render(<DeferredQueuePanel queue={queueResponse({
      waiting: [deferredJob({
        owner: 'model-forge', series: 'lora-nightly', hold: 'busyAhead', reason: 'other work is expected to need vram during the run',
        due, attempts: 1, maxAttempts: 3, runSeconds: 5400, measured: true,
        demand: { vramBytes: 9n * GiB, ramBytes: 16n * GiB, cpuMilli: 2000n },
        command: ['model-forge', 'jobs', 'run', 'lora-train'],
      })],
    })} />);

    const job = screen.getByRole('listitem');
    expect(within(job).getByText('model-forge')).toBeInTheDocument();
    expect(within(job).getByText('lora-nightly')).toBeInTheDocument();
    expect(within(job).getByText('Waiting')).toBeInTheDocument();
    expect(within(job).getByText('Waiting for a quiet stretch')).toBeInTheDocument();
    expect(job).toHaveTextContent('other work is expected to need vram during the run');
    expect(term(job, 'Needs')).toBe('9.00 GiB GPU memory · 16.0 GiB memory · 2.0 cores');
    expect(term(job, 'Runs')).toBe('about 1h 30m (measured from its past runs)');
    expect(term(job, 'Starts')).toBe(`not before ${formatWhen(due)}`);
    expect(term(job, 'Deadline')).toBe('none; it waits for a quiet stretch as long as it needs');
    expect(term(job, 'Attempts')).toBe('1 of 3');
    expect(within(job).getByText('model-forge jobs run lora-train')).toBeInTheDocument();
    expectNoMissingValueText(container);
  });

  it('shows a deadline, a job not yet checked, and a self-admitting job', () => {
    const deadline = inHours(30);
    const { container } = render(<DeferredQueuePanel queue={queueResponse({
      waiting: [
        deferredJob({ id: 'a', state: 'queued', hold: '', reason: '', due: inHours(-1), deadline, runSeconds: 600, demand: { ramBytes: 512n * 1024n * 1024n } }),
        deferredJob({ id: 'b', hold: 'noRoom', reason: 'needs 9.0 GiB vram, 2.1 GiB free', selfAdmits: true, runSeconds: 0 }),
      ],
    })} />);
    const [first, second] = screen.getAllByRole('listitem');
    if (!first || !second) throw new Error('jobs missing');
    expect(within(first).getByText('Not checked yet; the queue asks on its next pass')).toBeInTheDocument();
    expect(term(first, 'Starts')).toBe('as soon as the machine allows');
    expect(term(first, 'Deadline')).toBe(`${formatWhen(deadline)}; close to it, the forecast stops holding it back`);
    expect(term(first, 'Needs')).toBe('512 MiB memory');
    expect(term(first, 'Runs')).toBe('about 10m (as submitted)');
    expect(within(second).getByText('Waiting for room')).toBeInTheDocument();
    expect(term(second, 'Needs')).toBe('its own claims (the queue only decides when it starts)');
    expect(term(second, 'Runs')).toBe('not estimated; the command sizes itself');
    expectNoMissingValueText(container);
  });

  it('lists running work and compares estimated with actual time for finished work', async () => {
    const { container } = render(<DeferredQueuePanel queue={queueResponse({
      running: [deferredJob({ id: 'r', state: 'running', startedAt: inHours(-0.5), runSeconds: 3600, demand: { vramBytes: 4n * GiB } })],
      finished: [
        finishedJob({ id: 'done', completedAt: inHours(-3), ran: true, estimatedSeconds: 3600, actualSeconds: 4980 }),
        finishedJob({ id: 'fast', ran: true, estimatedSeconds: 3600, actualSeconds: 1800 }),
        finishedJob({ id: 'broke', state: 'failed', reason: 'exit status 2', ran: true, estimatedSeconds: 60, actualSeconds: 0 }),
        finishedJob({ id: 'never', state: 'canceled', reason: 'canceled by the operator', ran: false }),
      ],
    })} />);

    expect(screen.getByText('Running')).toBeInTheDocument();
    const finished = within(screen.getByRole('region', { name: 'Recently finished' })).getAllByRole('listitem');
    const [long, fast, broke, never] = finished;
    if (!long || !fast || !broke || !never) throw new Error('finished jobs missing');
    expect(within(long).getByRole('progressbar', { name: 'Estimated 1h' })).toHaveAttribute('aria-valuenow', '3600');
    const ranLong = within(long).getByRole('progressbar', { name: 'Took 1h 23m, ran long' });
    expect(ranLong).toHaveAttribute('aria-valuenow', '4980');
    expect(ranLong).toHaveStyle({ '--rcl-progress-fill': 'var(--color-warning)' });
    expect(within(long).getByText('Completed')).toBeInTheDocument();
    expect(within(fast).getByRole('progressbar', { name: 'Estimated 1h' })).toHaveAttribute('aria-valuenow', '3600');
    expect(within(fast).getByRole('progressbar', { name: 'Took 30m' })).toHaveAttribute('aria-valuenow', '1800');
    expect(within(fast).getByText('Finish time not recorded')).toBeInTheDocument();
    expect(within(broke).getByText('Failed')).toBeInTheDocument();
    expect(broke).toHaveTextContent('exit status 2');
    expect(within(broke).getByText('Run time was not recorded.')).toBeInTheDocument();
    expect(within(never).getByText('Canceled')).toBeInTheDocument();
    expect(within(never).getByText('It never ran.')).toBeInTheDocument();
    expect((await axe.run(container)).violations).toEqual([]);
    expectNoMissingValueText(container);
  });

  it('keeps very long owner and series names whole so they can wrap', () => {
    const owner = 'model-forge-' + 'very-long-owner-name-'.repeat(8);
    render(<DeferredQueuePanel queue={queueResponse({ waiting: [deferredJob({ owner, series: 's'.repeat(120), hold: 'notDue' })] })} />);
    expect(screen.getByText(owner)).toBeInTheDocument();
    expect(screen.getByText('s'.repeat(120))).toBeInTheDocument();
    expect(screen.getByText('Not due yet')).toBeInTheDocument();
  });

  it('describes a job that names no size', () => {
    expect(describeNeeds(deferredJob())).toBe('no size given');
  });
});
