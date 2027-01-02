import { lazy, type ReactElement } from 'react';
import { act, screen } from '@testing-library/react';
import { renderWithProviders as render } from '../../test-utils/renderWithProviders';
import { describe, expect, it, vi } from 'vitest';
import { RouteContentBoundary } from './RouteBoundary';

describe('RouteContentBoundary', () => {
  it('keeps a stable route slot while a cold route chunk is pending', async () => {
    let resolveChunk: ((module: { default: () => ReactElement }) => void) | undefined;
    const PendingPage = lazy(() => new Promise<{ default: () => ReactElement }>(resolve => { resolveChunk = resolve; }));
    const { container } = render(<RouteContentBoundary routeKey="/pending"><PendingPage /></RouteContentBoundary>);
    const slot = container.querySelector('.async-content-region');

    expect(slot).not.toBeNull();
    expect(slot).toContainElement(container.querySelector('.async-progress'));
    await act(async () => { resolveChunk?.({ default: () => <h1>Loaded view</h1> }); await Promise.resolve(); });

    expect(await screen.findByRole('heading', { name: 'Loaded view' })).toBeInTheDocument();
    expect(container.querySelector('.async-content-region')).toBe(slot);
  });

  it('keeps shell navigation available after a route chunk fails and recovers on navigation', async () => {
    const failure = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const BrokenPage = lazy(() => Promise.reject(new Error('chunk unavailable')));
    const ReadyPage = lazy(() => Promise.resolve({ default: () => <h1>Next view</h1> }));
    const { rerender } = render(
      <>
        <nav aria-label="Primary"><a href="/">Overview</a></nav>
        <RouteContentBoundary routeKey="/broken"><BrokenPage /></RouteContentBoundary>
      </>,
    );

    expect(await screen.findByRole('alert')).toHaveTextContent('This view could not be loaded.');
    expect(screen.getByRole('navigation', { name: 'Primary' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Reload page' })).toBeInTheDocument();

    rerender(
      <>
        <nav aria-label="Primary"><a href="/">Overview</a></nav>
        <RouteContentBoundary routeKey="/next"><ReadyPage /></RouteContentBoundary>
      </>,
    );
    expect(await screen.findByRole('heading', { name: 'Next view' })).toBeInTheDocument();
    failure.mockRestore();
  });
});
