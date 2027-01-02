import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import type { ReactNode } from 'react';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { renderWithProviders as render } from '@vrooli/api-base/testing';
import userEvent from '@testing-library/user-event';
import { BrowserRouter } from 'react-router-dom';
import { AdminAnalytics } from './AdminAnalytics';
import { AdminAuthProvider } from '../../../app/providers/AdminAuthProvider';
import * as api from '../../../shared/api';
import { isRecord, safeParseJson } from '../../../shared/lib/utils';

vi.mock('../../../shared/api');
vi.mock('../components/RuntimeSignalStrip', () => ({
  RuntimeSignalStrip: () => <div data-testid="runtime-signal-mock" />,
}));
vi.mock('../../../app/providers/LandingVariantProvider', () => ({
  useLandingVariant: () => ({
    variant: { slug: 'control', name: 'Control' },
    config: { sections: [], downloads: [], fallback: false },
    loading: false,
    error: null,
    resolution: 'api_select',
    statusNote: null,
    lastUpdated: Date.now(),
    refresh: vi.fn(),
  }),
  LandingVariantProvider: ({ children }: { children: ReactNode }) => <>{children}</>,
}));

const mockSummary = {
  total_visitors: 1250,
  total_downloads: 125,
  top_cta: 'Get Started Free',
  top_cta_ctr: 12.5,
  variant_stats: [
    {
      variant_id: 1,
      variant_slug: 'control',
      variant_name: 'Control',
      views: 500,
      cta_clicks: 50,
      conversions: 25,
      downloads: 12,
      conversion_rate: 5.0,
      trend: 'up' as const,
    },
    {
      variant_id: 2,
      variant_slug: 'variant-a',
      variant_name: 'Variant A',
      views: 750,
      cta_clicks: 90,
      conversions: 45,
      downloads: 8,
      conversion_rate: 6.0,
      trend: 'stable' as const,
    },
  ],
};

const renderWithRouter = (component: React.ReactElement) =>
  render(
    <BrowserRouter>
      <AdminAuthProvider>
        {component}
      </AdminAuthProvider>
    </BrowserRouter>, { withoutRouter: true }
  );

const renderWithAuth = async (component: React.ReactElement) => {
  const utils = renderWithRouter(component);
  await waitFor(() => { expect(vi.mocked(api.checkAdminSession)).toHaveBeenCalled(); });
  return utils;
};

