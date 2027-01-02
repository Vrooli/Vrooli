// provider-free-exception: App is the root component and owns BrowserRouter plus all application providers.
import { createElement } from 'react';
import { Code, ConnectError, type Transport } from '@connectrpc/connect';
import { act, cleanup, configure, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createComputeClients } from '@vrooli/compute-ui';
import { createFixture } from '@vrooli/compute-ui/fixtures';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import App from './App';
import { clearLogsRouteSnapshot } from './features/logs/pages/LogsPage';
import { currentClients, queryClient } from './features/plan/client';
import { startWith } from './features/plan/start';
import { requestWithDeadline } from './shared/asyncRequest';
import { apiFetch } from './shared/api/apiFetch';
import { gate } from './shared/signIn/gate';

// Nothing has a height here, so the list draws every row.
vi.mock('react-window', () => ({
  VariableSizeList: ({ children, itemCount, onScroll, itemData }: { children: React.ComponentType<{ index: number; style: React.CSSProperties; data: unknown }>; itemCount: number; onScroll: (args: { scrollOffset: number }) => void; itemData: unknown }) => <div><button onClick={() => { onScroll({ scrollOffset: 0 }); onScroll({ scrollOffset: 20 }); }}>{'scroll'}</button>{Array.from({ length: itemCount + 1 }, (_, index) => createElement(children, { key: index, index, style: {}, data: itemData }))}</div>,
}));

// The panel loads when it is first asked for.
configure({ asyncUtilTimeout: 8000 });
vi.setConfig({ testTimeout: 30_000 });

const now = () => new Date().toISOString();
const LINE = 'the disk is nearly full';

/** This app's server as another device meets it: what only the owner may see or change needs a sign-in. */
function server({ from = 'elsewhere', session = 'signed_out', noDoor = false }: { from?: 'elsewhere' | 'here'; session?: string; noDoor?: boolean } = {}) {
  const world = { session, renews: false, acknowledged: false, calls: [] as string[] };
  const refuse = (connect: boolean) => Response.json(
    connect ? { code: 'unauthenticated', message: 'The server’s own words.' }
      : { error: { code: 'unauthorized', message: 'The server’s own words.', retryable: false, recovery: 'authenticate' } },
    { status: 401, headers: noDoor ? {} : { 'X-Vrooli-Sign-In': 'owner' } });
  const openedAt = new Date(Date.now() - 600_000).toISOString();
  const alert = () => ({
    id: 'disk', ruleId: 'disk_usage', severity: 'critical', type: 'condition', title: 'Disk usage', message: 'Disk nearly full', openedAt, updatedAt: now(),
    ...(world.acknowledged ? { ackedAt: now(), ackedBy: 'operator' } : {}),
  });
  const answers: [RegExp, 'open' | 'owner', () => unknown][] = [
    [/\/logs\/units/, 'owner', () => ({ available: true, units: ['disk.service'], generatedAt: now() })],
    [/\/logs\/boots/, 'owner', () => ({ available: true, boots: [], generatedAt: now() })],
    [/\/logs\?/, 'owner', () => ({ available: true, generatedAt: now(), entries: [{ timestamp: now(), message: LINE, realtime: 0, priority: 3, unit: 'disk.service', cursor: 'a' }] })],
    [/\/GetSettings/, 'owner', () => ({ success: true, settings: { cpuThreshold: 85 } })],
    [/\/ListAlerts/, 'owner', () => ({
      monitoringActive: true, evaluatedAt: now(), evaluationIntervalSeconds: 20, sustainSeconds: 60, alerts: [alert()],
      rules: [{ ruleId: 'disk_usage', status: 'supported', evaluatedAt: now(), warningPercent: 80 }],
    })],
    [/\/AcknowledgeAlert/, 'owner', () => { world.acknowledged = true; return { alert: alert() }; }],
    [/\/machines$/, 'owner', () => [{ id: '', name: 'Studio PC', online: true, heartbeat_fresh: true, dispatchable: true, status: 'local' }]],
    [/\/machines\/connect/, 'owner', () => ({ bridge_available: true, enrollment_available: true, pending_requests: [], presets: [] })],
  ];
  vi.stubGlobal('fetch', vi.fn<typeof fetch>((input, init) => {
    if (init?.signal?.aborted) return Promise.reject(new DOMException('left', 'AbortError'));
    const path = String(input instanceof Request ? input.url : input);
    const body = typeof init?.body === 'string' ? init.body : '';
    world.calls.push(path);
    const auth = /\/api\/v1\/auth\/(.+)/.exec(path)?.[1];
    if (auth) {
      if (noDoor) return Promise.resolve(new Response('', { status: 404 }));
      if (auth === 'session' && world.renews) world.session = 'proven';
      if (auth === 'sign-in') world.session = body.includes('right') ? 'proven' : 'signed_out';
      return Promise.resolve(Response.json({ state: world.session, ...(auth === 'sign-in' && world.session !== 'proven' ? { error: 'That isn’t it.' } : {}) }));
    }
    const found = answers.find(([matches]) => matches.test(path));
    if (!found) return Promise.resolve(Response.json({ error: 'not part of this test' }, { status: 503 }));
    if (found[1] === 'owner' && from === 'elsewhere' && world.session !== 'proven') return Promise.resolve(refuse(path.includes('/vrooli.')));
    return Promise.resolve(Response.json(found[2]()));
  }));
  return { count: (part: RegExp) => world.calls.filter(call => part.test(call)).length, world };
}

