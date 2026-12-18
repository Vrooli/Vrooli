import { describe, expect, it } from 'vitest';
import { screen, within } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import axe from 'axe-core';
import { FootprintEvidence } from './FootprintEvidence';
import { GiB, footprint } from '../../../test-utils/factories/capacity';
import { expectNoMissingValueText } from '../../../test-utils/renderedText';

const items = (container: HTMLElement) => Array.from(container.querySelectorAll<HTMLElement>('.footprint-evidence__item'));

describe('FootprintEvidence', () => {
  it('says plainly when nothing has been measured yet', () => {
    const { container } = render(<FootprintEvidence footprints={[]} />);
    expect(container).toHaveTextContent('No measurements recorded yet. Reservations are sized from their declarations until the broker measures them.');
    expect(container.querySelector('details')).toBeNull();
    expectNoMissingValueText(container);
  });

  it('folds the evidence and marks each row as measured, measured in part, or a seed', async () => {
    const { container } = render(<FootprintEvidence
      clock={{ zone: 'UTC', offsetSeconds: 0 }}
      now={new Date('2026-12-11T12:00:00Z')}
      footprints={[
        footprint({ resource: 'ollama', rung: 'preferred', gpuIndex: 1, peakBytes: 7n * GiB, samples: 500n, tunablesKey: 'ctx=8192', lastSeenAt: '2026-12-10T09:00:00Z' }),
        footprint({ resource: 'model-forge', rung: 'operation', peakBytes: 12n * GiB, samples: 1n, partial: true }),
        footprint({ resource: 'whisper', rung: 'floor', peakBytes: 4n * GiB, samples: 1n, seedEqual: true }),
      ]}
    />);

    const details = container.querySelector('details');
    expect(details).not.toHaveAttribute('open');
    expect(container.querySelector('summary')).toHaveTextContent('Evidence: 3 measurements (1 in part, 1 seed)');

    const [ollama, forge, whisper] = items(container);
    if (!ollama || !forge || !whisper) throw new Error('expected three evidence cards');
    expect(within(ollama).getByText('Measured')).toBeInTheDocument();
    expect(ollama).toHaveTextContent('GPU 1 memory');
    expect(ollama).toHaveTextContent('preferred amount');
    expect(ollama).toHaveTextContent('7.00 GiB');
    expect(ollama).toHaveTextContent('500 readings');
    expect(ollama).toHaveTextContent('ctx=8192');
    expect(ollama).toHaveTextContent(/Thu.*09:00/);

    expect(within(forge).getByText('Measured in part: raises only')).toBeInTheDocument();
    expect(forge).toHaveTextContent('can raise the declared amount but never lower it');
    expect(forge).toHaveTextContent('Memory');
    expect(forge).toHaveTextContent('the whole operation');
    expect(forge).toHaveTextContent('1 reading');
    expect(forge).not.toHaveTextContent('Last seen');

    expect(within(whisper).getByText('Seed: not a measurement')).toBeInTheDocument();
    expect(whisper).toHaveAttribute('data-marker', 'seed');
    expect(whisper).toHaveTextContent('Sizing does not count it.');
    expect(whisper).toHaveAttribute('data-rcl-card');
    expect((await axe.run(container)).violations).toEqual([]);
    expectNoMissingValueText(container);
  });

  it('wraps a very long resource name and words a row with no samples or rung', () => {
    const long = 'scenario-with-an-extremely-long-name-that-would-overflow-a-phone-screen-if-it-did-not-wrap';
    const { container } = render(<FootprintEvidence footprints={[footprint({ resource: long, rung: '', samples: 0n, peakBytes: 0n })]} />);
    expect(screen.getByText(long)).toHaveClass('footprint-evidence__resource');
    expect(container).toHaveTextContent('unnamed rung');
    expect(container).toHaveTextContent('0 readings');
    expect(container).toHaveTextContent('0 B');
    expect(container.querySelector('summary')).toHaveTextContent('Evidence: 1 measurement');
    expectNoMissingValueText(container);
  });
});
