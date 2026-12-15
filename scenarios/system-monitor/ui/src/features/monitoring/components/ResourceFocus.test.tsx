import { fireEvent } from "@testing-library/react";
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { MetricsResponseSchema } from '../../../shared/api/proto-contracts/metrics-snapshot';
import { renderWithProviders } from '../../../test-utils/renderWithProviders';
import { describe, expect, it } from 'vitest';
import { ResourceFocus } from './ResourceFocus';
import { sparkSegments, trendSegments } from './trendSegments';

const sample = (second: number, value = 50, gapBefore = false) => ({
  timestamp: new Date(second * 1000).toISOString(), value, gapBefore,
});

describe('Resource focus history', () => {
  it('keeps measured extrema, endpoints and gaps in compact previews', () => {
    const run = Array.from({ length: 3600 }, (_, i) => ({ x: i / 6, y: i === 51 ? 100 : i === 52 ? 0 : 50 }));
    const [preview, isolated] = sparkSegments([run, [{ x: 600, y: 50 }]]);
    expect(preview?.length).toBeLessThanOrEqual(34);
    expect(preview?.slice(0, 3)).toEqual([run[0], run[51], run[52]]);
    expect(preview?.at(-1)).toBe(run.at(-1));
    expect(isolated).toEqual([{ x: 600, y: 50 }]);
  });
  it('places real zero and full usage on a fixed percentage scale', () => {
    expect(trendSegments([sample(0, 0), sample(1, 100)], 0, 2000, 1))
      .toEqual([[{ x: 0, y: 100 }, { x: 300, y: 0 }]]);
  });
  it('never joins separate sampling runs or crosses invalid readings', () => {
    const series = [sample(0), sample(1, 50, true), sample(4), sample(5, -1), sample(6), sample(7, 101), sample(8)];
    expect(trendSegments(series, 0, 8000, 1).map(segment => segment.length)).toEqual([1, 1, 1, 1, 1]);
  });
  it('excludes observations outside the requested period and windows without bounds', () => {
    expect(trendSegments([sample(0), sample(4)], 1000, 3000, 1)).toEqual([]);
    expect(trendSegments([sample(1)], NaN, 3000, 1)).toEqual([]);
  });
});

it('binds the visible warning, SVG and motion to one reading and drops motion on pause', () => {
  const now = new Date();
  const metrics = create(MetricsResponseSchema, {
    cpu: { state: { case: 'measured', value: 86.5 }, units: 'percent', observedAt: timestampFromDate(now),
      freshnessBudgetSeconds: 20, provenance: 'sample' },
  });
  const view = (frozen: boolean) => <ResourceFocus metrics={metrics} history={null} loading={false} failed={false}
    frozen={frozen} feed={{ status: 'ready', ruleIssues: [], evaluationIntervalSeconds: 20,
      evaluatedAt: now.toISOString(), warningPercent: { cpu_usage: 85 } }} />;
  const { container, rerender } = renderWithProviders(view(false));
  expect(container.querySelector('.focus-dial strong')).toHaveTextContent('86.5%');
  expect(container.querySelector('.focus-arc')).toHaveAttribute('stroke-dasharray', '86.5 100');
  expect(container.querySelector('canvas')?.style.maskImage).toContain('86.5%');
  expect(container).toHaveTextContent('At warning level');
  rerender(view(true));
  expect(container.querySelector('canvas')).toBeNull();
  expect(container).toHaveTextContent('Last reading');
  expect(container.querySelector('.focus-ribbon')).toHaveAttribute('stroke-dasharray', '86.5 100');
  expect(container).not.toHaveTextContent('Warning at');
});