describe('AdminAnalytics [REQ:METRIC-SUMMARY,METRIC-DETAIL,METRIC-FILTER]', () => {
  const originalFetch = globalThis.fetch;
  const originalLocation = window.location;

  beforeEach(() => {
    vi.clearAllMocks();
    globalThis.fetch = vi.fn().mockResolvedValue({ ok: false });
    window.history.replaceState({}, '', '/admin/analytics');
    window.localStorage.clear();
    vi.stubGlobal('open', vi.fn());

    vi.mocked(api.getMetricsSummary).mockResolvedValue(mockSummary);
    vi.mocked(api.getVariantMetrics).mockResolvedValue({ start_date: '2026-01-01', end_date: '2026-01-07', stats: [mockSummary.variant_stats[0]!] });
    vi.mocked(api.getTrafficBreakdown).mockResolvedValue({ rows: [{ key: 'US', label: 'United States', visitors: 8, conversions: 2, revenue_minor: 1200, share: 1 }], total_visitors: 8, exhaustive: true, currency: 'usd' });
    vi.mocked(api.getTrafficSeries).mockResolvedValue({ points: [{ bucket_start: '2026-01-01T00:00:00Z', value: 8 }], unit: 'count' });
    vi.mocked(api.checkAdminSession).mockResolvedValue({ authenticated: true, email: 'ops@vrooli.dev' });
  });

  afterEach(() => {
    globalThis.fetch = originalFetch;
    window.history.replaceState({}, '', `${originalLocation.pathname}${originalLocation.search}`);
    window.localStorage.clear();
    vi.unstubAllGlobals();
  });

  it('[REQ:METRIC-SUMMARY] should display total visitors metric', async () => {
    await renderWithAuth(<AdminAnalytics />);

    await waitFor(() => {
      expect(screen.getByTestId('analytics-total-visitors')).toBeInTheDocument();
      expect(screen.getByText('1,250')).toBeInTheDocument();
    });
  });

  it('[REQ:METRIC-SUMMARY] should display average conversion rate across variants', async () => {
    await renderWithAuth(<AdminAnalytics />);

    await waitFor(() => {
      expect(screen.getByTestId('analytics-conversion-rate')).toBeInTheDocument();
      expect(screen.getByText('5.50%')).toBeInTheDocument(); // (5.0 + 6.0) / 2
    });
  });

  it('[REQ:METRIC-SUMMARY] should display top CTA with CTR', async () => {
    await renderWithAuth(<AdminAnalytics />);

    await waitFor(() => {
      expect(screen.getByTestId('analytics-top-cta')).toBeInTheDocument();
      expect(screen.getByText('Get Started Free')).toBeInTheDocument();
      expect(screen.getByText('12.5% CTR')).toBeInTheDocument();
    });
  });

  it('[REQ:METRIC-SUMMARY] should display downloads metric', async () => {
    await renderWithAuth(<AdminAnalytics />);

    await waitFor(() => {
      const downloadsCard = screen.getByTestId('analytics-total-downloads');
      expect(downloadsCard).toBeInTheDocument();
      expect(within(downloadsCard).getByText('125')).toBeInTheDocument();
    });
  });

  it('[REQ:METRIC-DETAIL] should display variant performance table', async () => {
    await renderWithAuth(<AdminAnalytics />);

    await waitFor(() => {
      expect(screen.getByTestId('analytics-variant-performance')).toBeInTheDocument();
      expect(within(screen.getByTestId('analytics-variant-row-1')).getByText('Control')).toBeInTheDocument();
      expect(within(screen.getByTestId('analytics-variant-row-2')).getByText('Variant A')).toBeInTheDocument();
      expect(within(screen.getByTestId('analytics-variant-row-1')).getByText('500')).toBeInTheDocument();
      expect(within(screen.getByTestId('analytics-variant-row-2')).getByText('750')).toBeInTheDocument();
      expect(screen.getByTestId('analytics-downloads-1')).toHaveTextContent('12');
    });
  });

  it('should handle loading state', async () => {
    vi.mocked(api.getMetricsSummary).mockImplementation(
      () => new Promise(() => {}) // Never resolves
    );

    await renderWithAuth(<AdminAnalytics />);
    expect(screen.getByText('Loading analytics...')).toBeInTheDocument();
  });

  it('should render customize shortcut per variant row', async () => {
    await renderWithAuth(<AdminAnalytics />);

    await waitFor(() => {
      expect(screen.getByTestId('analytics-edit-1')).toBeInTheDocument();
    });
  });

  it('should persist recent analytics filters to localStorage', async () => {
    await renderWithAuth(<AdminAnalytics />);

    await waitFor(() => {
      const raw = window.localStorage.getItem('landing_admin_experience');
      expect(raw).toBeTruthy();
      const parsed = safeParseJson(raw ?? '{}');
      expect(isRecord(parsed) ? parsed.lastAnalytics : undefined).toBeTruthy();
    });
  });

  it('surfaces focus banner with current view context', async () => {
    await renderWithAuth(<AdminAnalytics />);

    await waitFor(() => {
      const banner = screen.getByTestId('analytics-focus-banner');
      expect(banner).toBeInTheDocument();
      expect(within(banner).getByText(/Analyzing all variants/i)).toBeInTheDocument();
      expect(within(banner).getByText(/Time range: Last 7 days/)).toBeInTheDocument();
    });
  });

  it('provides hero edit actions from analytics table', async () => {
    await renderWithAuth(<AdminAnalytics />);

    await waitFor(() => {
      expect(screen.getByTestId('analytics-edit-hero-1')).toBeInTheDocument();
    });
  });

  it('opens detail analytics and drives the table navigation actions', async () => {
    await renderWithAuth(<AdminAnalytics />);

    const details = await screen.findByTestId('analytics-view-details-1');
    fireEvent.click(details);
    await waitFor(() => {
      expect(screen.getByTestId('analytics-variant-detail')).toBeInTheDocument();
      expect(screen.getByText('Detailed Variant Stats')).toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole('button', { name: 'Back to All Variants' }));
    await waitFor(() => { expect(screen.queryByTestId('analytics-variant-detail')).not.toBeInTheDocument(); });
    fireEvent.click(screen.getByTestId('analytics-edit-1'));
    fireEvent.click(screen.getByTestId('analytics-edit-hero-1'));
  });

  it('filters to a variant and exposes focus, preview, shortcut, and detail actions', async () => {
    await renderWithAuth(<AdminAnalytics />);
    const user = userEvent.setup();

    await user.click(await screen.findByTestId('analytics-variant-filter'));
    await user.click(await screen.findByRole('option', { name: 'Variant A' }));

    await waitFor(() => {
      expect(screen.getByTestId('analytics-variant-detail')).toBeInTheDocument();
      expect(screen.getByTestId('analytics-reset-filters')).toBeInTheDocument();
      expect(screen.getByTestId('analytics-focus-customize')).toBeInTheDocument();
      expect(screen.getByTestId('analytics-focus-preview')).toBeInTheDocument();
    });
    await user.click(screen.getByTestId('analytics-focus-preview'));
    await user.click(screen.getByTestId('analytics-reset-filters'));

    await waitFor(() => { expect(screen.queryByTestId('analytics-variant-detail')).not.toBeInTheDocument(); });
    const shortcuts = screen.getByTestId('analytics-shortcuts');
    await user.click(within(shortcuts).getByRole('button', { name: 'Focus analytics' }));
    await user.click(within(shortcuts).getByRole('button', { name: 'View breakdown' }));
    await user.click(within(shortcuts).getByRole('button', { name: 'Inspect metrics' }));
  });

  it('changes time ranges and renders empty analytics safely', async () => {
    vi.mocked(api.getMetricsSummary).mockResolvedValue({ ...mockSummary, variant_stats: [], total_downloads: undefined, top_cta: undefined, top_cta_ctr: undefined });
    await renderWithAuth(<AdminAnalytics />);

    expect(await screen.findByText('No variant data available yet')).toBeInTheDocument();
    expect(screen.getByText('No data yet')).toBeInTheDocument();
    fireEvent.click(screen.getByTestId('analytics-time-range'));
    fireEvent.click(await screen.findByRole('option', { name: 'Last 24 hours' }));
    await waitFor(() => { expect(vi.mocked(api.getMetricsSummary).mock.calls.length).toBeGreaterThan(1); });
  });

  it('renders each supported traffic dimension and a real series', async () => {
    await renderWithAuth(<AdminAnalytics />);
    const user = userEvent.setup();
    expect(await screen.findByTestId('traffic-series')).toBeInTheDocument();
    const select = screen.getByTestId('traffic-dimension-select');
    for (const label of ['Referrer kind', 'Campaign source', 'Campaign', 'Device', 'Landing page', 'Variant', 'Country']) {
      await user.click(select);
      await user.click(await screen.findByRole('option', { name: label }));
      expect(screen.getByTestId('traffic-attribution')).toBeInTheDocument();
    }
  });

  it('distinguishes first recorded visitors from daily traffic', async () => {
    await renderWithAuth(<AdminAnalytics />);
    await screen.findByTestId('traffic-series');
    vi.mocked(api.getTrafficSeries).mockImplementation(async (metric) => ({
      points: [{ bucket_start: '2026-01-01T00:00:00Z', value: metric === 'first_paid_suite_accounts' ? 2 : 8 }], unit: 'count',
    }));
    vi.mocked(api.getTrafficBreakdown).mockResolvedValueOnce({ rows: [
      { key: '/apps/vega', label: '/apps/vega', visitors: 5, conversions: 2, revenue_minor: 2900, share: 0.625, first_paid_suite_accounts: 1 },
      { key: '/apps/worlds', label: '/apps/worlds', visitors: 3, conversions: 1, revenue_minor: 0, share: 0.375, first_paid_suite_accounts: 0 },
    ], total_visitors: 8, exhaustive: true, currency: 'usd' });
    const toggle = screen.getByRole('checkbox', { name: 'First visits' });
    await userEvent.click(toggle);
    expect(await screen.findByText('1 new paid Suite account matched')).toBeInTheDocument();
    expect(screen.getByText('0 new paid Suite accounts matched')).toBeInTheDocument();
    expect(await screen.findByText('8 first recorded visitors in this period')).toBeInTheDocument();
    expect(vi.mocked(api.getTrafficSeries).mock.calls.at(-2)?.[0]).toBe('first_visitors');
    expect(vi.mocked(api.getTrafficSeries).mock.calls.at(-1)?.[0]).toBe('first_paid_suite_accounts');
    expect(await screen.findByText(/2 Business Suite accounts with a first paid checkout/)).toBeInTheDocument();
    expect(vi.mocked(api.getTrafficBreakdown).mock.calls.at(-1)?.[4]).toBe(true);
    expect(screen.getByTestId('traffic-count-semantics')).toHaveTextContent(/earliest recorded page view/);
    await userEvent.click(toggle);
    expect(screen.queryByText(/Business Suite accounts with a first paid checkout/)).not.toBeInTheDocument();
    expect(screen.queryByText(/first recorded visitors in this period/)).not.toBeInTheDocument();
    expect(vi.mocked(api.getTrafficSeries).mock.calls.at(-1)?.[0]).toBe('visitors');
    expect(vi.mocked(api.getTrafficBreakdown).mock.calls.at(-1)?.[4]).toBe(false);
  });

  it('keeps missing paid account data distinct from zero', async () => {
    await renderWithAuth(<AdminAnalytics />);
    await screen.findByTestId('traffic-series');
    vi.mocked(api.getTrafficSeries).mockImplementation(async (metric) => {
      if (metric === 'first_paid_suite_accounts') throw new Error('unsupported');
      return { points: [{ bucket_start: '2026-01-01T00:00:00Z', value: 3 }], unit: 'count' };
    });
    await userEvent.click(screen.getByRole('checkbox', { name: 'First visits' }));
    expect(await screen.findByText('First payment matches unavailable')).toBeInTheDocument();
    expect(await screen.findByText('First payments unavailable.')).toBeInTheDocument();
    expect(screen.getByText('3 first recorded visitors in this period')).toBeInTheDocument();
  });

  it('keeps attribution visible if the first-visit series is unavailable', async () => {
    await renderWithAuth(<AdminAnalytics />);
    await screen.findByTestId('traffic-series');
    vi.mocked(api.getTrafficSeries).mockRejectedValueOnce(new Error('metric unavailable'));
    await userEvent.click(screen.getByRole('checkbox', { name: 'First visits' }));
    expect(await screen.findByText(/Traffic observations are temporarily unavailable/)).toBeInTheDocument();
    expect(screen.getByTestId('traffic-breakdown-rows')).toBeInTheDocument();
    expect(screen.queryByTestId('traffic-series')).not.toBeInTheDocument();
  });

  it('states when the selected traffic window predates enrichment', async () => {
    vi.mocked(api.getTrafficBreakdown).mockResolvedValue({ rows: [], total_visitors: 0, exhaustive: true, currency: 'usd' });
    vi.mocked(api.getTrafficSeries).mockResolvedValue({ points: [], unit: 'count' });
    await renderWithAuth(<AdminAnalytics />);
    expect(await screen.findByTestId('traffic-breakdown-empty')).toHaveTextContent(/predate attribution enrichment/i);
    expect(screen.getByTestId('traffic-series-empty')).toHaveTextContent(/No enriched traffic data/i);
  });

  it('shows a recoverable analytics load error and retries without leaving the dashboard unavailable', async () => {
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    vi.mocked(api.getMetricsSummary)
      .mockRejectedValueOnce(new Error('Analytics warehouse unavailable'))
      .mockResolvedValueOnce(mockSummary);
    await renderWithAuth(<AdminAnalytics />);

    expect(await screen.findByText('Error: Analytics warehouse unavailable')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    expect(await screen.findByTestId('analytics-total-visitors')).toBeInTheDocument();
    expect(consoleError).toHaveBeenCalledWith('Analytics fetch error:', expect.any(Error));
    consoleError.mockRestore();
  });

  it('renders robust detail fallbacks for down-trending, incomplete analytics records', async () => {
    const fallbackStat = {
      variant_id: 3, variant_slug: 'fallback', variant_name: 'Fallback', views: 10,
      cta_clicks: 0, conversions: 0, downloads: 0, conversion_rate: Number.NaN,
      trend: 'down' as const,
    };
    const incomplete = {
      total_visitors: 10,
      total_downloads: undefined,
      top_cta: undefined,
      top_cta_ctr: undefined,
      variant_stats: [fallbackStat],
    };
    vi.mocked(api.getMetricsSummary).mockResolvedValue(incomplete);
    vi.mocked(api.getVariantMetrics).mockResolvedValue({
      start_date: '2026-01-01', end_date: '2026-01-07',
      stats: [{ ...fallbackStat, avg_scroll_depth: 0 }],
    });
    await renderWithAuth(<AdminAnalytics />);

    expect(await screen.findByText('0.00%')).toBeInTheDocument();
    expect(screen.getByText('No data yet')).toBeInTheDocument();
    fireEvent.click(screen.getByTestId('analytics-view-details-3'));
    expect(await screen.findByTestId('analytics-variant-detail')).toBeInTheDocument();
    expect(screen.getByText('Average Scroll Depth')).toBeInTheDocument();
    expect(screen.getByText('0.0%')).toBeInTheDocument();
  });
});
