import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import LighthouseTab from './LighthouseTab';

vi.mock('@/notifications/useSnackPublisher', () => ({
  useSnackPublisher: () => ({ publish: vi.fn() }),
}));

describe('LighthouseTab score chart styles', () => {
  it('maps measured history scores to percentage bar heights', () => {
    const history = {
      scenario: 'demo',
      reports: [{
        id: 'report', timestamp: '2026-12-12T00:00:00Z', page_id: 'home', page_label: 'Home',
        url: '/', viewport: 'desktop', status: 'complete',
        scores: { performance: 0.7, accessibility: 0.8, 'best-practices': 0.9 },
        failures: [], warnings: [], report_url: '/report',
      }],
      trend: {
        performance: [
          { timestamp: '2026-12-11T00:00:00Z', score: 0.5, page_id: 'home' },
          { timestamp: '2026-12-12T00:00:00Z', score: 0.9, page_id: 'home' },
        ],
        accessibility: [], best_practices: [], seo: [],
      },
    } as never;

    const { container } = render(<LighthouseTab app={null} history={history} loading={false} error={null} />);
    const bars = container.querySelectorAll('.lighthouse-mini-chart__bar');

    expect(screen.getByText('Performance Trend')).toBeTruthy();
    expect(bars[0]?.getAttribute('style')).toContain('--score-height: 50%');
    expect(bars[1]?.getAttribute('style')).toContain('--score-height: 90%');
  });
});
