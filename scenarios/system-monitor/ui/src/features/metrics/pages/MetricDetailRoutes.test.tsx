import { screen } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { describe, expect, it, vi } from 'vitest';
import { Route, Routes } from 'react-router-dom';
import { MetricDetailRoutes, preloadMetricDetail } from './MetricDetailRoutes';
import { RouteContentBoundary } from '../../../shared/components/RouteBoundary';

vi.mock('../components/CpuDetailView', () => ({
  CpuDetailView: () => <div>CPU diagnosis view</div>,
}));

describe('MetricDetailRoutes', () => {
  it('preloads the selected detail view chunk', async () => {
    await expect(preloadMetricDetail('cpu')).resolves.toMatchObject({ default: expect.any(Function) });
  });

  it('keeps diagnosis available and presents a single retry surface for history failure', async () => {
    window.history.replaceState({}, '', '/metrics/cpu');
    const { container } = render(
      <RouteContentBoundary routeKey="/metrics/cpu">
          <Routes>
            <Route path="/metrics/*" element={<MetricDetailRoutes
              data={{
                subject: { name: 'This computer', remote: false },
                metrics: null,
                detailedMetrics: null,
                detailedMetricsError: null,
                processMonitorData: null,
                infrastructureData: null,
                metricHistory: null,
                historyError: { error: 'history disconnected' },
                processError: null,
                currentFailures: [],
                detailFailures: [{ source: 'Metric history', message: 'history disconnected', hasPreviousData: false }],
              }}
              actions={{ retry: () => undefined, back: () => undefined, returnToLocal: () => undefined }}
            />} />
          </Routes>
      </RouteContentBoundary>,
    );

    expect(await screen.findByText('CPU diagnosis view')).toBeInTheDocument();
    // App's route boundary owns the only async fallback and reserved page geometry.
    expect(container.querySelectorAll('.async-content-region')).toHaveLength(1);
    expect(screen.getByRole('alert')).toHaveTextContent('Could not refresh metric history.');
    expect(screen.getByRole('button', { name: 'Retry' })).toBeVisible();
    expect(screen.queryByRole('status', { name: 'Opening view' })).not.toBeInTheDocument();
  });
});
