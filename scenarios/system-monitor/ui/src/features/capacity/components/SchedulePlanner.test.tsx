import { create } from '@bufbuild/protobuf';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { GiB, poolUsage } from '../../../test-utils/factories/capacity';
import { CheckJobFitResponseSchema } from '../../../shared/api/proto-contracts/capacity';
import { resetRemoteSubject, setRemoteSubject } from '../../../shared/api/remoteSubject';
import { blankJob, savePlanJobs, type PlanJob } from '../scheduleModel';
import { SchedulePlanner } from './SchedulePlanner';
import { checkJobFit, checkRemoteJobFit } from '../api';

vi.mock('../api', () => ({
  checkJobFit: vi.fn(),
  checkRemoteJobFit: vi.fn(),
}));

const observedAt = '2026-12-15T14:30:00Z';
const currentHour = Date.parse('2026-12-15T14:00:00Z');
const clock = { zone: 'UTC', offsetSeconds: 0 };
const HOUR = 3_600_000;

function poolsWith(ramRoom: number | null) {
  const ramAhead = Array.from({ length: 24 }, (_, index) => ({
    hour: new Date(currentHour + index * HOUR).toISOString(),
    known: ramRoom !== null,
    firm: 0n,
    room: ramRoom === null ? 0n : BigInt(ramRoom) * GiB,
  }));
  const cpuAhead = Array.from({ length: 24 }, (_, index) => ({
    hour: new Date(currentHour + index * HOUR).toISOString(),
    known: true,
    firm: 0n,
    room: 12000n,
  }));
  return [
    poolUsage({ pool: 'ram', resourceKind: 'ram', total: 64n * GiB, ahead: ramAhead }),
    poolUsage({ pool: 'cpu', resourceKind: 'cpu', total: 16000n, ahead: cpuAhead }),
  ];
}
const defaultPools = () => poolsWith(32);

function job(overrides: Partial<PlanJob> = {}): PlanJob {
  return blankJob({ id: 'job-a', name: 'Nightly build', command: 'npm run build', cpuCores: '2', ramGib: '8', durationMinutes: '60', ...overrides });
}

function fitResponse(overrides: Partial<{
  fits: boolean;
  nodeId: string;
  windows: { start: string; end: string; outlook: string }[];
  decisions: { resourceKind: string; verdict: string; refusal: string }[];
}> = {}) {
  return create(CheckJobFitResponseSchema, {
    observedAt,
    fits: true,
    demand: { cpuMillis: 2000, memoryMib: 8192, durationMinutes: 60 },
    windows: [],
    ...overrides,
  });
}

const shortage = [{ resourceKind: 'ram', verdict: 'deny', refusal: 'insufficient' }];

