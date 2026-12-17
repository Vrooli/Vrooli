import { GiB, poolUsage } from '../../../test-utils/factories/capacity';
import { create } from '@bufbuild/protobuf';
import { CheckJobFitResponseSchema } from '../../../shared/api/proto-contracts/capacity';
import { fireEvent, screen } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { describe, it, expect, vi } from 'vitest';
import { JobFitCheck } from './JobFitCheck';
import { checkJobFit, checkRemoteJobFit } from '../api';
import type { CapacityOverview } from '../types';

vi.mock('../api', () => ({ checkJobFit: vi.fn(), checkRemoteJobFit: vi.fn() }));

describe('Local job fit', () => {
  it('submits explicit GPU zero with scaled units and cancels when demand changes', () => {
    vi.mocked(checkJobFit).mockImplementationOnce(() => new Promise(() => {}));
    render(<JobFitCheck gpus={[{index: 0, name: 'Device'}] as CapacityOverview['gpus']} />);
    const enter = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
    enter('CPU cores', '1.5');
    enter('RAM (GiB)', '2.5');
    enter('GPU', '0');
    enter('VRAM (GiB)', '4');
    expect(checkJobFit).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText('Check fit'));
    expect(checkJobFit).toHaveBeenCalledWith({ cpuMillis: 1500, memoryMib: 2560, gpuIndex: 0, gpuMemoryMib: 4096 }, expect.any(AbortSignal));
    enter('RAM (GiB)', '8');
    expect(vi.mocked(checkJobFit).mock.calls[0]?.[1].aborted).toBe(true);
    expect(screen.getByText('Check fit')).toBeEnabled();
  });

  it('keeps unknown capacity distinct from a measured shortage', async () => {
    vi.mocked(checkJobFit).mockResolvedValueOnce(create(CheckJobFitResponseSchema, {
      observedAt: '2026-12-14T19:00:00Z',
      decisions: [{ resourceKind: 'ram', verdict: 'deny', refusal: 'unsensed', reason: 'Missing memory reading' }],
    }));
    render(<JobFitCheck onRentCompute={vi.fn()} gpus={[]} />);
    for (const input of screen.getAllByRole('spinbutton')) fireEvent.change(input, { target: {value: '1'} });
    fireEvent.click(screen.getByText('Check fit'));
    expect(await screen.findByText('Fit unconfirmed')).toBeVisible();
    expect(screen.getByText(/Missing memory reading/)).toBeVisible();
    expect(screen.queryByText(/Review rental prices/)).toBeNull();
  });

  it('focuses the first forecast match and exposes missing and limiting pools while scrubbing', async () => {
    vi.mocked(checkJobFit).mockResolvedValueOnce(create(CheckJobFitResponseSchema, {
      observedAt: '2026-11-01T04:30:00Z',
      windows: [
        { start: '2026-11-01T05:00:00Z', end: '2026-11-01T06:00:00Z', outlook: 'unknown', missingPools: ['ram'] },
        { start: '2026-11-01T06:00:00Z', end: '2026-11-01T07:00:00Z', outlook: 'room' },
        { start: '2026-11-01T07:00:00Z', end: '2026-11-01T08:00:00Z', outlook: 'tight', limitingPools: ['cpu'] },
      ],
    }));
    render(<JobFitCheck gpus={[]} />);
    for (const input of screen.getAllByRole('spinbutton')) fireEvent.change(input, { target: {value: input.getAttribute('name') === 'duration' ? '60' : '1'} });
    fireEvent.click(screen.getByText('Check fit'));
    const slider = await screen.findByRole('slider');
    expect(slider).toHaveValue('1');
    expect(screen.getByText(/First forecast match/)).toBeVisible();
    fireEvent.change(slider, { target: {value: '0'} });
    expect(slider.getAttribute('aria-valuetext')).toContain('Missing evidence for RAM');
    fireEvent.change(slider, { target: {value: '2'} });
    expect(slider.getAttribute('aria-valuetext')).toContain('Tight on CPU');
  });
});