it('prioritizes a revalidated incident, keeps explicit choices and inspects only matching history', () => {
  const now = new Date();
  const read = (value: number, units = 'percent') => ({
    state: { case: 'measured' as const, value }, units, observedAt: timestampFromDate(now),
    freshnessBudgetSeconds: 20, provenance: 'sample',
  });
  const metrics = create(MetricsResponseSchema, {
    cpu: read(91), memory: read(84), networkBandwidthIn: read(128, 'Mbps'), disk: read(44, 'MB/s'),
  });
  const history = {
    windowStart: sample(0).timestamp, windowEnd: sample(3600).timestamp, windowSeconds: 3600, sampleIntervalSeconds: 60,
    cpu: [], memory: [], swap: [], network: [sample(0, 12)], networkBandwidthIn: [sample(0, 211), sample(60, 134)],
    diskUsage: [sample(0, 65)], diskRead: [sample(0, 9)],
  };
  const view = (failed: boolean) => <ResourceFocus metrics={metrics} history={history} frozen={false} loading={false} failed={failed}
    alerts={[{ id: 'a', severity: 'critical', category: 'memory_usage', timestamp: now.toISOString(), message: 'Memory high', resolved: false }]}
    feed={{ status: 'ready', ruleIssues: [], evaluationIntervalSeconds: 20, evaluatedAt: now.toISOString(),
      warningPercent: { memory_usage: 80, cpu_usage: 85 } }} />;
  const { container, getByRole, rerender } = renderWithProviders(view(false));
  expect(container.querySelector('.focus-dial strong')).toHaveTextContent('84%');
  metrics.memory = undefined;
  rerender(view(false));
  expect(container.querySelector(".focus-dial strong")).toHaveTextContent("91%");
  fireEvent.click(getByRole("button", { name: /Memory/ }));
  expect(container.querySelector(".focus-dial strong")).toHaveTextContent("—");
  fireEvent.click(getByRole('button', { name: /Disk/ }));
  expect(container.querySelector('.focus-dial strong')).toHaveTextContent('—');
  expect(getByRole('slider')).toHaveAttribute('aria-valuetext', expect.stringContaining('65%'));
  fireEvent.click(getByRole('button', { name: /Network/ }));
  expect(container.querySelector('.focus-dial strong')).toHaveTextContent('128');
  expect(container.querySelector('.focus-arc')).toBeNull();
  const plot = getByRole('slider');
  expect(plot).toHaveAttribute('aria-valuetext', expect.stringContaining('134Mbps'));
  Object.defineProperty(plot, 'getBoundingClientRect', { value: () => ({ left: 20, width: 600 }) });
  fireEvent.pointerMove(plot, { clientX: 21 });
  expect(plot).toHaveAttribute('aria-valuetext', expect.stringContaining('211Mbps'));
  fireEvent.pointerMove(plot, { clientX: 610 });
  expect(plot).toHaveAttribute('aria-valuetext', expect.stringContaining('134Mbps'));
  fireEvent.keyDown(plot, { key: 'ArrowLeft' });
  expect(plot).toHaveAttribute('aria-valuetext', expect.stringContaining('211Mbps'));
  rerender(view(true));
  expect(container).toHaveTextContent('Inbound traffic (Mbps)');
  expect(container).toHaveTextContent('No verified history');
  expect(container.querySelector('.focus-plot')).toBeNull();
});

it('tracks a pinned sample across a rolling window and releases it when it expires', () => {
  const view = (start: number) => <ResourceFocus metrics={null} frozen={false} loading={false} failed={false}
    alerts={[]} feed={{ status: 'error', ruleIssues: [] }} history={{
      windowStart: sample(start).timestamp, windowEnd: sample(start + 3600).timestamp,
      windowSeconds: 3600, sampleIntervalSeconds: 60,
      cpu: [sample(0, 11), sample(60, 42), sample(120, 73), sample(180, 89)],
      memory: [], swap: [], network: [], networkBandwidthIn: [], diskUsage: [], diskRead: [], diskWrite: [],
    }} />;
  const { container, getByRole, rerender } = renderWithProviders(view(0));
  const plot = getByRole('slider');
  fireEvent.keyDown(plot, { key: 'Home' });
  fireEvent.keyDown(plot, { key: 'ArrowRight' });
  expect(plot).toHaveAttribute('aria-valuenow', '1');
  rerender(view(60));
  expect(plot).toHaveAttribute('aria-valuenow', '0');
  expect(plot).toHaveAttribute('aria-valuetext', expect.stringContaining('42%'));
  expect(container.querySelector('.focus-cursor i')).toHaveStyle({ top: '58%' });
  rerender(view(120));
  expect(container.querySelector('.focus-cursor')).toBeNull();
  expect(plot).toHaveAttribute('aria-valuetext', expect.stringContaining('89%'));
});
