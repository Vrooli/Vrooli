import { describe, expect, it } from 'vitest';
import { fireEvent, screen, within } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { AdmissionsPanel } from './AdmissionsPanel';
import { formatWhen } from '../capacityFormat';
import { GiB, admission } from '../../../test-utils/factories/capacity';
import { expectNoMissingValueText } from '../../../test-utils/renderedText';

const since = new Date(2026, 10, 10, 9, 0).toISOString();

describe('AdmissionsPanel', () => {
  it('says nothing was counted yet, and since when', () => {
    const { container } = render(<AdmissionsPanel admissions={[]} since={since} />);
    expect(screen.getByText(/No requests counted/)).toHaveTextContent(`No requests counted since ${formatWhen(since)}.`);
    expectNoMissingValueText(container);
  });

  it('groups answers by owner family and words each denial reason', () => {
    const { container } = render(<AdmissionsPanel since={since} admissions={[
      admission({ owner: 'model-forge', pool: 'vram:index-0', tier: 'batch', granted: 4n, queued: 2n, denied: 3n, deniedBy: { pressured: 1n, insufficient: 2n }, amountSum: 90n * GiB }),
      admission({ owner: 'ollama', pool: 'vram:index-0', tier: 'service', granted: 6n }),
      admission({ owner: 'model-forge', pool: 'cpu', tier: 'batch', granted: 1n, amountSum: 4000n }),
    ]} />);

    const families = within(container).getAllByRole('heading', { level: 4 });
    expect(families.map(heading => heading.textContent)).toEqual(['model-forge', 'ollama']);
    const forge = families[0]?.closest('li');
    if (!forge) throw new Error('family missing');
    const rows = within(forge).getAllByRole('listitem');
    expect(rows).toHaveLength(2);
    const [vram, cpu] = rows;
    if (!vram || !cpu) throw new Error('rows missing');
    expect(within(vram).getByText('GPU 0 · Batch')).toBeInTheDocument();
    expect(within(vram).getByRole('img')).toHaveAccessibleName('GPU 0, Batch: 4 granted · 2 queued · 3 denied');
    expect(vram).toHaveTextContent('Denied 2× because it did not fit; 1× because the host was already stalling on memory.');
    expect(vram).toHaveTextContent('Asked for 90.0 GiB in total.');
    expect(cpu).toHaveTextContent('Asked for 4.0 cores in total.');
    expect(within(cpu).queryByText(/Denied/)).not.toBeInTheDocument();
    expectNoMissingValueText(container);
  });

  it('shows the busiest families and folds the rest', () => {
    const many = Array.from({ length: 8 }, (_, i) => admission({ owner: `family-${String(i)}`, granted: BigInt(10 - i) }));
    render(<AdmissionsPanel since={since} admissions={many} topFamilies={5} />);
    const more = screen.getByText('Show 3 more families');
    const details = more.closest('details');
    expect(details).not.toHaveAttribute('open');
    fireEvent.click(more);
    expect(details).toHaveAttribute('open');
    expect(screen.getByRole('heading', { name: 'family-7' })).toBeInTheDocument();
  });

  it('keeps a very long owner name whole and reads a family with no answers', () => {
    const owner = 'image-tools-' + 'x'.repeat(200);
    const { container } = render(<AdmissionsPanel since="" admissions={[
      admission({ owner, pool: 'ram', tier: '', deniedBy: { unsensed: 0n } }),
      admission({ owner: 'disk-user', pool: 'disk:abc', tier: 'interactive', denied: 1n, deniedBy: { unsized: 1n, mystery: 1n } }),
    ]} />);
    expect(screen.getByRole('heading', { name: owner })).toBeInTheDocument();
    expect(screen.getByRole('img', { name: 'Memory, No tier: 0 granted · 0 queued · 0 denied' })).toBeInTheDocument();
    expect(screen.queryByText(/Counted since/)).not.toBeInTheDocument();
    expect(container).toHaveTextContent('because the request named no size');
    expect(container).toHaveTextContent('because mystery');
    expectNoMissingValueText(container);
  });
});