it('only compares on explicit request and drops a comparison when a machine is relinked', async () => {
  const demand = { cpuMillis: 1000, memoryMib: 1024, durationMinutes: 60, gpuMemoryMib: 0 };
  vi.mocked(checkJobFit).mockResolvedValueOnce(create(CheckJobFitResponseSchema, {
    observedAt: '2026-12-15T02:00:00Z', demand, fits: true,
  }));
  vi.mocked(checkRemoteJobFit).mockImplementationOnce(() => new Promise(() => {}));
  const machine = { id: 'mini', name: 'Mini', online: true, heartbeat_fresh: true, dispatchable: true, status: 'online' };
  const view = (binding: string) => <JobFitCheck gpus={[]} machines={[
    { ...machine, comparison_binding: binding }, { ...machine, name: 'Offline', id: 'offline', dispatchable: false },
  ]} />;
  const { rerender } = render(view('mini/1/1'));
  for (const input of screen.getAllByRole('spinbutton')) fireEvent.change(input, { target: { value: input.getAttribute('name') === 'duration' ? '60' : '1' } });
  fireEvent.click(screen.getByText('Check fit'));
  const select = await screen.findByLabelText('Machine');
  expect(screen.getByRole('option', { name: /Offline/ })).toBeDisabled();
  fireEvent.change(select, { target: { value: 'mini' } });
  expect(checkRemoteJobFit).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText('Check Mini'));
  expect(checkRemoteJobFit).toHaveBeenCalledWith('mini', 'mini/1/1', demand, expect.any(AbortSignal));
  rerender(view('mini/2/1'));
  expect(vi.mocked(checkRemoteJobFit).mock.calls[0]?.[3].aborted).toBe(true);
  expect(screen.getByText('Check Mini')).toBeEnabled();
  expect(screen.getByText('Fits at check time')).toBeVisible();
});

it('hands off only the local broker dimensions and clears the prompt on edit', async () => {
  const demand = { cpuMillis: 1500, memoryMib: 2560, durationMinutes: 90, gpuIndex: 0, gpuMemoryMib: 4096 };
  vi.mocked(checkJobFit).mockResolvedValueOnce(create(CheckJobFitResponseSchema, {
    observedAt: '2026-12-14T19:00:00Z', demand,
    decisions: [{resourceKind: 'cpu', reason: 'private host detail'}],
  }));
  render(<JobFitCheck gpus={[{index: 0, name: 'Private GPU name'}] as CapacityOverview['gpus']} />);
  const enter = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), {target: {value}});
  enter('CPU cores', '1.5');
  enter('RAM (GiB)', '2.5');
  enter('GPU', '0');
  enter('VRAM (GiB)', '4');
  enter('Minutes (optional)', '90');
  fireEvent.click(screen.getByText('Check fit'));
  fireEvent.click(await screen.findByText('Ask an agent to recheck'));
  const text = screen.getByLabelText<HTMLTextAreaElement>('Prompt text').value;
  expect(text).toContain('system-monitor capacity check --cpu-millis 1500 --memory-mib 2560 --duration-minutes 90 --gpu-index 0 --gpu-memory-mib 4096 --json');
  expect(text).not.toMatch(/private/i);
  fireEvent.click(screen.getByText('Skill'));
  const skill = screen.getByLabelText<HTMLTextAreaElement>('Skill text').value;
  expect(skill).not.toContain('2560');
  expect(decodeURIComponent(screen.getByRole('link').getAttribute('href')?.split(',')[1] ?? '')).toEqual(skill);
  fireEvent.keyDown(document, { key: 'Escape' });
  enter('CPU cores', '2');
  expect(screen.queryByText('Ask an agent to recheck')).toBeNull();
});

