import { screen, fireEvent } from '@testing-library/react';
import { describe, it, vi } from 'vitest';
import assert from 'node:assert/strict';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { IncidentTimeline } from './IncidentTimeline';
import type { MetricHistory } from '../../../types';
import { OverviewComposition } from './OverviewComposition';

vi.mock('../../../shared/report/ReportBody', () => ({
  ReportBody: ({ text }: { text: string }) => <p>{text}</p>,
}));

const slots = {
  signals: <section>Signal cards</section>,
  chronology: <section>Recent events</section>,
  workspaces: <nav>Investigation paths</nav>,
  localOnly: <section>Local-only note</section>,
};

const regionNames = (element: Element) =>
  Array.from(element.querySelectorAll('[class*="overview-composition__"]'))
    .flatMap(child => {
      const region = [...child.classList].find(name => /^overview-composition__(machine|signals|chronology|local|workspaces)$/.test(name));
      return region ? [region] : [];
    });

const sample = (minutesAgo: number, value: number) => ({ timestamp: new Date(Date.now() - minutesAgo * 60_000).toISOString(), value });
const history: MetricHistory = {
  windowSeconds: 3600,
  sampleIntervalSeconds: 60,
  cpu: [sample(30, 20), sample(10, 45)],
  memory: [sample(30, 30), sample(15, 44)],
  swap: [],
  network: [],
};

function TimelineOverview({ readingsFrozen = false }: { readingsFrozen?: boolean }) {
  return <OverviewComposition
    {...slots}
    readingsFrozen={readingsFrozen}
    chronology={<IncidentTimeline
      history={history}
      investigations={[]}
      onOpenSource={() => undefined}
      onInvestigate={() => undefined}
    />}
  />;
}

describe('OverviewComposition', () => {
  it('keeps the mobile reading order focused on signals, then changes, then tools', () => {
    render(<OverviewComposition {...slots} />);

    const layout = screen.getByTestId('overview-composition');
    assert.equal(layout.querySelector('.overview-composition__context')?.children.length, 2);
    const order = regionNames(layout);
    assert.deepEqual(order, [
      'overview-composition__signals', 'overview-composition__chronology',
      'overview-composition__local', 'overview-composition__workspaces',
    ]);
    assert.ok(order.indexOf('overview-composition__signals') < order.indexOf('overview-composition__workspaces'));
    assert.ok(order.indexOf('overview-composition__chronology') < order.indexOf('overview-composition__workspaces'));
    assert.ok(layout.querySelector('.overview-composition__chronology')?.textContent?.includes('Recent events'));
    assert.equal(screen.getAllByText('Signal cards').length, 1);
  });

  it('keeps support structure stable as optional panels arrive', () => {
    const { rerender } = render(<OverviewComposition signals={slots.signals} />);
    const layout = screen.getByTestId('overview-composition');
    rerender(<OverviewComposition {...slots} />);
    assert.equal(layout.querySelector('.overview-composition__context')?.children.length, 2);
    rerender(<OverviewComposition signals={slots.signals} chronology={slots.chronology} />);
    assert.equal(layout.querySelector('.overview-composition__context'), null);
    rerender(<OverviewComposition signals={slots.signals} />);
    assert.equal(layout.querySelector('.overview-composition__context'), null);
  });

  it('preserves incident selection and expansion without remounting on rerender', async () => {
    const { rerender } = render(<TimelineOverview />);
    const layout = screen.getByTestId('overview-composition');
    const chronology = layout.querySelector('.overview-composition__chronology');
    fireEvent.click(screen.getByRole('button', { name: 'Show 1 more entry' }));
    fireEvent.click(screen.getByRole('button', { name: /CPU rose 25\.0 pts/ }));
    assert.ok(screen.getByRole('region', { name: 'Selected event context' }));
    await screen.findByText(/Gaps excluded\./);

    rerender(<TimelineOverview readingsFrozen />);
    assert.equal(screen.getByTestId('overview-composition').querySelector('.overview-composition__chronology'), chronology);
    assert.ok(screen.getByRole('region', { name: 'Selected event context' }));

    rerender(<TimelineOverview />);
    assert.equal(screen.getByTestId('overview-composition').querySelector('.overview-composition__chronology'), chronology);
    assert.ok(screen.getByRole('button', { name: 'Show fewer entries' }));
    assert.ok(screen.getByRole('region', { name: 'Selected event context' }));
  });

  it('omits absent context groups instead of leaving placeholders', () => {
    render(<OverviewComposition signals={slots.signals} />);

    const layout = screen.getByTestId('overview-composition');
    assert.deepEqual(regionNames(layout), ['overview-composition__signals']);
  });

  it('keeps chronology after current signals when both regions are present', () => {
    render(<OverviewComposition signals={slots.signals} chronology={slots.chronology} />);
    const layout = screen.getByTestId('overview-composition');

    assert.deepEqual(regionNames(layout), ['overview-composition__signals', 'overview-composition__chronology']);
  });

  it('freezes evidence regions without dimming navigation or alert recovery', () => {
    render(<OverviewComposition {...slots} readingsFrozen />);

    const layout = screen.getByTestId('overview-composition');
    for (const region of ['signals', 'chronology', 'local']) {
      assert.ok(layout.querySelector(`.overview-composition__${region}`)?.classList.contains('evidence-stale'));
    }
    for (const region of ['workspaces']) {
      assert.equal(layout.querySelector(`.overview-composition__${region}`)?.classList.contains('evidence-stale'), false);
    }
  });
});
