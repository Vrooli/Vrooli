import { describe, expect, it } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { GiB, deferredJob, queueResponse } from '../../../test-utils/factories/capacity';
import { expectNoMissingValueText } from '../../../test-utils/renderedText';
import { ScheduledWorkList } from './ScheduledWorkList';

const clock = { zone: 'UTC', offsetSeconds: 0 };

describe('ScheduledWorkList', () => {
  it('lists running and waiting work plainly with what it needs and why it is held', () => {
    const { container } = render(<ScheduledWorkList
      queue={queueResponse({
        running: [deferredJob({
          id: 'run-1', owner: 'browser-suite', kind: 'command', state: 'running', startedAt: '2026-12-15T14:10:00Z',
          runSeconds: 1800, demand: { cpuMilli: 2000n, ramBytes: 4n * GiB, vramBytes: 0n },
          command: ['npm', 'run', 'test'],
        })],
        waiting: [deferredJob({
          id: 'wait-1', owner: 'model-forge', hold: 'busyAhead', state: 'deferred', due: '2026-12-15T18:00:00Z',
          demand: { cpuMilli: 2000n, ramBytes: 8n * GiB, vramBytes: 12n * GiB },
        })],
      })}
      error={null}
      loading={false}
      clock={clock}
    />);

    expect(screen.getByRole('heading', { name: 'Scheduled work' })).toBeInTheDocument();
    expect(screen.getByText('browser-suite')).toBeInTheDocument();
    expect(screen.getByText(/Running since Tue 14:10 · 4.00 GiB memory · 2.0 cores · about 30m/)).toBeInTheDocument();
    expect(screen.getByText('model-forge')).toBeInTheDocument();
    expect(screen.getByText(/Waiting for a quiet stretch.*12.0 GiB GPU memory/)).toBeInTheDocument();
    expect(screen.getByText('Running')).toBeInTheDocument();
    expect(screen.getByText('Waiting')).toBeInTheDocument();
    expect(screen.getByText('2')).toBeInTheDocument();
    expectNoMissingValueText(container);
  });

  it('says when nothing is queued and surfaces a queue read error', () => {
    const { rerender } = render(<ScheduledWorkList queue={queueResponse()} error={null} loading={false} clock={clock} />);
    expect(screen.getByText('Nothing queued right now.')).toBeInTheDocument();

    rerender(<ScheduledWorkList queue={null} error="queue database locked" loading={false} clock={clock} />);
    expect(screen.getByText(/queue database locked Queue status is unavailable/)).toBeInTheDocument();

    rerender(<ScheduledWorkList queue={null} error={null} loading clock={clock} />);
    expect(screen.getByText('Reading the queue…')).toBeInTheDocument();
  });
});