it('uses the whole job for the recommendation, even when memory alone has room', async () => {
  const demand = { cpuMillis: 2000, memoryMib: 16384, durationMinutes: 120 };
  vi.mocked(checkJobFit).mockResolvedValueOnce(create(CheckJobFitResponseSchema, {
    observedAt: '2026-12-15T02:00:00Z', demand,
    decisions: [{ resourceKind: 'cpu', verdict: 'deny', refusal: 'insufficient' }],
    windows: [{ start: '2026-12-15T03:00:00Z', end: '2026-12-15T05:00:00Z', outlook: 'room' }],
  }));
  render(<JobFitCheck gpus={[]} pools={[poolUsage({ pool: 'ram', resourceKind: 'ram', ahead: [
    { hour: '2026-12-15T02:00:00Z', known: true, room: 32n * GiB },
    { hour: '2026-12-15T03:00:00Z', known: false },
    { hour: '2026-12-15T04:00:00Z', known: true, room: 0n },
  ] })]} />);
  fireEvent.click(screen.getByText('16 GiB'));
  fireEvent.click(screen.getByText('2 hrs'));
  const chart = screen.getByLabelText('Inspect memory forecast');
  expect(chart.getAttribute('aria-valuetext')).toContain('32.0 GiB');
  fireEvent.change(chart, {target:{value:'1'}});
  expect(chart.getAttribute('aria-valuetext')).toContain('Unknown');
  fireEvent.change(chart, {target:{value:'2'}});
  expect(chart.getAttribute('aria-valuetext')).toContain('0 B');
  expect(screen.queryByText('Fits at check time')).toBeNull();
  fireEvent.click(screen.getByText('Check fit'));
  expect(await screen.findByText('Local forecast')).toBeVisible();
  expect(checkJobFit).toHaveBeenLastCalledWith(demand, expect.any(AbortSignal));
  fireEvent.click(screen.getByText('Show timeline first'));
  expect(screen.getByText('Show recommendation first')).toBeVisible();
  fireEvent.click(screen.getByText('32 GiB'));
  expect(screen.queryByText('Local forecast')).toBeNull();
  expect(screen.queryByText('Ask an agent to recheck')).toBeNull();
});

it('promotes an explicitly checked alternative only while its binding is current', async () => {
  const demand = { cpuMillis: 2000, memoryMib: 8192 };
  const observedAt = '2026-12-15T02:00:00Z';
  vi.mocked(checkJobFit).mockResolvedValueOnce(create(CheckJobFitResponseSchema, {
    observedAt, demand, decisions: [{ resourceKind: 'ram', verdict: 'deny', refusal: 'insufficient' }],
  }));
  vi.mocked(checkRemoteJobFit).mockResolvedValueOnce(create(CheckJobFitResponseSchema, {
    observedAt, demand, nodeId: 'mini', fits: true,
  }));
  const refresh = vi.fn();
  const onRent = vi.fn();
  const view = (binding: string) => <JobFitCheck onRentCompute={onRent} gpus={[]} refreshMachines={refresh} machines={[{
    id: 'mini', name: 'Mini', online: true, heartbeat_fresh: true, dispatchable: true,
    status: 'online', comparison_binding: binding,
  }]} />;
  const { rerender } = render(view('v1'));
  fireEvent.click(screen.getByText('Check fit'));
  expect(await screen.findByText(/Insufficient RAM/)).toBeVisible();
  fireEvent.click(screen.getByRole('button', { name: /Compare a linked machine/ }));
  expect(screen.getByLabelText('Machine')).toHaveFocus();
  fireEvent.change(await screen.findByLabelText('Machine'), {target:{value:'mini'}});
  const rent = await screen.findByRole("button", { name: /Review rental prices/ });
  fireEvent.click(rent);
  expect(onRent).toHaveBeenCalledWith(expect.objectContaining(demand));
  fireEvent.click(screen.getByText('Check Mini'));
  expect(await screen.findByText('Fits on Mini')).toBeVisible();
  expect(screen.queryByText('Ask an agent to recheck')).toBeNull();
  rerender(view('v2'));
  expect(screen.queryByText('Fits on Mini')).toBeNull();
  expect(screen.getByText('Didn’t fit at check time')).toBeVisible();
  vi.mocked(checkRemoteJobFit).mockImplementationOnce(() => new Promise(() => {}));
  fireEvent.click(screen.getByText('Check Mini'));
  fireEvent.click(screen.getByText('Refresh machines'));
  expect(refresh).toHaveBeenCalledTimes(1);
  expect(vi.mocked(checkRemoteJobFit).mock.lastCall?.[3].aborted).toBe(true);
  expect(screen.getByLabelText('Machine')).toHaveValue('');
});

