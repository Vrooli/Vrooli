import { fireEvent, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { renderWithProviders as render } from '../../test-utils/renderWithProviders';
import { VegaShell } from './VegaShell';

afterEach(() => { window.history.replaceState({}, '', '/'); });

const renderShell = (path: string, pendingJoinRequests = 0) => {
  window.history.replaceState({}, '', path);
  return render(<VegaShell subjectSearch="" prepare={() => {}} header={<div />} pendingJoinRequests={pendingJoinRequests}><p>Page body</p></VegaShell>);
};

describe('shell page title and context help', () => {
  it('places the destination title in the header and opens its help sheet', () => {
    const { container } = renderShell('/plan');
    const title = screen.getByTestId('shell-page-title');
    expect(title).toHaveTextContent('Capacity plan');
    expect(title).toHaveClass('vega-page');
    expect(container.querySelector('.vega-header')).toContainElement(title);
    expect(screen.getByRole('link', { name: 'Vega home' })).toHaveTextContent('Capacity plan');

    fireEvent.click(screen.getByRole('button', { name: 'About Capacity plan' }));
    const dialog = screen.getByRole('dialog', { name: 'About Capacity plan' });
    expect(dialog).toHaveTextContent('How do I schedule work around capacity?');
    expect(dialog).toHaveTextContent('Capacity timeline · all series together');
    expect(dialog).toHaveTextContent('Copy agent prompt');
    expect(dialog).toHaveTextContent('Nothing is reserved by the preview');
  });

  it('keeps the overview quiet and labels governed destinations', () => {
    const overview = renderShell('/');
    expect(screen.getByTestId('shell-page-title')).toHaveTextContent('Overview');
    expect(screen.queryByRole('button', { name: 'About Overview' })).toBeNull();
    overview.unmount();

    const workloads = renderShell('/workloads');
    expect(screen.getByTestId('shell-page-title')).toHaveTextContent('Workloads');
    expect(screen.getByRole('button', { name: 'About Workloads' })).toBeInTheDocument();
    workloads.unmount();

    renderShell('/metrics/memory');
    expect(screen.getByTestId('shell-page-title')).toHaveTextContent('Memory');
  });

  it('marks the fleet navigation when machines are waiting to join', () => {
    renderShell('/', 2);
    expect(screen.getByRole('link', { name: /Fleet.*2 machines waiting to join/ })).toBeInTheDocument();
  });
});