describe('SchedulePlanner', () => {
  beforeEach(() => {
    resetRemoteSubject();
    vi.clearAllMocks();
    vi.mocked(checkJobFit).mockResolvedValue(fitResponse());
    vi.mocked(checkRemoteJobFit).mockResolvedValue(fitResponse());
  });
  afterEach(() => { resetRemoteSubject(); });

  it('opens as a unified capacity planner with scheduled work, planned runs and insights', () => {
    render(<SchedulePlanner gpus={[]} pools={defaultPools()} observedAt={observedAt} clock={clock} />);

    expect(screen.queryByRole('button', { name: 'Copy agent prompt' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Preview prompt' })).toBeNull();
    expect(screen.getByLabelText('Schedule preview')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Memory · GiB' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Scheduled work' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Planned runs' })).toBeInTheDocument();
    expect(screen.getByText('No planned runs.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Plan a job' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Reserved space' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Good times for heavy work' })).toBeInTheDocument();
    expect(screen.queryByLabelText('Command to run')).toBeNull();
    expect(checkJobFit).not.toHaveBeenCalled();
  });

  it('adds a job through the focused composer with a live preview and then hands it off', async () => {
    const user = userEvent.setup();
    const writeText = vi.fn<(value: string) => Promise<void>>().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
    render(<SchedulePlanner gpus={[]} pools={defaultPools()} observedAt={observedAt} clock={clock} />);

    await user.click(screen.getByRole('button', { name: 'Plan a job' }));
    const dialog = await screen.findByRole('dialog', { name: 'Plan a job' });
    const command = within(dialog).getByLabelText('Command to run');
    expect(within(dialog).getByRole('button', { name: 'Add to plan' })).toBeDisabled();
    expect(within(dialog).getByRole('status')).toHaveTextContent('Add a command to continue.');

    fireEvent.change(command, { target: { value: 'npm run build' } });
    expect(within(dialog).getByRole('button', { name: 'Add to plan' })).toBeEnabled();
    expect(within(dialog).getAllByText('npm run build').length).toBeGreaterThanOrEqual(1);
    expect(within(dialog).getByText('Room forecast')).toBeInTheDocument();
    expect(within(dialog).getAllByText(/Next opening Tue 15:00/).length).toBeGreaterThanOrEqual(1);
    await waitFor(() => {
      expect(checkJobFit).toHaveBeenCalledWith(
        { cpuMillis: 2000, memoryMib: 8192, durationMinutes: 60 },
        expect.any(AbortSignal),
      );
    });

    await user.click(within(dialog).getByRole('button', { name: 'Add to plan' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(screen.getByText('Next opening Tue 15:00', { selector: '.schedule-board__summary' })).toBeInTheDocument();
    const row = screen.getByRole('button', { name: /Edit npm run build/ });
    expect(row).toHaveAttribute('aria-pressed', 'true');
    expect(document.querySelector('.schedule-board__block')).not.toBeNull();
    expect(screen.getByRole('button', { name: 'Copy agent prompt' })).toBeEnabled();
    expect(screen.getByText('Ready for your agent.')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Copy agent prompt' }));
    await waitFor(() => { expect(writeText).toHaveBeenCalledTimes(1); });
    expect(writeText.mock.calls[0]?.[0]).toContain('vrooli capacity defer');
    expect(await screen.findByText('Copied.')).toBeInTheDocument();
  });

  it('edits a job in the composer, updates the preview live and saves repeat changes', async () => {
    savePlanJobs([job({ id: 'job-edit' })]);
    const user = userEvent.setup();
    render(<SchedulePlanner gpus={[]} pools={defaultPools()} observedAt={observedAt} clock={clock} />);

    await user.click(screen.getByRole('button', { name: /Edit Nightly build/ }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit job' });
    expect(within(dialog).getByLabelText('Job name')).toHaveValue('Nightly build');
    fireEvent.change(within(dialog).getByLabelText('RAM (GiB)'), { target: { value: '16' } });
    await waitFor(() => {
      expect(checkJobFit).toHaveBeenCalledWith(
        { cpuMillis: 2000, memoryMib: 16384, durationMinutes: 60 },
        expect.any(AbortSignal),
      );
    });
    await user.selectOptions(within(dialog).getByLabelText('Repeat'), 'daily');
    expect(within(dialog).getByText(/Repeats every day at 15:00\. Next runs:/)).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: 'Save changes' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(screen.getByRole('button', { name: /Edit Nightly build/ })).toHaveTextContent('16 GiB RAM');
    expect(screen.getByRole('button', { name: /Edit Nightly build/ })).toHaveTextContent('Daily');
  });

  it('adds another job, then removes jobs back to the empty planned state', async () => {
    const user = userEvent.setup();
    render(<SchedulePlanner gpus={[]} pools={defaultPools()} observedAt={observedAt} clock={clock} />);

    await user.click(screen.getByRole('button', { name: 'Plan a job' }));
    let dialog = await screen.findByRole('dialog', { name: 'Plan a job' });
    fireEvent.change(within(dialog).getByLabelText('Command to run'), { target: { value: 'npm run build' } });
    fireEvent.change(within(dialog).getByLabelText('Job name'), { target: { value: 'Nightly build' } });
    await user.click(within(dialog).getByRole('button', { name: 'Add to plan' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());

    await user.click(screen.getByRole('button', { name: /Add another job/ }));
    dialog = await screen.findByRole('dialog', { name: 'Plan a job' });
    fireEvent.change(within(dialog).getByLabelText('Command to run'), { target: { value: 'make test' } });
    fireEvent.change(within(dialog).getByLabelText('Job name'), { target: { value: 'Evening run' } });
    await user.selectOptions(within(dialog).getByLabelText('Start timing'), 'after');
    fireEvent.change(within(dialog).getByLabelText('Start after (machine time)'), { target: { value: '2026-12-15T16:00' } });
    expect(within(dialog).getAllByText(/Starts after Tue 16:00/).length).toBeGreaterThanOrEqual(1);
    await user.click(within(dialog).getByRole('button', { name: 'Add to plan' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());

    expect(screen.getByRole('button', { name: /Edit Nightly build/ })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Edit Evening run/ })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Edit Evening run/ })).toHaveTextContent('Starts after Tue 16:00');

    await user.click(screen.getByRole('button', { name: /Edit Evening run/ }));
    dialog = await screen.findByRole('dialog', { name: 'Edit job' });
    await user.click(within(dialog).getByRole('button', { name: 'Remove job' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(screen.queryByRole('button', { name: /Edit Evening run/ })).toBeNull();
    await user.click(screen.getByRole('button', { name: /Edit Nightly build/ }));
    dialog = await screen.findByRole('dialog', { name: 'Edit job' });
    await user.click(within(dialog).getByRole('button', { name: 'Remove job' }));
    expect(await screen.findByText('No planned runs.')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Copy agent prompt' })).toBeNull();
  });

  it('names an overlap between pinned jobs and recovers after one moves', async () => {
    savePlanJobs([
      job({ id: 'one', name: 'First job', command: 'cmd one', timing: 'after', after: '2026-12-15T15:00' }),
      job({ id: 'two', name: 'Second job', command: 'cmd two', timing: 'after', after: '2026-12-15T15:00' }),
    ]);
    const user = userEvent.setup();
    render(<SchedulePlanner gpus={[]} pools={poolsWith(12)} observedAt={observedAt} clock={clock} />);

    expect(screen.getByText('2 overlaps need attention.', { selector: '.schedule-board__summary' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Edit First job/ })).toHaveTextContent(/Overlaps Second job at 15:00/);
    await user.click(screen.getByRole('button', { name: /Edit First job/ }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit job' });
    await user.selectOptions(within(dialog).getByLabelText('Start timing'), 'opening');
    expect(within(dialog).getAllByText(/Next opening Tue 16:00/).length).toBeGreaterThanOrEqual(1);
    await user.click(within(dialog).getByRole('button', { name: 'Save changes' }));
    await waitFor(() => {
      expect(screen.getByText('2 jobs fit the next 24 hours.', { selector: '.schedule-board__summary' })).toBeInTheDocument();
    });
    expect(screen.queryByText(/Overlaps Second job/)).toBeNull();
  });

  it('uses broker room windows and keeps unknown hours honest', async () => {
    vi.mocked(checkJobFit).mockResolvedValue(fitResponse({
      fits: false,
      decisions: shortage,
      windows: [
        { start: '2026-12-15T17:00:00Z', end: '2026-12-15T18:00:00Z', outlook: 'tight' },
        { start: '2026-12-15T18:00:00Z', end: '2026-12-15T19:00:00Z', outlook: 'room' },
      ],
    }));
    savePlanJobs([job({ id: 'job-window' })]);
    const { rerender } = render(<SchedulePlanner gpus={[]} pools={defaultPools()} observedAt={observedAt} clock={clock} />);
    await waitFor(() => expect(screen.getByRole('button', { name: /Edit Nightly build/ })).toHaveTextContent(/Next opening Tue 18:00/));
    expect(screen.getByText('Next opening Tue 18:00', { selector: '.schedule-board__summary' })).toBeInTheDocument();

    rerender(<SchedulePlanner gpus={[]} pools={poolsWith(null)} observedAt={observedAt} clock={clock} />);
    await waitFor(() => expect(screen.getByText('Forecast incomplete for the next 24 hours.', { selector: '.schedule-board__summary' })).toBeInTheDocument());
    expect(screen.getAllByText(/Forecast unknown/).length).toBeGreaterThanOrEqual(1);
  });

  it('shows validation in the composer and disables adding until the command is valid', async () => {
    const user = userEvent.setup();
    render(<SchedulePlanner gpus={[]} pools={defaultPools()} observedAt={observedAt} clock={clock} />);
    await user.click(screen.getByRole('button', { name: 'Plan a job' }));
    const dialog = await screen.findByRole('dialog', { name: 'Plan a job' });
    fireEvent.change(within(dialog).getByLabelText('Command to run'), { target: { value: 'make build' } });
    fireEvent.change(within(dialog).getByLabelText('CPU cores'), { target: { value: '0' } });
    expect(within(dialog).getAllByText('CPU cores must be greater than 0.').length).toBeGreaterThanOrEqual(1);
    expect(within(dialog).getByRole('button', { name: 'Add to plan' })).toBeDisabled();
    fireEvent.change(within(dialog).getByLabelText('CPU cores'), { target: { value: '2' } });
    expect(within(dialog).getByRole('button', { name: 'Add to plan' })).toBeEnabled();
  });

  it('previews and copies the full agent prompt including recurring instructions', async () => {
    const writeText = vi.fn<(value: string) => Promise<void>>().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
    savePlanJobs([job({ id: 'job-prompt', name: 'Nightly build', repeat: 'daily' })]);
    render(<SchedulePlanner gpus={[]} pools={defaultPools()} observedAt={observedAt} clock={clock} />);

    fireEvent.click(screen.getByRole('button', { name: 'Preview prompt' }));
    const dialog = await screen.findByRole('dialog', { name: 'Agent prompt' });
    const text = screen.getByLabelText<HTMLTextAreaElement>('Schedule prompt').value;
    expect(text).toContain('system-monitor capacity check --cpu-millis 2000 --memory-mib 8192 --duration-minutes 60 --json');
    expect(text).toContain('vrooli capacity defer');
    expect(text).toContain('Recurring jobs:');
    expect(text).toContain('--series vega-nightly-build');
    expect(text).not.toMatch(/swarminator|minimouse/);
    fireEvent.click(within(dialog).getByRole('button', { name: 'Copy prompt' }));
    await waitFor(() => { expect(writeText).toHaveBeenCalledTimes(1); });
    expect(writeText.mock.calls[0]?.[0]).toBe(text);
    expect(await screen.findByText('Copied')).toBeInTheDocument();
  });

  it('falls back to the prompt dialog when clipboard access fails', async () => {
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: vi.fn().mockRejectedValue(new Error('denied')) } });
    savePlanJobs([job({ id: 'job-fallback' })]);
    render(<SchedulePlanner gpus={[]} pools={defaultPools()} observedAt={observedAt} clock={clock} />);
    fireEvent.click(screen.getByRole('button', { name: 'Copy agent prompt' }));
    expect(await screen.findByRole('dialog', { name: 'Agent prompt' })).toBeInTheDocument();
    expect(screen.getByLabelText<HTMLTextAreaElement>('Schedule prompt').value).toContain('vrooli capacity defer');
    expect(screen.getByText(/Clipboard unavailable/)).toBeInTheDocument();
  });

  it('keeps remote preview read-only without a local handoff', () => {
    savePlanJobs([job({ id: 'job-remote' })]);
    setRemoteSubject({ node: 'mini', binding: 'mini/1/1' });
    render(<SchedulePlanner gpus={[]} pools={defaultPools()} observedAt={observedAt} clock={clock} />);
    expect(screen.getByRole('button', { name: /Edit Nightly build/ })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Copy agent prompt' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Preview prompt' })).toBeDisabled();
    expect(screen.getByText('Read-only on this machine.')).toBeInTheDocument();
    expect(screen.queryByText(/is local only/)).not.toBeInTheDocument();
  });

  it('compares the active job on a linked machine and drops stale results on binding changes', async () => {
    vi.mocked(checkRemoteJobFit).mockResolvedValueOnce(fitResponse({ fits: false, decisions: shortage, nodeId: 'mini' }));
    vi.mocked(checkRemoteJobFit).mockResolvedValueOnce(fitResponse({ fits: true, nodeId: 'mini' }));
    savePlanJobs([job({ id: 'job-compare' })]);
    const machine = { id: 'mini', name: 'Mini', online: true, heartbeat_fresh: true, dispatchable: true, status: 'online' };
    const view = (binding: string) => <SchedulePlanner gpus={[]} pools={defaultPools()} observedAt={observedAt} clock={clock}
      compareRequested={1} machines={[{ ...machine, comparison_binding: binding }]} />;
    const user = userEvent.setup();
    const { rerender } = render(view('mini/1/1'));

    const panel = await screen.findByTestId('schedule-compare');
    const select = within(panel).getByLabelText('Machine');
    expect(select).toHaveFocus();
    await user.selectOptions(select, 'mini');
    await user.click(within(panel).getByRole('button', { name: 'Check Mini' }));
    expect(await within(panel).findByText('Didn’t fit at check time')).toBeInTheDocument();
    expect(checkRemoteJobFit).toHaveBeenCalledWith('mini', 'mini/1/1', { cpuMillis: 2000, memoryMib: 8192, durationMinutes: 60 }, expect.any(AbortSignal));

    rerender(view('mini/2/1'));
    expect(within(panel).queryByText('Didn’t fit at check time')).not.toBeInTheDocument();
    await user.click(within(panel).getByRole('button', { name: 'Check Mini' }));
    expect(await within(panel).findByText('Fits at check time')).toBeInTheDocument();
  });

  it('offers rental pricing from the composer when there is no opening and links from an empty compare', async () => {
    savePlanJobs([job({ id: 'job-rent' })]);
    const onRent = vi.fn();
    const linkMachine = vi.fn();
    const user = userEvent.setup();
    render(<SchedulePlanner gpus={[]} pools={poolsWith(4)} observedAt={observedAt} clock={clock}
      onRentCompute={onRent} compareRequested={1} machines={[]} discovery="ready" linkMachine={linkMachine} />);
    expect(screen.getByText('No opening in the next 24 hours.', { selector: '.schedule-board__summary' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Edit Nightly build/ })).toHaveTextContent(/No opening in 24h/);
    await user.click(screen.getByRole('button', { name: /Edit Nightly build/ }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit job' });
    await user.click(within(dialog).getByRole('button', { name: /Review rental prices/ }));
    expect(onRent).toHaveBeenCalledWith({ cpuMillis: 2000, memoryMib: 8192, durationMinutes: 60 });
    fireEvent.keyDown(document, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await user.click(screen.getByRole('button', { name: 'Link a machine' }));
    expect(linkMachine).toHaveBeenCalledOnce();
  });

  it('surfaces a failed live check in the composer without hiding the forecast', async () => {
    vi.mocked(checkJobFit).mockRejectedValue(new Error('broker offline'));
    savePlanJobs([job({ id: 'job-fail' })]);
    const user = userEvent.setup();
    render(<SchedulePlanner gpus={[]} pools={defaultPools()} observedAt={observedAt} clock={clock} />);
    await user.click(screen.getByRole('button', { name: /Edit Nightly build/ }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit job' });
    await waitFor(() => expect(within(dialog).getByText('Check failed')).toBeInTheDocument());
    expect(within(dialog).getByText(/Live check failed: broker offline/)).toBeInTheDocument();
    expect(within(dialog).getAllByText(/Next opening Tue 15:00/).length).toBeGreaterThanOrEqual(1);
  });

  it('moves a job by dragging its time track and offers undo or confirm outside the form', async () => {
    savePlanJobs([job({ id: 'job-move', name: 'Nightly build' })]);
    const user = userEvent.setup();
    render(<SchedulePlanner gpus={[]} pools={defaultPools()} observedAt={observedAt} clock={clock} />);
    await waitFor(() => { expect(screen.getByRole('button', { name: /Edit Nightly build/ })).toHaveTextContent(/Next opening Tue 15:00/); });

    const slider = screen.getByRole('slider', { name: 'Move Nightly build time' });
    fireEvent.keyDown(slider, { key: 'ArrowRight' });
    await waitFor(() => { expect(document.querySelector('.schedule-move-bar')).toHaveTextContent('Moved Nightly build to Tue 15:15.'); });
    expect(screen.getByRole('button', { name: /Edit Nightly build/ })).toHaveTextContent(/Starts after Tue 15:15/);

    await user.click(screen.getByRole('button', { name: 'Undo' }));
    expect(document.querySelector('.schedule-move-bar')).toBeNull();
    expect(screen.getByRole('button', { name: /Edit Nightly build/ })).toHaveTextContent(/Next opening Tue 15:00/);

    fireEvent.keyDown(screen.getByRole('slider', { name: 'Move Nightly build time' }), { key: 'ArrowRight' });
    await waitFor(() => { expect(document.querySelector('.schedule-move-bar')).toHaveTextContent('Moved Nightly build to Tue 15:15.'); });
    await user.click(screen.getByRole('button', { name: 'Confirm' }));
    expect(document.querySelector('.schedule-move-bar')).toBeNull();
    expect(screen.getByRole('button', { name: /Edit Nightly build/ })).toHaveTextContent(/Starts after Tue 15:15/);
  });

  it('persists saved plan jobs between mounts', async () => {
    const user = userEvent.setup();
    const { unmount } = render(<SchedulePlanner gpus={[]} pools={defaultPools()} observedAt={observedAt} clock={clock} />);
    await user.click(screen.getByRole('button', { name: 'Plan a job' }));
    const dialog = await screen.findByRole('dialog', { name: 'Plan a job' });
    fireEvent.change(within(dialog).getByLabelText('Command to run'), { target: { value: 'npm run build' } });
    fireEvent.change(within(dialog).getByLabelText('Job name'), { target: { value: 'Nightly build' } });
    await user.click(within(dialog).getByRole('button', { name: 'Add to plan' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await waitFor(() => { expect(window.localStorage.getItem('vega.plan.schedule.v1')).toContain('npm run build'); });
    unmount();

    const userAfterMount = userEvent.setup();
    render(<SchedulePlanner gpus={[]} pools={defaultPools()} observedAt={observedAt} clock={clock} />);
    const row = screen.getByRole('button', { name: /Edit Nightly build/ });
    expect(row).toBeInTheDocument();
    await userAfterMount.click(row);
    const editDialog = await screen.findByRole('dialog', { name: 'Edit job' });
    expect(within(editDialog).getByLabelText('Command to run')).toHaveValue('npm run build');
  });

  it('tells the user when an older saved draft still needs a command', () => {
    savePlanJobs([blankJob({ id: 'old-draft', name: 'Old job' })]);
    render(<SchedulePlanner gpus={[]} pools={defaultPools()} observedAt={observedAt} clock={clock} />);
    expect(screen.getByRole('button', { name: 'Copy agent prompt' })).toBeDisabled();
    expect(screen.getByText('Finish the job first.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Edit Old job/ })).toBeInTheDocument();
  });
});