it('separates discovery failure from an empty fleet and keeps linking independent of checking', async () => {
  const link = vi.fn();
  const refresh = vi.fn();
  const view = (discovery: 'loading' | 'ready' | 'error') =>
    <JobFitCheck gpus={[]} discovery={discovery} linkMachine={link} refreshMachines={refresh} />;
  vi.mocked(checkJobFit).mockResolvedValueOnce(create(CheckJobFitResponseSchema, {
    observedAt: '2026-12-15T02:00:00Z',
    demand: { cpuMillis: 2000, memoryMib: 8192, durationMinutes: 120 },
  }));
  const before = vi.mocked(checkRemoteJobFit).mock.calls.length;
  const { rerender } = render(view('error'));
  fireEvent.click(screen.getByText('2 hrs'));
  fireEvent.click(screen.getByText('Check fit'));
  expect(await screen.findByText(/Couldn’t load linked/)).toBeVisible();
  expect(screen.queryByText(/Link a machine/)).toBeNull();
  fireEvent.click(screen.getByText('Refresh machines'));
  expect(refresh).toHaveBeenCalledOnce();
  rerender(view('loading'));
  expect(screen.getByText(/Checking linked/)).toBeVisible();
  rerender(view('ready'));
  fireEvent.click(screen.getByText(/Link a machine/));
  expect(link).toHaveBeenCalledOnce();
  expect(vi.mocked(checkRemoteJobFit).mock.calls).toHaveLength(before);
});

it('follows the inspected start across repeated clock hours, partial runs and gaps in memory history', async () => {
  vi.mocked(checkJobFit).mockResolvedValueOnce(create(CheckJobFitResponseSchema, {
    observedAt: '2026-11-01T04:30:00Z',
    windows: [
      { start: '2026-11-01T01:00:00-04:00', end: '2026-11-01T06:30:00Z', outlook: 'tight', limitingPools: ['cpu'] },
      { start: '2026-11-01T01:00:00-05:00', end: '2026-11-01T07:30:00Z', outlook: 'room' },
      { start: '2026-11-01T07:00:00Z', end: '2026-11-01T08:30:00Z', outlook: 'unknown', missingPools: ['ram'] },
    ],
  }));
  render(<JobFitCheck gpus={[]} pools={[poolUsage({ pool: 'ram', resourceKind: 'ram', ahead: [
    { hour: '2026-11-01T04:00:00Z', known: true, room: 64n * GiB },
    { hour: '2026-11-01T05:00:00Z', known: true, room: 10n * GiB },
    { hour: '2026-11-01T06:00:00Z', known: true, room: 18n * GiB },
    { hour: '2026-11-01T07:00:00Z', known: true, room: 12n * GiB },
  ] })]} />);
  fireEvent.change(screen.getByLabelText('Minutes (optional)'), { target: { value: '90' } });
  fireEvent.click(screen.getByText('Check fit'));
  const slider = await screen.findByLabelText('Inspect hourly start');
  expect(screen.getByText(/12.0 GiB minimum forecast room/)).toBeVisible();
  expect(screen.queryByLabelText('Inspect memory forecast')).toBeNull();
  fireEvent.change(slider, {target:{value:'0'}});
  expect(screen.getByText(/10.0 GiB minimum forecast room/)).toBeVisible();
  fireEvent.click(screen.getByText('Show timeline first'));
  expect(screen.getByLabelText('Inspect hourly start')).toHaveValue('0');
  fireEvent.change(screen.getByLabelText('Inspect hourly start'), {target:{value:'2'}});
  expect(screen.getByText(/Memory forecast incomplete/)).toBeVisible();
  fireEvent.click(screen.getByText('1 hr'));
  expect(screen.getByLabelText('Inspect memory forecast')).toBeVisible();
});

