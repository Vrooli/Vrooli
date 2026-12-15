import { fireEvent, screen } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { useEffect, useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { OverviewTools } from './OverviewTools';

describe('OverviewTools', () => {
  it('keeps diagnosis destinations visible without a generic disclosure', () => {
    const onInfrastructureClick = vi.fn();
    const onInvestigationsClick = vi.fn();
    render(<OverviewTools onInfrastructureClick={onInfrastructureClick} onInvestigationsClick={onInvestigationsClick} />);

    fireEvent.click(screen.getByRole('link', { name: 'Infrastructure' }));
    fireEvent.click(screen.getByRole('link', { name: 'Investigations' }));
    expect(onInfrastructureClick).toHaveBeenCalledOnce();
    expect(onInvestigationsClick).toHaveBeenCalledOnce();
    expect(screen.queryByText('More diagnostics')).not.toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Processes' })).not.toBeInTheDocument();
  });

  it('keeps device evidence on demand and preserves its state after first open', async () => {
    const mount = vi.fn();
    function DeferredContent() {
      const [count, setCount] = useState(0);
      useEffect(() => { mount(); }, []);
      return <button onClick={() => { setCount(value => value + 1); }}>Graph state {count}</button>;
    }
    render(<OverviewTools deviceGraph={<DeferredContent />} deviceGraphStatus="3 devices · updated now" />);
    const details = screen.getByText('Device inventory').closest('details');

    expect(details).not.toHaveAttribute('open');
    expect(details).toHaveTextContent('3 devices · updated now');
    expect(screen.queryByText('Graph state 0')).not.toBeInTheDocument();
    fireEvent.click(screen.getByText('Device inventory'));
    fireEvent.click(await screen.findByRole('button', { name: 'Graph state 0' }));
    expect(screen.getByRole('button', { name: 'Graph state 1' })).toBeInTheDocument();
    expect(mount).toHaveBeenCalledOnce();
    fireEvent.click(screen.getByText('Device inventory'));
    expect(screen.getByRole('button', { name: 'Graph state 1' })).toBeInTheDocument();
    expect(mount).toHaveBeenCalledOnce();
  });
});
