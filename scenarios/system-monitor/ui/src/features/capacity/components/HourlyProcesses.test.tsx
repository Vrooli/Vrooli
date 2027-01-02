import { afterEach, expect, it, vi } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { HourlyProcesses } from './HourlyProcesses';

const start = Date.parse('2026-12-15T06:00:00Z');
const end = start + 3600000;
const period = { startUtc: new Date(start).toISOString(), endUtc: new Date(end).toISOString() };
function reply(extra: object) {
  return Response.json({ timeline: { ...period, rank: 'cpu_seconds', entries: [
    { owner: 'agent-scope:private-id', comm: 'make', sampleCount: '14', cpuSeconds: 42, aggregated: true },
  ], ...extra } });
}
afterEach(() => { vi.unstubAllGlobals(); });

it('only reads the chosen hour on demand and discards the result when moving', async () => {
  const read = vi.fn<typeof fetch>().mockResolvedValue(reply({}));
  vi.stubGlobal('fetch', read);
  const { rerender } = render(<HourlyProcesses key={start} start={start} end={end} />);
  expect(read).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText('CPU time'));
  expect(await screen.findByText('42 s')).toBeVisible();
  expect(screen.getByText('Coding agent')).toBeVisible();
  expect(screen.queryByText(/private-id/)).toBeNull();
  expect(screen.getByText('make · grouped')).toBeVisible();
  const body = read.mock.calls[0]?.[1]?.body;
  if (typeof body !== 'string') throw new Error('Missing process query');
  expect(JSON.parse(body)).toMatchObject({ ...period, rank: 'cpu_seconds', top: 5 });
  rerender(<HourlyProcesses key={end} start={end} end={end + 60000} />);
  expect(screen.queryByText('Coding agent')).toBeNull();
  expect(read).toHaveBeenCalledTimes(1);
});

it('rejects a relative fallback or wrong ranking and distinguishes no retained data', async () => {
  const read = vi.fn<typeof fetch>().mockResolvedValueOnce(reply({ startUtc: undefined, endUtc: undefined }))
    .mockResolvedValueOnce(reply({ rank: 'cpu_seconds' })).mockResolvedValueOnce(reply({ rank: 'rss', entries: [] }));
  vi.stubGlobal('fetch', read);
  render(<HourlyProcesses start={start} end={end} />);
  for (const label of ['CPU time', 'Memory']) {
    fireEvent.click(screen.getByText(label));
    expect(await screen.findByText(/Couldn’t verify/)).toBeVisible();
    expect(screen.queryByText('Coding agent')).toBeNull();
  }
  fireEvent.click(screen.getByText('Memory'));
  expect(await screen.findByText(/No retained/)).toBeVisible();
});