it('separates a current grant from missing history without throwing away hourly evidence', async () => {
  vi.mocked(checkJobFit).mockResolvedValueOnce(create(CheckJobFitResponseSchema, {
    fits: true, observedAt: '2026-12-14T19:00:00Z',
    demand: { cpuMillis: 2000, memoryMib: 16384, durationMinutes: 120 },
    windows: [{ start: '2026-12-14T20:00:00Z', end: '2026-12-14T22:00:00Z', outlook: 'unknown', missingPools: ['ram'] }],
  }));
  render(<JobFitCheck gpus={[]} />);
  fireEvent.click(screen.getByText('16 GiB'));
  fireEvent.click(screen.getByText('2 hrs'));
  fireEvent.click(screen.getByText('Check fit'));
  expect(await screen.findByText('Fits at check time')).toBeVisible();
  expect(screen.getByText('2 cores · 16 GiB RAM · 120 min')).toBeVisible();
  expect(screen.queryByText('Show timeline first')).toBeNull();
  fireEvent.click(screen.getByText('Later starts unavailable · incomplete history'));
  expect(screen.getByLabelText('Inspect hourly start')).toHaveAttribute('aria-valuetext', expect.stringContaining('Missing evidence for RAM'));
});

it('shows forecast budgets for the selected window and explains assumptions on request', async () => {
  vi.mocked(checkJobFit).mockResolvedValueOnce(create(CheckJobFitResponseSchema, {
    observedAt: '2026-12-15T02:00:00Z',
    fits: true,
    demand: { cpuMillis: 2000, memoryMib: 16384, durationMinutes: 120 },
    windows: [
      { start: '2026-12-15T03:00:00Z', end: '2026-12-15T05:00:00Z', outlook: 'room' },
      { start: '2026-12-15T04:00:00Z', end: '2026-12-15T06:00:00Z', outlook: 'tight', limitingPools: ['cpu'] },
    ],
  }));
  render(<JobFitCheck gpus={[]} pools={[
    poolUsage({ pool: 'ram', resourceKind: 'ram', total: 64n * GiB, ahead: [
      { hour: '2026-12-15T03:00:00Z', known: true, firm: 16n * GiB, room: 48n * GiB },
      { hour: '2026-12-15T04:00:00Z', known: true, firm: 20n * GiB, room: 44n * GiB },
    ] }),
    poolUsage({ pool: 'cpu', resourceKind: 'cpu', total: 16000n, ahead: [
      { hour: '2026-12-15T03:00:00Z', known: true, firm: 4000n, room: 12000n },
      { hour: '2026-12-15T04:00:00Z', known: true, firm: 6000n, room: 10000n },
    ] }),
  ]} />);
  fireEvent.click(screen.getByText('16 GiB'));
  fireEvent.click(screen.getByText('2 hrs'));
  fireEvent.click(screen.getByText('Check fit'));

  expect(await screen.findByRole('heading', { name: 'Find a window' })).toBeVisible();
  expect(screen.getByText('Available in forecast')).toBeVisible();
  // Each row takes the minimum forecast room across the run's hours.
  expect(screen.getByRole('img', { name: /Memory: 16\.0 GiB requested; 44\.0 GiB forecast room after 20\.0 GiB committed/ })).toBeVisible();
  expect(screen.getByRole('img', { name: /CPU: 2\.0 cores requested; 10 cores forecast room after 6\.0 cores committed/ })).toBeVisible();

  fireEvent.click(screen.getByRole('button', { name: /Tight/ }));
  expect(screen.getByText('Tight forecast')).toBeVisible();

  const assumptions = screen.getByRole('button', { name: 'Check assumptions' });
  fireEvent.click(assumptions);
  expect(screen.getByRole('region', { name: 'Window assumptions' })).toHaveTextContent('not a reservation');
  expect(assumptions).toHaveAttribute('aria-expanded', 'true');
});
