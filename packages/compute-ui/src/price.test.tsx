import type { Review } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import type { PanelRequest } from './context.js';
import { FilesAtEnd } from './files.js';
import { SCENES, createFixture } from './fixtures/index.js';
import type { Fixture, Scene } from './fixtures/index.js';
import { ComputerProblems } from './problems.js';
import { ComputeProvider } from './provider.js';
import { useComputers } from './queries.js';
import { EndControl } from './until.js';
import { en } from './words/en.js';

beforeEach(() => { sessionStorage.clear(); window.history.replaceState({}, ''); });
afterEach(async () => {
  cleanup();
  await waitFor(() => { expect(window.history.state).not.toHaveProperty('computePanel'); });
});

type User = ReturnType<typeof userEvent.setup>;
const press = async (user: User, name: string | RegExp) => { await user.click(await screen.findByRole('button', { name })); };
const plan = (request: Omit<Extract<PanelRequest, { kind: 'plan' }>, 'kind'>): Scene => ({ path: '/', panels: [{ kind: 'plan', ...request }] });
const GRAPHICS = '/computers/graphics';

function Graphics({ show }: { show: 'end' | 'files' | 'problems' }) {
  const computer = useComputers().data?.computers.find(one => one.id === 'graphics');
  if (!computer) return null;
  return show === 'end' ? <EndControl computer={computer} /> : show === 'files' ? <FilesAtEnd computer={computer} /> : <ComputerProblems computer={computer} />;
}

interface Case {
  scene: string | Scene;
  button: RegExp;
  on?: 'end' | 'files' | 'problems';
  before?: (user: User) => Promise<unknown>;
  server?: (fixture: Fixture) => void;
}

const CASES: Record<string, Case> = {
  'renting for a task': { scene: 'plan-rent', button: /^Rent for up to \$[\d.,]+$/ },
  'renting for a task that repeats': {
    scene: 'plan-rent', button: /^Rent for up to \$[\d.,]+ altogether$/,
    before: async user => {
      await press(user, en.plan.atTime);
      await user.selectOptions(await screen.findByLabelText(en.plan.repeat), '2');
    },
  },
  'renting for something always on': { scene: plan({ kindId: 'site', rent: true }), button: /^Rent for \$[\d.,]+ a month$/ },
  'planning on a rental that stays longer for it': { scene: 'plan-find', button: /^Plan it, up to/ },
  'approving what an agent wants to rent': { scene: 'plan-ask', button: /^Approve up to/ },
  'a later end': { scene: 'home', on: 'end', button: /^Pay up to .* more$/, before: user => press(user, en.until.later) },
  'an end when its tasks are done': { scene: { path: GRAPHICS, world: world => { const box = world.machine('graphics'); if (box) box.done = false; } }, on: 'end', button: /^End when its tasks are done, .* at most$/ },
  'keeping its files': {
    scene: { path: GRAPHICS, world: world => { const box = world.machine('graphics'); if (box) box.erases = true; } }, on: 'files', button: /^Pay up to .* more$/,
    before: async user => { await user.click(await screen.findByRole('switch')); },
  },
  'time for its files': { scene: 'files-late', on: 'problems', button: /^Give it more time, up to/ },
  'bringing one back': { scene: 'receipt-disk', button: /^Bring it back for .*, up to/ },
  'later rounds of a task': { scene: 'task-go-on', button: /^Go on, up to/ },
  'a round that was left out': { scene: 'task-skipped', button: /^Put it back, up to/ },
  'an hour more for a long task': {
    scene: { ...SCENES['scene-a-task-runs-long'], path: '/', panels: [{ kind: 'task', id: 'photos' }] }, button: /^Keep it 1 h more, up to/,
  },
  'a rental that ends before its task': {
    scene: { path: '/', world: world => { Object.assign(world.machine('graphics') ?? {}, { end: 900, last: 900, done: false }); }, panels: [{ kind: 'task', id: 'photos' }] }, button: /^Keep it on, up to .* more$/,
  },
  'another time for a task': { scene: 'task-cost', button: /^Pay up to .* more$/ },
  'starting a task now': {
    scene: { path: '/', panels: [{ kind: 'task', id: 'installers' }] }, button: /^Start now, up to/,
    // It waits for room, so it has no start yet.
    server: ({ clients, clock }) => {
      const get = clients.tasks.getTask.bind(clients.tasks);
      clients.tasks.getTask = async (...asked) => {
        const answer = await get(...asked);
        delete answer.task?.startsAt;
        return answer;
      };
      clients.tasks.findRentalChange = () => Promise.resolve({
        $typeName: 'vrooli.system_monitor.v1.tasks.FindRentalChangeResponse',
        rentalChange: { $typeName: 'vrooli.compute_manager.v1.rental.Change', computerId: 'graphics', action: { case: 'changeEnd', value: { $typeName: 'vrooli.compute_manager.v1.rental.ChangeEnd', endsAt: { $typeName: 'google.protobuf.Timestamp', seconds: BigInt(clock().getTime() / 1000 + 6 * 3600), nanos: 0 } } } },
      });
    },
  },
};

const DOLLAR = 1_000_000n;
const dollars = (micros: bigint) => (Number(micros) / 1e6).toLocaleString('en-US', { style: 'currency', currency: 'USD', minimumFractionDigits: Number(micros) % 1e6 ? 2 : 0 });

describe('a button that agrees to money names the most that can be charged', () => {
  it.each(Object.entries(CASES))('%s', async (_, { scene, button, on, before, server }) => {
    const fixture = await createFixture(scene, { pace: 0.01 });
    const { clients } = fixture;
    server?.(fixture);
    // The server binds far more than it expects, so naming the expected price can't pass.
    const seen: Review[] = [];
    const review = clients.rental.reviewChange.bind(clients.rental);
    clients.rental.reviewChange = async (...asked) => {
      const answer = await review(...asked);
      const said = answer.review;
      if (said && !(said.monthly && !said.atMost)) {
        said.atMost = { $typeName: 'vrooli.compute_manager.v1.shared.Money', currency: 'USD', micros: (said.atMost?.micros ?? 0n) + 5n * DOLLAR };
        if (said.rounds?.atMost && said.change?.action.case === 'rent') said.rounds.atMost.micros += 30n * DOLLAR;
      }
      if (said) seen.push(said);
      return answer;
    };
    render(
      <ComputeProvider clients={clients} locale="en-US" timeZone={fixture.timeZone} clock={fixture.clock} startWith={fixture.panels} go={() => undefined}>
        {on && <Graphics show={on} />}
      </ComputeProvider>,
    );
    await before?.(userEvent.setup());
    const found = await screen.findByRole('button', { name: button });
    await waitFor(() => { expect(found).toBeEnabled(); });
    const said = seen.at(-1);
    const later = said?.change?.action.case === 'rent' ? said.rounds?.atMost?.micros ?? 0n : 0n;
    const bound = said?.atMost ? said.atMost.micros + later : said?.monthly?.micros;
    expect(within(found).getByText(new RegExp(`${dollars(bound ?? 0n).replace(/[$.]/g, '\\$&')}(?![\\d.,]*\\d)`))).toBeInTheDocument();
  });
});
