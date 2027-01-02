import { create } from '@bufbuild/protobuf';
import { Code, ConnectError, type Transport } from '@connectrpc/connect';
import { cleanup, configure, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createComputeClients, type OwnerDoor } from '@vrooli/compute-ui';
import { SCENES, createFixture, type Fixture, type Scene } from '@vrooli/compute-ui/fixtures';
import { GetCapacityOverviewResponseSchema, ReconcileCapacityResponseSchema } from '@vrooli/proto-types/system-monitor/v1/capacity/capacity_pb';
import { FailureSchema, TaskState, type Task } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  fetchCapacityFootprints, fetchCapacityOverview, fetchCapacityPolicy, fetchCapacityQueue, fetchCapacityReconciliation, fetchCapacityUsage,
} from '../capacity/api';
import { expectNoA11yViolations } from '../../test-utils/a11y';
import { GiB, aheadFrom, poolUsage, queueResponse, usageResponse } from '../../test-utils/factories/capacity';
import { ComputeRoot } from './ComputeRoot';
import { currentClients, queryClient } from './client';
import { PlanPage, type PlanPageProps } from './PlanPage';
import { startWith } from './start';

vi.mock('../capacity/api', () => ({
  fetchCapacityOverview: vi.fn(), fetchCapacityReconciliation: vi.fn(), fetchCapacityUsage: vi.fn(), fetchCapacityQueue: vi.fn(),
  fetchCapacityFootprints: vi.fn(), fetchCapacityPolicy: vi.fn(), setCapacityPolicy: vi.fn(),
}));

// One computer and the panels are loaded when they are first asked for.
configure({ asyncUtilTimeout: 8000 });
vi.setConfig({ testTimeout: 30_000 });

function Address() {
  const { pathname, search } = useLocation();
  return <output data-testid="address">{pathname + search}</output>;
}

interface Open extends Partial<PlanPageProps> {
  scene?: string | Partial<Scene>;
  path?: string;
  /** Stands between the page and the services. */
  through?: (transport: Transport) => Transport;
  computeManagerURL?: string;
}

async function openPlan({ scene = {}, path = '/plan', through = one => one, computeManagerURL = 'http://compute.test/', ...props }: Open = {}): Promise<Fixture & { user: ReturnType<typeof userEvent.setup>; door: OwnerDoor }> {
  const fixture = await createFixture(typeof scene === 'string' ? SCENES[scene] : { path, ...scene }, { pace: 0 });
  const transport = through(fixture.transport);
  startWith({ ...fixture, clients: createComputeClients({ compute: transport, tasks: transport, pairing: transport, door: fixture.clients.door }) });
  const { door } = currentClients();
  render(
    <MemoryRouter initialEntries={[path]}>
      <main>
        <ComputeRoot computeManagerURL={computeManagerURL}>
          <PlanPage machineId="" machineName="" machineReady linkedIds={new Set()} {...props} />
        </ComputeRoot>
      </main>
      <Address />
    </MemoryRouter>,
  );
  return { ...fixture, door, user: userEvent.setup() };
}

/** Refuses or fails some calls, and passes the others on. */
const failing = (methods: string[], code: Code) => (transport: Transport): Transport => ({
  unary: (method, ...rest) => (methods.includes(method.name) ? Promise.reject(new ConnectError('no', code)) : transport.unary(method, ...rest)),
  stream: (...call) => transport.stream(...call),
});

const LOST = 'It may have finished, or may still be running. Running it again may do the work twice.';

/** The task that failed in the scene is one whose end nobody saw. */
const losing = (transport: Transport): Transport => ({
  unary: async (method, ...rest) => {
    const answer = await transport.unary(method, ...rest);
    const { tasks = [], task } = answer.message as { tasks?: Task[]; task?: Task };
    for (const one of [...tasks, ...(task ? [task] : [])]) {
      if (one.state === TaskState.FAILED) one.failure = create(FailureSchema, { kind: 'computer_lost', detail: LOST });
    }
    return answer;
  },
  stream: (...call) => transport.stream(...call),
});