const open = (path: string) => {
  window.history.pushState({}, '', path);
  render(<App />);
  return userEvent.setup();
};
/** The panel, once it can be filled in. */
const panel = async () => {
  await screen.findByLabelText('Email');
  return screen.findByRole('dialog', { name: /^Sign in/ });
};
const pause = (ms: number) => act(async () => { await new Promise(resolve => { setTimeout(resolve, ms); }); });
const panels = () => screen.queryAllByRole('dialog', { name: /^Sign in/ });
const signIn = async (user: ReturnType<typeof userEvent.setup>) => {
  const form = within(await panel());
  await user.type(await form.findByLabelText('Email'), 'me@example.test');
  await user.type(form.getByLabelText('Password'), 'right');
  await user.click(form.getByRole('button', { name: 'Sign in' }));
  await waitFor(() => { expect(panels()).toHaveLength(0); });
};

beforeEach(() => {
  clearLogsRouteSnapshot();
  queryClient.clear();
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn(), addListener: vi.fn(), removeListener: vi.fn() }));
});
afterEach(async () => {
  cleanup();
  startWith(undefined);
  // A panel that goes takes its own step in the browser's history back.
  await pause(50);
  // Each test meets the sign-in for the first time.
  act(() => { gate.signedIn(); });
  vi.unstubAllGlobals();
});

