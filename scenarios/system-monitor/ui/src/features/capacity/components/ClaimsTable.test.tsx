import { describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import axe from 'axe-core';
import { ClaimsTable } from './ClaimsTable';
import { claimConcern } from '../capacityFormat';
import { GiB, claim } from '../../../test-utils/factories/capacity';
import { expectNoMissingValueText } from '../../../test-utils/renderedText';

const row = (name: RegExp) => {
  const found = screen.getByText(name).closest('tr');
  if (!found) throw new Error(`no row for ${String(name)}`);
  return found;
};

describe('ClaimsTable', () => {
  it('says when there are no claims', () => {
    render(<ClaimsTable claims={[]} />);
    expect(screen.getByText('No space is reserved yet.')).toBeInTheDocument();
  });

  it('shows how each amount was sized and flags an under-declared model', () => {
    const { container } = render(<ClaimsTable claims={[
      claim({ claimId: 'a', ownerId: 'ollama', amountBytes: 9n * GiB, basis: 'measured', rung: 'full', declaredBytes: 6n * GiB, sizedBytes: 9n * GiB, observedPeakBytes: 8n * GiB, protected: true, yieldWhenIdle: true, idleReclaimState: 'warm_idle' }),
      claim({ claimId: 'b', ownerId: 'whisper', amountBytes: 3n * GiB, basis: 'measured', declaredBytes: 4n * GiB, sizedBytes: 3n * GiB }),
      claim({ claimId: 'c', ownerId: 'comfyui', amountBytes: 5n * GiB, basis: 'sourced', declaredBytes: 5n * GiB, sizedBytes: 5n * GiB, sizingNote: 'no settled footprint yet' }),
      claim({ claimId: 'e', ownerKind: 'op', ownerId: 'model-forge:job-7', resourceKind: 'ram', gpuIndex: undefined, rung: 'operation', amountBytes: 12n * GiB, basis: 'measured', basisPartial: true, declaredBytes: 12n * GiB, sizedBytes: 12n * GiB }),
      claim({ claimId: 'd', ownerKind: 'scenario', ownerId: 'image-tools', resourceKind: 'ram', gpuIndex: undefined, amountBytes: 2n * GiB, observedPeakBytes: 3n * GiB }),
    ]} />);

    expect(screen.getByRole('table', { name: 'Active reservations' })).toBeInTheDocument();
    expect(screen.getByText(/reservations look too small/)).toHaveTextContent('2 of 5 reservations look too small for what their owners use.');

    const ollama = row(/resource\/ollama/);
    expect(within(ollama).getByText(/Under-declared:/).closest('[data-rcl-status-badge]')).toHaveAttribute('data-tone', 'warning');
    expect(within(ollama).getByText('Measured')).toBeInTheDocument();
    expect(ollama).toHaveTextContent('Declared 6.00 GiB, sized 9.00 GiB.');
    expect(ollama).toHaveTextContent('Under-declared: evidence sizes it at 9.00 GiB, its owner declared 6.00 GiB');
    expect(ollama).toHaveTextContent('protected while active');
    expect(ollama).toHaveTextContent('gives way when idle');
    expect(ollama).toHaveTextContent('idle, still protected');
    expect(ollama).toHaveTextContent('peak seen 8.00 GiB');
    expect(within(ollama).getByText('GPU 0')).toBeInTheDocument();

    const whisper = row(/resource\/whisper/);
    expect(whisper).not.toHaveAttribute('data-attention');
    expect(whisper).toHaveTextContent('Sized at 3.00 GiB, below the 4.00 GiB declared.');

    const comfy = row(/resource\/comfyui/);
    expect(within(comfy).getByText('Declared')).toBeInTheDocument();
    expect(comfy).toHaveTextContent('Matches the declared 5.00 GiB.');
    expect(comfy).toHaveTextContent('no settled footprint yet');

    const forgeJob = row(/op\/model-forge:job-7/);
    expect(within(forgeJob).getByText('Measured in part')).toBeInTheDocument();
    expect(forgeJob).toHaveTextContent('can raise the declared amount but never lower it');
    expect(within(ollama).queryByText(/never lower it/)).not.toBeInTheDocument();

    const tools = row(/scenario\/image-tools/);
    expect(within(tools).getByText('Not sized')).toBeInTheDocument();
    expect(tools).toHaveTextContent('Not sized by the broker; the owner sets the amount.');
    expect(tools).toHaveTextContent('Used more than reserved: peak seen 3.00 GiB against 2.00 GiB reserved');
    expect(within(tools).getByText('Memory')).toBeInTheDocument();
    expectNoMissingValueText(container);
  });

  it('uses the released responsive owner to label each phone card field', async () => {
    // eslint-disable-next-line @typescript-eslint/unbound-method
    const original = HTMLElement.prototype.getBoundingClientRect;
    const width = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      const rect = original.call(this);
      return this.hasAttribute('data-rcl-data-table')
        ? new DOMRect(rect.x, rect.y, 360, rect.height)
        : rect;
    });
    const { container } = render(<ClaimsTable claims={[claim({ amountBytes: 0n, status: '', activityState: '', priorityTier: '' })]} />);
    try {
      const list = container.querySelector('[data-rcl-data-table-card-list]');
      expect(list).toHaveAttribute('aria-label', 'Active reservations cards');
      const card = list?.querySelector('li');
      expect(card).not.toBeNull();
      expect(within(card as HTMLElement).getByText('resource/ollama')).toBeInTheDocument();
      expect(within(card as HTMLElement).getByText('Pool').tagName).toBe('DT');
      expect(within(card as HTMLElement).getByText('State').tagName).toBe('DT');
      expect(within(card as HTMLElement).getByText('Reserved').tagName).toBe('DT');
      expect(within(card as HTMLElement).getByText('How it was sized').tagName).toBe('DT');
      expect(screen.getByText(/1 active reservation;/)).toBeInTheDocument();
      expect(within(card as HTMLElement).getByText('unknown')).toBeInTheDocument();
      expect(within(card as HTMLElement).getByText('no activity reported')).toBeInTheDocument();
      expect((await axe.run(container)).violations).toEqual([]);
    } finally {
      width.mockRestore();
    }
  });

  it('keeps a very long owner id whole', () => {
    const ownerId = 'model-forge:job-' + 'f'.repeat(160);
    render(<ClaimsTable claims={[claim({ ownerKind: 'op', ownerId })]} />);
    expect(screen.getByText(`op/${ownerId}`)).toBeInTheDocument();
  });

  it('finds no concern when the claim covers what was seen', () => {
    expect(claimConcern(claim({ amountBytes: 4n * GiB, observedPeakBytes: 4n * GiB }))).toBeNull();
  });
});