const region = (name: string) => screen.getByRole('region', { name });
const lane = async (name: string) => {
  // The shape shown while the computers are asked for is replaced, so look in the timeline of the moment.
  const found = (await waitFor(() => within(region('Timeline')).getByRole('button', { name: new RegExp(`^${name}`) }))).closest('li');
  if (!found) throw new Error(`no lane for ${name}`);
  return within(found);
};

/** The width of a phone, or of a computer's screen. */
const onPhone = (yes: boolean) => {
  vi.stubGlobal('matchMedia', () => ({ matches: yes, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
};

beforeEach(() => {
  onPhone(false);
  queryClient.clear();
  const observed = new Date('2026-06-18T18:20:00Z');
  vi.mocked(fetchCapacityOverview).mockResolvedValue(create(GetCapacityOverviewResponseSchema, {
    success: true, sensingAvailable: true, gpus: [{ index: 0, name: 'RTX 4080', totalBytes: 16n * GiB, usedBytes: 12n * GiB }],
    claims: [{ claimId: 'speech', ownerKind: 'scenario', ownerId: 'speech', resourceKind: 'vram', amountBytes: GiB, status: 'granted', yieldWhenIdle: true }],
  }));
  vi.mocked(fetchCapacityReconciliation).mockResolvedValue(create(ReconcileCapacityResponseSchema, { success: true }));
  vi.mocked(fetchCapacityQueue).mockResolvedValue(queueResponse({}));
  vi.mocked(fetchCapacityFootprints).mockResolvedValue([]);
  vi.mocked(fetchCapacityPolicy).mockResolvedValue([]);
  vi.mocked(fetchCapacityUsage).mockResolvedValue(usageResponse({
    observedAt: observed.toISOString(), zone: 'EDT', utcOffsetSeconds: -4 * 3600,
    pools: [
      poolUsage({ pool: 'ram', resourceKind: 'ram', total: 64n * GiB, now: { used: 26n * GiB, firm: 12n * GiB, held: 0n, free: 38n * GiB }, ahead: aheadFrom(observed) }),
      poolUsage({ pool: 'vram:index-0', resourceKind: 'vram', gpuIndex: 0, total: 16n * GiB, now: { used: 12n * GiB, firm: 12n * GiB, held: 0n, free: 4n * GiB }, ahead: aheadFrom(observed) }),
    ],
  }));
});
afterEach(async () => {
  // An open panel leaves by stepping back in the browser's history, which must not reach the next test.
  cleanup();
  await waitFor(() => { expect(window.history.state ?? {}).not.toHaveProperty('computePanel'); });
  startWith(undefined);
});

describe('every computer on one timeline', () => {
  it('shows each computer with what it costs and its own tasks', async () => {
    await openPlan();
    expect(await screen.findByText('3 running, 5 more in the next 24 hours.')).toBeInTheDocument();
    expect((await lane('Studio PC')).getByRole('button', { name: /Read 900 papers.*9:00 PM to 1:00 AM/ })).toBeInTheDocument();
    expect((await lane('Studio PC')).getByText('Yours')).toBeInTheDocument();
    expect((await lane('Graphics box')).getByText('$0.92 an hour')).toBeInTheDocument();
    expect((await lane('Test runner')).getByRole('button', { name: /Website tests/ })).toBeInTheDocument();
  });

  it('says the same as a list, with the time a running task will be done', async () => {
    await openPlan();
    await screen.findByText('3 running, 5 more in the next 24 hours.');
    const list = within(region('Running and next'));
    expect(list.getByRole('button', { name: /Tag 4,000 photos.*Done about 3:40 PM.*Studio PC/ })).toBeInTheDocument();
    expect(list.getByRole('button', { name: /Website tests.*Every day/ })).toBeInTheDocument();
    expect(list.getByRole('heading', { name: 'Finished today' })).toBeInTheDocument();
  });

  it('puts a task that has no computer yet at the top, with the way to find it one', async () => {
    const { user } = await openPlan();
    const waiting = within(await screen.findByRole('list', { name: 'Needs you' }));
    expect(waiting.getByText('Train the voice model')).toBeInTheDocument();
    await user.click(waiting.getByRole('button', { name: 'Find it a computer' }));
    const panel = await screen.findByRole('dialog', { name: 'Find it a computer' });
    expect(await within(panel).findByText('Train the voice model')).toBeInTheDocument();
  });

  it('says who wants to spend, how much, and for what', async () => {
    await openPlan({ scene: 'scene-an-agent-asks-to-spend' });
    const waiting = await screen.findByRole('list', { name: 'Needs you' });
    await waitFor(() => { expect(waiting).toHaveTextContent(/Juno wants to spend \$\d/); });
    expect(waiting).toHaveTextContent('Train the voice model');
  });

  it('counts what needs the person on the bell, and opens Activity from it', async () => {
    const { user } = await openPlan();
    await user.click(await screen.findByRole('button', { name: 'Activity, 1 thing needs you' }));
    expect(await screen.findByRole('dialog', { name: 'Activity' })).toBeInTheDocument();
  });

  it('leads to Compute Manager for what is settled there', async () => {
    const opened = vi.spyOn(window, 'open').mockReturnValue(null);
    const { user } = await openPlan();
    await user.click(await screen.findByRole('button', { name: 'See how' }));
    expect(opened.mock.calls[0]?.[0]).toBe('http://compute.test/costs');
  });

  it('shows a thin day on a phone, where the list opens the tasks', async () => {
    onPhone(true);
    const { user } = await openPlan();
    expect((await lane('Studio PC')).getByRole('img', { name: /^Studio PC.*Read 900 papers, 9:00 PM to/ })).toBeInTheDocument();
    expect((await lane('Studio PC')).queryByRole('button', { name: /^Read 900 papers/ })).not.toBeInTheDocument();
    await user.click(await within(region('Running and next')).findByRole('button', { name: /Read 900 papers/ }));
    expect(await screen.findByRole('dialog', { name: 'Read 900 papers' })).toBeInTheDocument();
  });

  it.each([
    [['en-US@posix'], '1:00 PM tomorrow, for 24 hours'],
    [['en-US@posix', 'en-GB'], '13:00 tomorrow, for 24 hours'],
  ])('opens for a browser whose languages are %j', async (languages, later) => {
    vi.spyOn(navigator, 'languages', 'get').mockReturnValue(languages);
    const { user } = await openPlan();
    await lane('Studio PC');
    await user.click(screen.getByRole('button', { name: 'Later' }));
    expect(screen.getByText(later)).toBeInTheDocument();
  });

  it('says where a long graphics task could go next', async () => {
    await openPlan();
    const room = within(await screen.findByRole('region', { name: 'Room for heavy work' }));
    expect((await room.findByText('Studio PC')).closest('li')).toHaveTextContent('3:40 PM to 9:00 PM');
  });

  it('turns to another day and back, but not into the past', async () => {
    const { user } = await openPlan();
    await lane('Studio PC');
    expect(screen.getByRole('button', { name: 'Earlier' })).toBeDisabled();
    await user.click(screen.getByRole('button', { name: 'Later' }));
    expect(screen.getByText('1:00 PM tomorrow, for 24 hours')).toBeInTheDocument();
    expect((await lane('Studio PC')).getByRole('button', { name: /Nightly backup/ })).toBeInTheDocument();
    expect((await lane('Studio PC')).queryByRole('button', { name: /Tag 4,000 photos/ })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Earlier' }));
    expect(screen.getByText('Today and tonight')).toBeInTheDocument();
  });

  it('folds away computers with nothing planned when there are many', async () => {
    const { user } = await openPlan({ scene: 'scene-thirty-computers' });
    await lane('Studio PC');
    const fold = screen.getByText(/^\d+ computers with nothing planned$/);
    expect(fold.closest('details')).not.toHaveAttribute('open');
    await user.click(fold);
    expect(fold.closest('details')).toHaveAttribute('open');
  });

  it('can be used with a screen reader', async () => {
    await openPlan();
    await screen.findByText('3 running, 5 more in the next 24 hours.');
    await expectNoA11yViolations(screen.getByRole('main'));
  });
});

describe('the computer the rest of the app looks at', () => {
  it('becomes this computer when it is picked, and stays when one is picked that can’t be read', async () => {
    const onThisComputer = vi.fn();
    const { user } = await openPlan({ onThisComputer });
    await lane('Studio PC');
    const picker = screen.getByRole('combobox', { name: 'Computer' });
    await user.selectOptions(picker, 'Graphics box');
    expect(onThisComputer).not.toHaveBeenCalled();
    await user.selectOptions(picker, 'Studio PC');
    expect(onThisComputer).toHaveBeenCalledOnce();
  });
});

describe('panels beside the page', () => {
  it('looks at a computer without leaving, and gives the focus back', async () => {
    const { user } = await openPlan();
    const graphics = (await lane('Graphics box')).getByRole('button', { name: /^Graphics box/ });
    graphics.focus();
    await user.keyboard('{Enter}');
    expect(await screen.findByRole('dialog', { name: 'Graphics box' })).toBeInTheDocument();
    await user.keyboard('{Escape}');
    await waitFor(() => { expect(screen.queryByRole('dialog')).not.toBeInTheDocument(); });
    expect(graphics).toHaveFocus();
  });

  it('opens a task from the list', async () => {
    const { user } = await openPlan();
    await screen.findByText('3 running, 5 more in the next 24 hours.');
    await user.click(within(region('Running and next')).getByRole('button', { name: /Read 900 papers/ }));
    expect(await screen.findByRole('dialog', { name: 'Read 900 papers' })).toBeInTheDocument();
  });

  it('shows the price and the most it can cost before anything is rented, and then the new computer first', async () => {
    const { user, controls } = await openPlan({ scene: { panels: [{ kind: 'plan', taskId: 'voice' }] } });
    const panel = within(await screen.findByRole('dialog', { name: 'Find it a computer' }));
    await user.click(await panel.findByRole('button', { name: /Rent Graphics 24.*\$2\.99/ }));
    const most = /\$[\d.]+(?= at most)/.exec((await panel.findByText(/at most/)).textContent ?? '')?.[0];
    expect(Number(most?.slice(1))).toBeGreaterThan(2.99);
    expect(controls.calls).not.toContain('PlanTask');
    await user.click(await panel.findByRole('button', { name: `Rent for up to ${most ?? 'an unknown price'}` }));

    expect(await screen.findByText('3 running, 6 more in the next 24 hours.')).toBeInTheDocument();
    const [first] = within(region('Timeline')).getAllByRole('listitem');
    expect(first).toHaveTextContent('Graphics 24');
    expect(first).toHaveTextContent('Starting');
  });

  it('plans a task for the computer that is picked', async () => {
    const { user } = await openPlan({ path: '/plan?computer=graphics' });
    await lane('Graphics box');
    await user.click(screen.getByRole('button', { name: 'Plan a task' }));
    const panel = await screen.findByRole('dialog');
    await user.click(await within(panel).findByRole('button', { name: 'Run a chat model' }));
    expect(await within(panel).findByRole('button', { name: /^Graphics box/, pressed: true })).toBeInTheDocument();
  });
});

describe('one computer', () => {
  it('brings back its free room, the day ahead, its week and what is kept for apps', async () => {
    const { user } = await openPlan();
    await lane('MacBook');
    await user.selectOptions(screen.getByRole('combobox', { name: 'Computer' }), 'Studio PC');

    expect(await screen.findByText('1 running, 3 more in the next 24 hours.')).toBeInTheDocument();
    expect(within(region('Timeline')).queryByRole('button', { name: /^MacBook/ })).not.toBeInTheDocument();
    expect((await screen.findByText('GB free of 64')).closest('li')).toHaveTextContent('38GB free of 64');
    expect(region('Next 24 hours')).toHaveTextContent('12 GB in use');
    expect(region('When it’s usually busy')).toBeInTheDocument();
    expect(region('Kept for apps')).toHaveTextContent('Speech1 GB graphics. Gives way when needed');
    expect(screen.getByTestId('address')).toHaveTextContent('/plan?computer=studio');
  });

  it('reads the day ahead with the arrow keys, and never shows an unknown hour as free', async () => {
    const { user } = await openPlan({ path: '/plan?computer=studio' });
    const chart = await screen.findByRole('slider', { name: 'Graphics memory over the next 24 hours' });
    expect(chart).toHaveAttribute('aria-valuetext', 'Now: 12 GB in use, 4 free');
    chart.focus();
    await user.keyboard('{End}');
    expect(chart).toHaveAttribute('aria-valuetext', expect.stringMatching(/Not known$/));
  });

  it('keeps the rules, the queue and the history a press away', async () => {
    const { user } = await openPlan({ path: '/plan?computer=studio' });
    const more = await screen.findByRole('button', { name: 'Rules, queue and run history' });
    expect(more).toHaveAttribute('aria-expanded', 'false');
    await user.click(more);
    expect(more).toHaveAttribute('aria-expanded', 'true');
    expect(await screen.findByRole('button', { name: /^Policy/ })).toBeInTheDocument();
  });

  it('says so plainly for a computer whose System Monitor can’t be read, and asks it nothing', async () => {
    await openPlan({ path: '/plan?computer=macbook' });
    expect(await screen.findByText('System Monitor on MacBook can’t be read from here, so there is no forecast or history to show.')).toBeInTheDocument();
    expect(fetchCapacityUsage).not.toHaveBeenCalled();
    expect(screen.queryByRole('region', { name: 'Next 24 hours' })).not.toBeInTheDocument();
  });

  it('turns the whole app to another computer whose System Monitor can be asked', async () => {
    const { user } = await openPlan({ linkedIds: new Set(['node-graphics']) });
    await lane('Graphics box');
    await user.selectOptions(screen.getByRole('combobox', { name: 'Computer' }), 'Graphics box');
    expect(screen.getByTestId('address')).toHaveTextContent('/plan?machine=node-graphics');
  });

  it('says when this computer’s readings couldn’t be read, and shows no figures for them', async () => {
    vi.mocked(fetchCapacityOverview).mockRejectedValue(new Error('It didn’t answer.'));
    vi.mocked(fetchCapacityUsage).mockRejectedValue(new Error('It didn’t answer.'));
    await openPlan({ path: '/plan?computer=studio' });
    expect(await screen.findByText(/This computer’s readings couldn’t be read\./)).toBeInTheDocument();
    expect(screen.queryByText(/GB free of/)).not.toBeInTheDocument();
    expect(region('Kept for apps')).toHaveTextContent('This couldn’t be read.');
  });

  it('offers the way back from an address with a computer that has gone', async () => {
    const { user } = await openPlan({ path: '/plan?computer=gone' });
    expect(await screen.findByText('That computer isn’t in the list any more.')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Show all computers' }));
    expect(await lane('Studio PC')).toBeTruthy();
  });
});

describe('when something doesn’t answer', () => {
  it('still shows the tasks when Compute Manager is down, and says what is missing', async () => {
    await openPlan({ through: failing(['ListComputers'], Code.Unavailable) });
    expect(await screen.findByText(/Compute Manager isn’t answering, so your computers can’t be shown\./)).toBeInTheDocument();
    expect(within(region('Running and next')).getByRole('button', { name: /Tag 4,000 photos/ })).toBeInTheDocument();
  });

  it('doesn’t call it quiet when the tasks can’t be read', async () => {
    await openPlan({ through: failing(['ListTasks'], Code.Unavailable) });
    expect(await screen.findByText(/System Monitor isn’t answering, so what is planned isn’t known\./)).toBeInTheDocument();
    expect(region('Running and next')).toHaveTextContent('Not known just now.');
    expect(screen.queryByText(/Nothing is running/)).not.toBeInTheDocument();
    expect(screen.queryByText(/0 running/)).not.toBeInTheDocument();
  });

  it('shows a computer that has gone quiet as not answering, without old readings', async () => {
    await openPlan({ scene: 'scene-a-computer-stops-answering' });
    expect((await lane('Test runner')).getByText('Not answering')).toBeInTheDocument();
  });
});

describe('a task we lost track of', () => {
  const open = () => openPlan({ scene: { ...SCENES['scene-a-task-runs-out-of-memory'], path: '/plan', panels: [] }, through: losing });

  it('is something to look at, and no failure', async () => {
    const { user } = await open();
    const strip = within(await screen.findByRole('list', { name: 'Needs you' }));
    const row = (await strip.findByText('We lost track of it')).closest('li');
    expect(row).toHaveTextContent(/Tag 4,000 photos/);
    expect(row).not.toHaveTextContent(/failed|stopped/i);
    // What can wait isn't counted.
    await user.click(screen.getByRole('button', { name: 'Activity, 1 thing needs you' }));
    const activity = await screen.findByRole('dialog', { name: 'Activity' });
    expect(await within(activity).findByText('We lost track of Tag 4,000 photos')).toBeInTheDocument();
    expect(activity).not.toHaveTextContent(/failed/i);
  });

  it('says that the work may be done twice, before it is run again', async () => {
    const { user } = await open();
    await user.click(await within(region('Running and next')).findByRole('button', { name: /Tag 4,000 photos.*We lost track of it/ }));
    const panel = await screen.findByRole('dialog', { name: 'Tag 4,000 photos' });
    expect(within(panel).getByText(LOST)).toBeInTheDocument();
    expect(within(panel).getByRole('button', { name: 'Run it again' })).toBeInTheDocument();
    expect(panel).not.toHaveTextContent(/failed/i);
  });
});

describe('a price that is no longer good', () => {
  it('rents nothing on that press, and asks the person to look and press again', async () => {
    const { user, controls } = await openPlan({ scene: { panels: [{ kind: 'plan', taskId: 'voice' }] } });
    const panel = within(await screen.findByRole('dialog', { name: 'Find it a computer' }));
    await user.click(await panel.findByRole('button', { name: /Rent Graphics 24.*\$2\.99/ }));
    const rent = await panel.findByRole('button', { name: /^Rent for up to \$3\.68$/ });
    controls.turnDownNextPress();
    await user.click(rent);
    await user.click(await panel.findByRole('button', { name: 'Look again' }));
    expect(within(region('Timeline')).queryByText('Graphics 24')).not.toBeInTheDocument();
    await user.click(await panel.findByRole('button', { name: /^Rent for up to \$3\.68$/ }));
    await waitFor(() => { expect(within(region('Timeline')).getAllByText('Graphics 24')).toHaveLength(1); });
  });
});

describe('signing in', () => {
  it.each([['nobody is signed in', Code.Unauthenticated], ['someone else is signed in', Code.PermissionDenied]])('is what the page asks for when %s, and nothing is called silent', async (_, code) => {
    await openPlan({ through: failing(['ListComputers', 'ListTasks'], code) });
    expect(await screen.findByText('Sign in to see this')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Sign in' })).toBeEnabled();
    expect(screen.queryByText(/answer/)).not.toBeInTheDocument();
  });

  const session = { challenge: '', error: '', newPassword: false, email: '', forgot: '' };

  it('comes before a rental, with its price already shown, and nothing is rented until then', async () => {
    const { user, door, controls } = await openPlan({ scene: { panels: [{ kind: 'plan', taskId: 'voice' }] } });
    vi.spyOn(door, 'session').mockResolvedValue({ ...session, state: 'signed_out' });
    const panel = within(await screen.findByRole('dialog', { name: 'Find it a computer' }));
    await user.click(await panel.findByRole('button', { name: /Rent Graphics 24.*\$2\.99/ }));
    await user.click(await panel.findByRole('button', { name: 'Sign in to rent' }));
    expect(await screen.findByLabelText('Password')).toBeInTheDocument();
    expect(controls.calls).not.toContain('UpdateTask');
    expect(controls.calls).not.toContain('PlanTask');
  });
});

describe('Compute Manager’s own pages', () => {
  it('open beside this one', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null);
    const { user } = await openPlan();
    await user.click(await screen.findByRole('button', { name: 'Open Compute Manager' }));
    expect(open).toHaveBeenCalledWith('http://compute.test/', '_blank', 'noopener');
  });

  it('say so when it isn’t running', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null);
    const { user } = await openPlan({ computeManagerURL: '' });
    await user.click(await screen.findByRole('button', { name: 'Open Compute Manager' }));
    expect(await screen.findByText('Compute Manager isn’t running, so its pages can’t open.')).toBeInTheDocument();
    expect(open).not.toHaveBeenCalled();
  });
});