describe('signing in from another device', () => {
  it('asks once on Logs, and then shows the logs without another press', async () => {
    const { count } = server();
    const user = open('/logs');
    expect(within(await panel()).getByRole('heading', { name: 'Sign in to see this' })).toBeInTheDocument();
    expect(screen.queryByText(/0 entries/)).not.toBeInTheDocument();
    // Several calls were refused by now: the entries, the units, the boots and the app's own.
    expect(count(/\/logs/)).toBeGreaterThan(2);
    expect(panels()).toHaveLength(1);
    expect(screen.queryByText(LINE)).not.toBeInTheDocument();
    await signIn(user);
    expect(await screen.findByText(LINE)).toBeInTheDocument();
    expect(screen.queryByText('Sign in to see this')).not.toBeInTheDocument();
  });

  it('leaves the page usable when the panel is closed, and says what is missing', async () => {
    server();
    const user = open('/logs');
    await user.click(within(await panel()).getByRole('button', { name: 'Close' }));
    await waitFor(() => { expect(panels()).toHaveLength(0); });
    expect(screen.getByRole('heading', { name: 'Logs' })).toBeInTheDocument();
    expect(screen.getByText('Sign in to see this')).toBeInTheDocument();
    // A new question is refused too, and doesn't bring the panel back by itself.
    await user.click(screen.getByRole('button', { name: /refresh/i }));
    await pause(200);
    expect(panels()).toHaveLength(0);
    await user.click(screen.getByRole('button', { name: 'Sign in' }));
    await signIn(user);
    expect(await screen.findByText(LINE)).toBeInTheDocument();
  });

  it('keeps what was asked for after a wrong password', async () => {
    server();
    const user = open('/logs');
    const form = within(await panel());
    await user.type(await form.findByLabelText('Email'), 'me@example.test');
    await user.type(form.getByLabelText('Password'), 'wrong');
    await user.click(form.getByRole('button', { name: 'Sign in' }));
    expect(await form.findByText('That isn’t it.')).toBeInTheDocument();
    await user.type(form.getByLabelText('Password'), 'right');
    await user.click(form.getByRole('button', { name: 'Sign in' }));
    expect(await screen.findByText(LINE)).toBeInTheDocument();
  });

  it('changes an alert only after a new press', async () => {
    const { world, count } = server();
    // The sign-in ends while the alert is on the page.
    world.session = 'proven';
    const user = open('/incidents');
    await user.click(await screen.findByRole('button', { name: 'Acknowledge' }));
    world.session = 'signed_out';
    await user.click(screen.getByRole('button', { name: 'Confirm acknowledgment' }));
    expect(await screen.findByRole('dialog', { name: 'Sign in to change this' })).toBeInTheDocument();
    await signIn(user);
    expect(world.acknowledged).toBe(false);
    expect(count(/AcknowledgeAlert/)).toBe(1);
    await user.click(screen.getByRole('button', { name: 'Confirm acknowledgment' }));
    await waitFor(() => { expect(world.acknowledged).toBe(true); });
    expect(count(/AcknowledgeAlert/)).toBe(2);
  });

  it('opens over the settings, and Escape closes only the sign-in', async () => {
    server();
    const user = open('/workloads');
    await user.click(await screen.findByRole('button', { name: 'Open tools' }));
    await user.click(await screen.findByRole('button', { name: 'Open system settings' }));
    const dialog = await screen.findByRole('dialog', { name: /settings/i });
    const form = await panel();
    expect(form.closest('[inert]')).toBeNull();
    await user.keyboard('{Escape}');
    await waitFor(() => { expect(panels()).toHaveLength(0); });
    await pause(50);
    expect(dialog).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: 'Sign in' }));
    await signIn(user);
    expect(await within(dialog).findByRole('switch', { name: /Monitoring active/ })).toBeEnabled();
  });

  it('renews a sign-in that only ran out, without asking', async () => {
    const { world } = server();
    world.renews = true;
    open('/logs');
    expect(await screen.findByText(LINE)).toBeInTheDocument();
    expect(panels()).toHaveLength(0);
  });

  it('notices a sign-in from another tab', async () => {
    const { world } = server();
    const user = open('/logs');
    await user.click(within(await panel()).getByRole('button', { name: 'Close' }));
    world.renews = true;
    act(() => { document.dispatchEvent(new Event('visibilitychange')); });
    expect(await screen.findByText(LINE)).toBeInTheDocument();
  });

  it('keeps the figures in view on the first page, and never calls hidden alerts fine', async () => {
    server();
    const user = open('/');
    expect(await screen.findByText('Sign in to see the rest')).toBeInTheDocument();
    await pause(200);
    expect(panels()).toHaveLength(0);
    expect(screen.queryByText(/no active alerts|all clear/i)).not.toBeInTheDocument();
    expect(screen.queryByText(/checking alerts/i)).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Sign in' }));
    await signIn(user);
    expect((await screen.findAllByText(/Disk nearly full/)).length).toBeGreaterThan(0);
    expect(screen.queryByText('Sign in to see the rest')).not.toBeInTheDocument();
  });

  it('lets a new device ask to see the computers it opened', async () => {
    server();
    const user = open('/fleet');
    await signIn(user);
    expect((await screen.findAllByText('Studio PC')).length).toBeGreaterThan(0);
  });

  it('asks on the Plan page too, and fills it in afterwards', async () => {
    server();
    const fixture = await createFixture({ path: '/plan' }, { pace: 0 });
    let isRefused = true;
    const transport: Transport = {
      unary: (method, ...rest) => (isRefused && method.name === 'ListTasks' ? Promise.reject(new ConnectError('who?', Code.Unauthenticated)) : fixture.transport.unary(method, ...rest)),
      stream: (...call) => fixture.transport.stream(...call),
    };
    startWith({ ...fixture, clients: createComputeClients({ compute: transport, tasks: transport, pairing: transport, door: fixture.clients.door }) });
    const { door } = currentClients();
    const session = { challenge: '', error: '', newPassword: false, email: '', forgot: '' };
    vi.spyOn(door, 'session').mockResolvedValue({ ...session, state: 'signed_out' });
    const signedIn = vi.spyOn(door, 'signIn').mockImplementation(() => {
      isRefused = false;
      return Promise.resolve({ ...session, state: 'proven' });
    });
    const user = open('/plan');
    await panel();
    expect(screen.getByText('Sign in to see this', { selector: '.plan *' })).toBeInTheDocument();
    expect(screen.queryByText(/isn’t answering/)).not.toBeInTheDocument();
    await signIn(user);
    expect(signedIn).toHaveBeenCalledOnce();
    expect(await screen.findByText('3 running, 5 more in the next 24 hours.')).toBeInTheDocument();
    expect(screen.queryByText('Sign in to see this')).not.toBeInTheDocument();
  });

  it('forgets what a page waited for once the person leaves it', async () => {
    server();
    const user = open('/logs');
    await user.click(within(await panel()).getByRole('button', { name: 'Close' }));
    await user.click(screen.getAllByRole('link', { name: 'History' })[0] ?? document.body);
    await waitFor(() => { expect(screen.queryByText('Sign in to see this')).not.toBeInTheDocument(); });
  });

  it('doesn’t call the server slow while a person types a password', async () => {
    const { world } = server();
    const asked = requestWithDeadline(new AbortController(), signal => apiFetch('/logs/units', { signal }), 100);
    await pause(400);
    world.session = 'proven';
    gate.signedIn();
    expect(await asked).toMatchObject({ kind: 'value', value: { units: ['disk.service'] } });
  });

  it('shows the server’s own answer where there is no way to sign in', async () => {
    server({ noDoor: true });
    open('/logs');
    expect(await screen.findByText('The server’s own words.')).toBeInTheDocument();
    expect(panels()).toHaveLength(0);
  });
});

it('never asks who it is at this computer', async () => {
  const { count } = server({ from: 'here' });
  open('/logs');
  expect(await screen.findByText(LINE)).toBeInTheDocument();
  expect(count(/\/auth\//)).toBe(0);
  expect(panels()).toHaveLength(0);
});
