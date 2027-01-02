import { create } from '@bufbuild/protobuf';
import { ConsequenceSchema, OfferSchema, Stock } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import axe from 'axe-core';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { PanelRequest } from './context.js';
import { useCompute } from './context.js';
import { EndControl } from './until.js';
import { SCENES, createFixture } from './fixtures/index.js';
import type { Fixture, Scene } from './fixtures/index.js';
import { NOW } from './fixtures/world.js';
import { ComputeProvider } from './provider.js';
import { FilesAtEnd } from './files.js';
import { OfferList } from './offers.js';
import { useComputers, useOffers } from './queries.js';
import { ar } from './words/ar.js';
import { en } from './words/en.js';
import { ja } from './words/ja.js';

const FAST = 0.01;

beforeEach(() => {
  sessionStorage.clear();
  window.history.replaceState({}, '');
});
// A closing panel takes its own history entry back, which lands a moment later.
afterEach(async () => {
  cleanup();
  await waitFor(() => { expect(window.history.state).not.toHaveProperty('computePanel'); });
});

function Opener({ panel }: { panel: PanelRequest }) {
  const { open } = useCompute();
  return <button type="button" onClick={() => { open(panel); }}>open the panel</button>;
}

function Until({ id }: { id: string }) {
  const computer = useComputers().data?.computers.find(c => c.id === id);
  return computer ? <EndControl computer={computer} /> : null;
}

async function show(scene: string | Scene, children: React.ReactNode = null, locale = 'en-US'): Promise<Fixture & { user: ReturnType<typeof userEvent.setup> }> {
  const fixture = await createFixture(scene, { pace: FAST });
  render(
    <ComputeProvider clients={fixture.clients} locale={locale} timeZone={fixture.timeZone} clock={fixture.clock} startWith={fixture.panels} go={() => undefined}>
      {children}
    </ComputeProvider>,
  );
  return { ...fixture, user: userEvent.setup() };
}

async function signIn(user: ReturnType<typeof userEvent.setup>) {
  await user.type(await screen.findByLabelText(en.door.email), 'you@example.com');
  await user.type(screen.getByLabelText(en.door.password), 'open{Enter}');
  await waitFor(() => { expect(screen.queryByLabelText(en.door.password)).not.toBeInTheDocument(); });
}

const button = (name: string | RegExp) => screen.findByRole('button', { name });
const applied = (fixture: Fixture) => fixture.controls.calls.filter(call => call === 'ApplyChange').length;

describe('a panel', () => {
  it('takes the focus, closes with Escape and gives the focus back', async () => {
    const { user } = await show('home', <Opener panel={{ kind: 'plan' }} />);
    const opener = screen.getByRole('button', { name: 'open the panel' });
    await user.click(opener);
    const panel = await screen.findByRole('dialog', { name: en.plan.title });
    expect(panel).toContainElement(document.activeElement as HTMLElement);
    await user.keyboard('{Escape}');
    await waitFor(() => { expect(screen.queryByRole('dialog')).not.toBeInTheDocument(); });
    expect(opener).toHaveFocus();
  });

  it('closes when the person goes back', async () => {
    const { user } = await show('home', <Opener panel={{ kind: 'connect' }} />);
    await user.click(screen.getByRole('button', { name: 'open the panel' }));
    await screen.findByRole('dialog');
    act(() => { window.dispatchEvent(new PopStateEvent('popstate')); });
    await waitFor(() => { expect(screen.queryByRole('dialog')).not.toBeInTheDocument(); });
  });
});

describe('planning', () => {
  it('takes a free plan back with Undo', async () => {
    const fixture = await show('plan');
    const tasks = async () => (await fixture.clients.tasks.listTasks({})).tasks.map(task => task.id).sort();
    const before = await tasks();
    await fixture.user.click(await button(en.plan.planOn('Studio PC')));
    const undo = await button(en.common.undo);
    expect(await tasks()).toHaveLength(before.length + 1);
    await fixture.user.click(undo);
    await waitFor(async () => { expect(await tasks()).toEqual(before); });
  });

  it('never chooses to rent for someone whose computers are only short of memory for a moment', async () => {
    const { user } = await show('plan-held');
    expect(await screen.findByText(/short of memory right now, so nothing new starts there/, { selector: '[role=status] *' })).toBeInTheDocument();
    expect(await button(en.plan.chooseWhere)).toBeDisabled();
    const offers = within(screen.getByRole('dialog')).getAllByRole('button').filter(one => one.classList.contains('vc-opt'));
    expect(offers.length).toBeGreaterThan(0);
    for (const offer of offers) expect(offer).toHaveAttribute('aria-pressed', 'false');
    await user.click(offers[0] ?? document.body);
    expect(await button(/^Rent for up to/)).toBeEnabled();
  });

  it('has one way to type a command, and waits until one is typed', async () => {
    const { user } = await show('plan');
    await user.click(await button(en.plan.somethingElse));
    expect(await screen.findByLabelText(en.plan.command)).toBeInTheDocument();
    const go = within(screen.getByRole('dialog')).getAllByRole('button').at(-1);
    expect(go).toBeDisabled();
    await user.type(screen.getByLabelText(en.plan.command), 'make report');
    await waitFor(() => { expect(within(screen.getByRole('dialog')).getAllByRole('button').at(-1)).toBeEnabled(); });
  });
});

describe('ending a rental', () => {
  it('says what stops being paid and what happens to its plans before anything is agreed', async () => {
    const fixture = await show('end-month');
    await screen.findByText(/You stop paying \$48 a month/);
    const panel = screen.getByRole('dialog');
    expect(within(panel).getByText('Website tests')).toBeInTheDocument();
    expect(within(panel).getByText('Moves to Studio PC, 6:00 PM')).toBeInTheDocument();
    expect(applied(fixture)).toBe(0);
  });

  it('won’t take a website offline until the person says so', async () => {
    const { user } = await show('end-site');
    const end = await button(en.end.copyThenEnd);
    expect(end).toBeDisabled();
    await user.click(screen.getByRole('switch', { name: new RegExp(en.end.takeOffline) }));
    await waitFor(() => { expect(end).toBeEnabled(); });
  });

  it('is sent once, and followed until the provider confirms it', async () => {
    const fixture = await show('end-month');
    await fixture.user.dblClick(await button(en.end.copyThenEnd));
    expect(await screen.findByText(en.end.didEnd('Test runner'))).toBeInTheDocument();
    expect(applied(fixture)).toBe(1);
  });

  it('offers to open the account when it is set to look only', async () => {
    const fixture = await show('end-park');
    expect(await button(en.gate.allowChanges('Polar'))).toBeInTheDocument();
    expect(applied(fixture)).toBe(0);
  });
});

describe('a lost answer', () => {
  it('finds out what happened, and never asks twice', async () => {
    const fixture = await show('end-month');
    const end = await button(en.end.copyThenEnd);
    fixture.controls.loseNextAnswer();
    await fixture.user.click(end);
    expect(await screen.findByText(en.change.unsure)).toBeInTheDocument();
    expect(await screen.findByText(en.end.didEnd('Test runner'), undefined, { timeout: 4000 })).toBeInTheDocument();
    expect(applied(fixture)).toBe(1);
  });

  it('is looked up after a reload', async () => {
    const { clients } = await createFixture('home');
    const { review } = await clients.rental.reviewChange({ change: { computerId: 'tests', action: { case: 'endNow', value: {} } } });
    sessionStorage.setItem('compute.presses', JSON.stringify([{ subject: 'endNow:tests', key: 'press-1', at: Date.now() }]));
    await clients.rental.applyChange({ digest: review?.digest ?? '', idempotencyKey: 'press-1' });
    render(<ComputeProvider clients={clients} locale="en-US" go={() => undefined}>{null}</ComputeProvider>);
    expect(await screen.findByText(en.change.went)).toBeInTheDocument();
    expect(sessionStorage.getItem('compute.presses')).toBeNull();
  });
});

describe('moving the end', () => {
  it('shows the new price first, and pays only when that is pressed', async () => {
    const fixture = await show('home', <Until id="graphics" />);
    await fixture.user.click(await button(en.until.later));
    const pay = await button(/^Pay up to \$[\d.]+ more$/);
    expect(applied(fixture)).toBe(0);
    await fixture.user.click(pay);
    await waitFor(() => { expect(applied(fixture)).toBe(1); });
  });

  it('doesn’t claim the new time when an earlier press turns out to have gone through', async () => {
    const fixture = await show('home', <Until id="graphics" />);
    const { review } = await fixture.clients.rental.reviewChange({ change: { computerId: 'graphics', action: { case: 'changeEnd', value: { endsAt: { seconds: BigInt(fixture.clock().getTime() / 1000 + 4 * 3600), nanos: 0 } } } } });
    await fixture.clients.rental.applyChange({ digest: review?.digest ?? '', idempotencyKey: 'before' });
    fixture.controls.calls.length = 0;
    await button(en.until.later);
    sessionStorage.setItem('compute.presses', JSON.stringify([{ subject: 'changeEnd:graphics', key: 'before', at: Date.now() }]));
    await fixture.user.click(await button(en.until.later));
    await fixture.user.click(await button(/^(Pay|End sooner|Change the end)/));
    expect(await screen.findByText(en.change.earlier)).toBeInTheDocument();
    expect(applied(fixture)).toBe(0);
  });
});

describe('planning', () => {
  it('starts on the cheapest place that fits, and says it’s free', async () => {
    await show('plan');
    const own = await button(/Studio PC.*Free/);
    expect(own).toHaveAttribute('aria-pressed', 'true');
    expect(await button(en.plan.planOn('Studio PC'))).toBeEnabled();
  });

  it('shows the most a rental can cost before it is rented', async () => {
    await show('plan-rent');
    expect(await screen.findByText(/^About \$1\.22, \$1\.49 at most\./)).toBeInTheDocument();
    expect(screen.getByText(en.change.endsWithoutTasks('10 min'))).toBeInTheDocument();
    expect(await button(en.plan.rentFor('$1.49'))).toBeEnabled();
  });

  it('stops at the monthly limit', async () => {
    await show('plan-over');
    expect(await screen.findByText(/This could pass your \$130 monthly limit/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /^Rent for up to/ })).toBeDisabled();
  });

  it('leaves a task where it is until the person picks another place', async () => {
    const fixture = await show({ path: '/', panels: [{ kind: 'plan', taskId: 'papers' }] });
    const keep = await button(en.plan.keepHere);
    expect(await button(/It’s here now/)).toHaveAttribute('aria-pressed', 'true');
    await fixture.user.click(keep);
    await waitFor(() => { expect(screen.queryByRole('dialog')).not.toBeInTheDocument(); });
    expect(fixture.controls.calls).not.toContain('UpdateTask');
  });

  it('chooses something that costs money only when nothing else fits, and says the price', async () => {
    await show('plan-find');
    expect(await button(/up to \$\d/)).toBeEnabled();
    expect(screen.queryByRole('button', { name: /Free$/ })).not.toBeInTheDocument();
  });

  it('lets a person say no to an agent', async () => {
    const { user } = await show('plan-ask');
    await user.click(await button(en.plan.sayNo));
    expect(await screen.findByText(en.plan.saidNo('Juno'))).toBeInTheDocument();
  });

  it('never passes another time off as what the agent asked for', async () => {
    const { user, controls } = await show('plan-ask');
    await user.click(await button(en.plan.night));
    await user.click(await button(new RegExp(`^${en.plan.rentName('Graphics 24')}`)));
    await waitFor(async () => { expect(await button(/^Approve/)).toBeEnabled(); });
    await user.click(await button(/^Approve/));
    await waitFor(() => { expect(controls.calls).toContain('UpdateTask'); });
    expect(controls.calls).not.toContain('AnswerRequest');
  });
});

describe('ending a rental', () => {
  it('that has not joined yet is possible, and says that its files are lost', async () => {
    const { user, controls } = await show('end-joining');
    expect(await screen.findByText(`${en.why.files_cannot_copy} It has not joined yet.`)).toBeInTheDocument();
    expect(screen.getByText(en.end.filesErasedForGood)).toBeInTheDocument();
    await user.click(await button(en.end.eraseAndEnd));
    await waitFor(() => { expect(screen.queryByRole('dialog')).not.toBeInTheDocument(); });
    expect(controls.calls).toContain('ApplyChange');
  });

  it('names what stays at the provider, with its price where that is known', async () => {
    await show('end-disk');
    expect(await screen.findByText(en.change.staysYoursFor('Photos', '$4'))).toBeInTheDocument();
    expect(screen.getByText(en.change.staysYours('203.0.113.9'))).toBeInTheDocument();
  });

  it('is never offered when the server would refuse it', async () => {
    await show({ path: '/', world: w => { const m = w.machine('graphics'); if (m) m.state = 'ending'; }, panels: [{ kind: 'end', computerId: 'graphics' }] });
    expect(await screen.findByText(en.why.ending)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: en.end.eraseAndEnd })).not.toBeInTheDocument();
  });

  it('that is parked says of every task that it stays, and which one could miss its time', async () => {
    const world: Scene['world'] = w => {
      const [runs, plans] = w.jobs.filter(j => !j.always);
      Object.assign(runs ?? {}, { on: 'staging', start: NOW - 30, dur: 120, over: undefined, repeats: '' });
      Object.assign(plans ?? {}, { on: 'staging', start: NOW + 300, dur: 60, over: undefined, repeats: '' });
    };
    const itself = { kind: 'task_may_repeat', subject: 'Nightly backup', subjectId: 'queue:9' };
    const { user, clients } = await show({ path: '/', world, panels: [{ kind: 'end', computerId: 'staging', park: true }] });
    const look = clients.rental.reviewChange.bind(clients.rental);
    vi.spyOn(clients.rental, 'reviewChange').mockImplementation(async (...asked) => {
      const answer = await look(...asked);
      answer.review?.consequences.push(create(ConsequenceSchema, itself));
      return answer;
    });
    await user.click(await button(en.end.stopNow(1)));
    expect(await screen.findByText(en.end.startsOverBack(1))).toBeInTheDocument();
    expect(screen.getByText(/If this computer isn’t back by then, it starts once it is/)).toBeInTheDocument();
    expect(screen.getByText('Nightly backup').closest('li')).toHaveTextContent(en.end.mayRepeat);
    await user.click(await button(en.end.finish(1, '1 h 30 min')));
    expect(await screen.findByText(en.end.finishesFirst)).toBeInTheDocument();
  });

  it('that no task can be on says so when it is parked', async () => {
    const fixture = await createFixture('end-park', { pace: FAST });
    const look = fixture.clients.rental.reviewChange.bind(fixture.clients.rental);
    vi.spyOn(fixture.clients.rental, 'reviewChange').mockImplementation(async (...asked) => {
      const answer = await look(...asked);
      answer.review?.consequences.push(create(ConsequenceSchema, { kind: 'no_tasks' }));
      return answer;
    });
    render(<ComputeProvider clients={fixture.clients} locale="en-US" timeZone={fixture.timeZone} clock={fixture.clock} startWith={fixture.panels} go={() => undefined}>{null}</ComputeProvider>);
    expect(await screen.findByText(en.end.noTasks)).toBeInTheDocument();
    expect(screen.queryByText(en.end.tasksUnknown)).not.toBeInTheDocument();
  });
});

describe('a receipt', () => {
  it('never says that a task ran on a rental that could not take it', async () => {
    const fixture = await createFixture('receipt', { pace: FAST });
    const read = fixture.clients.rental.getReceipt.bind(fixture.clients.rental);
    let titles: string[] = [];
    vi.spyOn(fixture.clients.rental, 'getReceipt').mockImplementation(async (...asked) => {
      const answer = await read(...asked);
      if (answer.receipt) Object.assign(answer.receipt, { endedBy: 'cannot_take_tasks', taskTitles: ['Render'] });
      titles = answer.receipt?.taskTitles ?? [];
      return answer;
    });
    render(<ComputeProvider clients={fixture.clients} locale="en-US" timeZone={fixture.timeZone} clock={fixture.clock} startWith={fixture.panels} go={() => undefined}>{null}</ComputeProvider>);
    expect(await screen.findByText(en.receipt.taskNever)).toBeInTheDocument();
    expect(titles).toEqual(['Render']);
    expect(screen.queryByText(en.receipt.taskDone)).not.toBeInTheDocument();
  });
});

describe('a computer of your own', () => {
  it('is never asked to go while something needs it, and says what', async () => {
    const { controls } = await show('end-own-busy');
    expect(await screen.findByText('Read 900 papers')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: en.end.removeIt })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: en.alert.awayDo })).toBeEnabled();
    expect(controls.calls).not.toContain('RemoveComputer');
  });

  it('stays while nobody can say what is on it', async () => {
    await show('end-own-unknown');
    expect(await screen.findByText(new RegExp(en.end.removeUnknown))).toBeInTheDocument();
    expect(await button(en.end.removeIt)).toBeDisabled();
  });
});

describe('connecting a computer', () => {
  it.each([['full control', false, ['*']], ['only a look, when that was chosen', true, ['readings.read']]] as const)('gives this one %s', async (_, press, scopes) => {
    const { clients, user } = await show('link-words');
    const approve = vi.spyOn(clients.pairing, 'approvePairing');
    if (press) await user.click(await screen.findByRole('switch', { name: en.connect.canRun }));
    await user.click(await button(en.connect.yes));
    await waitFor(() => { expect(approve).toHaveBeenCalledWith(expect.objectContaining({ scopes })); });
  });

  it('adds nothing when the words don’t match', async () => {
    const { user } = await show('link-words');
    expect(await screen.findByText('amber')).toBeInTheDocument();
    await user.click(await button(en.connect.no));
    expect(await screen.findByText(en.connect.nothingAdded)).toBeInTheDocument();
  });
});

describe('a rental that won’t end', () => {
  it('says it still costs money and tries again when asked', async () => {
    const { user } = await show('stuck');
    expect(await screen.findByText(/\$0\.92 an hour keeps adding up/)).toBeInTheDocument();
    await user.click(await button(en.stuck.tryNow));
    expect(await screen.findByText(en.stuck.didTry('Harbor'))).toBeInTheDocument();
  });
});

describe('every panel', () => {
  const withPanels = Object.entries(SCENES).filter(([, scene]) => scene.panels?.some(panel => panel.kind !== 'app')).map(([name]) => name);

  it.each(withPanels)('%s has no accessibility faults', async name => {
    await show(name);
    const panel = await screen.findByRole('dialog');
    await waitFor(() => { expect(within(panel).queryByText(en.common.loading)).not.toBeInTheDocument(); });
    // jsdom has no layout, so colours are checked on the pictures instead.
    const { violations } = await axe.run(panel, { rules: { 'color-contrast': { enabled: false } } });
    expect(violations.map(v => `${v.id}: ${v.nodes.map(n => n.html).join(' ')}`)).toEqual([]);
  });

  it.each([['ja', ja], ['ar', ar]] as const)('speaks %s', async (locale, words) => {
    await show('end-month', null, locale);
    expect(await screen.findByRole('dialog', { name: words.end.title('Test runner') })).toBeInTheDocument();
    expect(await button(words.end.copyThenEnd)).toBeInTheDocument();
  });
});

describe('a task that rents a computer each time', () => {
  it('shows every later round before a person agrees to it', async () => {
    const { clients } = await createFixture('home');
    const { placements } = await clients.tasks.findPlaces({
      includeOffers: true,
      spec: { title: 'Restyle', need: { cores: 4, memoryBytes: 16n * 1024n ** 3n, gpuMemoryBytes: 16n * 1024n ** 3n, expected: { seconds: 5400n } }, repeat: { rule: 1, timeZone: 'America/New_York' } },
    });
    const change = placements.find(p => p.offer)?.rentalChange;
    const { review } = await clients.rental.reviewChange({ change });
    expect(review?.rounds?.at.length).toBeGreaterThan(1);
    expect(review?.rounds?.atMost?.micros).toBe((review?.rounds?.atMostEach?.micros ?? 0n) * BigInt(review?.rounds?.at.length ?? 0));
  });

  it('goes on next month only after a yes to its price', async () => {
    const fixture = await show('task-go-on');
    expect(await screen.findByText(en.task.goOnIn('July'))).toBeInTheDocument();
    expect(await screen.findByText(/^A computer is rented for it 3 times, for \$[\d.]+ at most each time\.$/)).toBeInTheDocument();
    expect(applied(fixture)).toBe(0);
    await fixture.user.click(await button(/^Go on, up to \$[\d.]+$/));
    expect(await screen.findByText(en.task.didGoOn('Restyle new photos'))).toBeInTheDocument();
    expect(applied(fixture)).toBe(1);
  });

  it('says what a skipped round costs before it is put back', async () => {
    const fixture = await show('task-skipped');
    await fixture.user.click(await button(/^Put it back, up to \$[\d.]+$/));
    expect(await screen.findByText(/^Restyle new photos runs .* after all$/)).toBeInTheDocument();
    const { task } = await fixture.clients.tasks.getTask({ id: 'restyle' });
    expect(task?.spec?.repeat?.skipped).toHaveLength(0);
  });

  it('offers no undo for a skip that would cost money to take back', async () => {
    const { user } = await show('task-skipped');
    await user.click(await button(en.task.skip));
    expect(await screen.findByText(/^Skipped\. Next is/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: en.common.undo })).not.toBeInTheDocument();
  });

  it('takes a free skip back', async () => {
    const { user, clients } = await show('task-every');
    await user.click(await button(en.task.skip));
    await user.click(await button(en.common.undo));
    await waitFor(async () => { expect((await clients.tasks.getTask({ id: 'backup' })).task?.spec?.repeat?.skipped).toHaveLength(0); });
  });
});

describe('a computer that may have been here before', () => {
  it('joins only once the person says which it is', async () => {
    const { user, clients } = await show('link-again');
    const yes = await button(en.connect.yes);
    expect(yes).toBeDisabled();
    await user.click(await button(new RegExp(en.connect.same('MacBook'))));
    await user.click(yes);
    expect(await screen.findByText(en.connect.isBack('MacBook'))).toBeInTheDocument();
    const { computers } = await clients.computers.listComputers({});
    expect(computers.some(c => c.name === 'Office Mac mini')).toBe(false);
  });

  it('joins as a new one when the person says so', async () => {
    const { user, clients } = await show('link-again');
    await user.click(await button(new RegExp(en.connect.another)));
    await user.click(await button(en.connect.yes));
    expect(await screen.findByText(en.connect.connected('Office Mac mini'))).toBeInTheDocument();
    expect((await clients.computers.listComputers({})).computers.some(c => c.name === 'MacBook')).toBe(true);
  });
});

function Offer({ id }: { id: string }) {
  const offers = useOffers({ duration: { seconds: 10_800n } }).data?.offers ?? [];
  return <OfferList offers={offers} keep={false} durationMs={10_800_000} openId={id} onOpen={() => undefined} />;
}

function Files({ id }: { id: string }) {
  const computer = useComputers().data?.computers.find(c => c.id === id);
  return computer ? <FilesAtEnd computer={computer} /> : null;
}

describe('an offer’s row', () => {
  const row = async (name: string) => {
    const offer = create(OfferSchema, {
      id: 'hetzner/nbg1/cpx41', providerName: 'Hetzner', regionName: 'Nuremberg, Germany', size: 'cpx41', name,
      stock: Stock.AVAILABLE, hardware: { cores: 8, memoryBytes: 16n * 1024n ** 3n },
    });
    const { clients } = await createFixture('home');
    render(
      <ComputeProvider clients={clients} locale="en" go={() => undefined}>
        <OfferList offers={[offer]} keep={false} durationMs={10_800_000} openId={undefined} onOpen={() => undefined} />
      </ComputeProvider>,
    );
    return (await screen.findByRole('button')).textContent ?? '';
  };

  it('says what a computer is once, with the provider’s own name after its place', async () => {
    const shown = await row('8 cores, 16 GB');
    expect(shown).toContain('From Hetzner · Nuremberg, Germany · cpx41');
    expect(shown).not.toContain('16 GB memory');
  });

  it('keeps the specs under a name that is the provider’s own', async () => {
    const shown = await row('cpx41');
    expect(shown).toContain('8 cores · 16 GB memory');
    expect(shown).not.toContain('Germany · cpx41');
  });
});

describe('a task whose computer is on and may not run it', () => {
  it.each(['here', 'there'] as const)('says what is in the way and lets it be moved, when it waits %s', async kept => {
    const why = 'Tasks from agents are turned off there.';
    await show({ path: '/', panels: [{ kind: 'task', id: 'backup' }], world: w => { for (const j of w.jobs) if (j.id === 'backup') Object.assign(j, { kept, why }); } });
    const panel = await screen.findByRole('dialog');
    expect(await within(panel).findByText(why)).toBeInTheDocument();
    expect(within(panel).getByText(/^Can’t start on .+ yet$/)).toBeInTheDocument();
    expect(within(panel).getByRole('button', { name: en.task.move })).toBeEnabled();
    expect(panel).not.toHaveTextContent(/isn’t answering|come back/);
  });
});

describe('a running task with something to say', () => {
  it('says it, such as that it started over from a computer that isn’t answering', async () => {
    const why = 'It started over. The old run on attic is ended when attic answers';
    await show({ path: '/', panels: [{ kind: 'task', id: 'tag' }], world: w => { for (const j of w.jobs) if (j.id === 'tag') Object.assign(j, { why }); } });
    const panel = await screen.findByRole('dialog');
    expect(await within(panel).findByText(why)).toBeInTheDocument();
  });
});

describe('a task that ran out of memory', () => {
  it('says what it reached and where its saved work is, and offers a bigger computer', async () => {
    await show('scene-a-task-runs-out-of-memory');
    const panel = await screen.findByRole('dialog');
    expect(await within(panel).findByText(en.task.filesHome('Studio PC'))).toBeInTheDocument();
    expect(within(panel).getByRole('button', { name: en.task.bigger })).toBeEnabled();
  });

  it('can rent the bigger one: more memory is asked for, and an offer is taken as a new task', async () => {
    const { user, controls } = await show('scene-a-task-runs-out-of-memory');
    await user.click(await screen.findByRole('button', { name: en.task.bigger }));
    const panel = await screen.findByRole('dialog');
    expect(await within(panel).findByText(en.plan.moreThanLast)).toBeInTheDocument();
    await user.click(await within(panel).findByRole('button', { name: /^Rent Graphics 24.*New, from/, pressed: false }));
    await user.click(await within(panel).findByRole('button', { name: /^Rent for / }));
    await waitFor(() => { expect(controls.calls).toContain('PlanTask'); });
  });
});

describe('spending without a sign-in', () => {
  it('keeps the price in sight, and comes back to it one press from renting', async () => {
    const fixture = await show('door-rent', <Offer id="g16" />);
    const { user } = fixture;
    await user.click(await button(en.door.toRent));
    expect(screen.getByText(en.offers.atMost)).toBeInTheDocument();
    const panel = await screen.findByRole('dialog', { name: en.door.spend.title });
    await user.type(within(panel).getByLabelText(en.door.email), 'you@example.com');
    await user.type(within(panel).getByLabelText(en.door.password), 'wrong');
    await user.click(within(panel).getByRole('button', { name: en.door.signIn }));
    expect(await within(panel).findByRole('alert')).toHaveTextContent('That is not right');
    expect(within(panel).getByLabelText(en.door.password)).toHaveValue('');
    await user.type(within(panel).getByLabelText(en.door.password), 'open{Enter}');
    await waitFor(() => { expect(screen.queryByRole('dialog')).not.toBeInTheDocument(); });
    expect(applied(fixture)).toBe(0);
    await user.click(await button(en.offers.rent));
    await waitFor(() => { expect(applied(fixture)).toBe(1); });
  });

  it('from another device at home, asks for the price to agree to after the sign-in, and rents once', async () => {
    const fixture = await show('door-home', <Offer id="g16" />);
    const { user } = fixture;
    await user.click(await button(en.door.toRent));
    expect(screen.getByText(en.offers.atMost)).toBeInTheDocument();
    const looks = () => fixture.controls.calls.filter(call => call === 'ReviewChange').length;
    const before = looks();
    await signIn(user);
    const rent = await button(en.offers.rent);
    await waitFor(() => { expect(rent).toBeEnabled(); });
    expect(looks()).toBe(before + 1);
    expect(applied(fixture)).toBe(0);
    await user.click(rent);
    expect(await screen.findByText(/ is starting$/)).toBeInTheDocument();
    expect(applied(fixture)).toBe(1);
  });

  it('from another device at home, ending a rental offers the sign-in, and then the button', async () => {
    const { user } = await show({ path: '/', world: w => { w.session = 'signed_out'; w.away = true; }, panels: [{ kind: 'end', computerId: 'staging' }] });
    await user.click(await button(en.door.toEnd));
    expect(screen.queryByText(en.common.signIn)).not.toBeInTheDocument();
    await signIn(user);
    expect(await button(/^(Erase and end it|End it)/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: en.door.toEnd })).not.toBeInTheDocument();
  });

  it('asks for the code when there is a second step', async () => {
    const { user } = await show('door-code');
    await user.type(await screen.findByLabelText(en.door.code), '123456{Enter}');
    expect(await screen.findByText(en.door.didSignIn)).toBeInTheDocument();
  });

  it('makes the first password here', async () => {
    const { user } = await show('door-first');
    await user.type(await screen.findByLabelText(en.door.email), 'you@example.com');
    await user.type(screen.getByLabelText(en.door.choose), 'a long one{Enter}');
    expect(await screen.findByText(en.door.didSignIn)).toBeInTheDocument();
  });

  it('says when signing in is broken, not that the password is wrong', async () => {
    await show('door-away');
    expect(await screen.findByText(en.door.away)).toBeInTheDocument();
    expect(screen.queryByLabelText(en.door.password)).not.toBeInTheDocument();
  });

  it.each(['door-sign-in', 'door-code', 'door-first', 'door-not-owner', 'door-away', 'door-new-password'])('%s has no accessibility faults', async scene => {
    await show(scene);
    const panel = await screen.findByRole('dialog');
    await waitFor(() => { expect(panel).not.toHaveTextContent(en.common.loading); });
    const { violations } = await act(() => axe.run(panel, { rules: { 'color-contrast': { enabled: false } } }));
    expect(violations.map(v => v.id)).toEqual([]);
  });
});

describe('what the server only shows after a sign-in', () => {
  it.each([
    ['one task', { kind: 'task', id: 'voice' }],
    ['planning', { kind: 'plan' }],
    ['a computer\'s preview', { kind: 'peek', computerId: 'studio' }],
  ] as const)('%s offers the sign-in, doesn\'t claim a fault, and shows it afterwards', async (_, panel) => {
    const { user } = await show({ path: '/', world: w => { w.session = 'signed_out'; w.away = true; }, panels: [panel] });
    expect(await screen.findByText(en.door.see.title)).toBeInTheDocument();
    expect(screen.queryByText(en.common.monitorUnreachable)).not.toBeInTheDocument();
    await user.click(await button(en.door.signIn));
    await signIn(user);
    await waitFor(() => { expect(screen.queryByText(en.door.see.title)).not.toBeInTheDocument(); });
    expect(await screen.findByRole('dialog')).toBeInTheDocument();
  });
});

describe('the files on a rented computer', () => {
  it('says which folders are copied before it is rented, and that they are lost while this computer is off', async () => {
    await show('files-off', <Offer id="g16" />);
    expect(await screen.findByText(new RegExp(`${en.files.only('~/Files').replace('.', '\\.')}.*programs and databases`))).toBeInTheDocument();
    expect(screen.getByText(en.files.offLost('Studio PC'))).toBeInTheDocument();
    // It hasn't been measured, so no size is claimed.
    expect(screen.queryByText(/0 (GB|MB)/)).not.toBeInTheDocument();
  });

  it('are erased only after a second press', async () => {
    const fixture = await show('home', <Files id="graphics" />);
    const { user } = fixture;
    await user.click(await screen.findByRole('switch', { name: new RegExp(en.end.keepCopy('Studio PC')) }));
    expect(await screen.findByText(en.end.filesErasedForGood)).toBeInTheDocument();
    expect(applied(fixture)).toBe(0);
    await user.click(await button(en.files.eraseThem));
    expect(await screen.findByText(en.files.didErase)).toBeInTheDocument();
    const { computer } = await fixture.clients.computers.getComputer({ id: 'graphics' });
    expect(computer?.rental?.files?.what).toBe('erase');
  });

});

describe('moving a task', () => {
  it('starts where it is, unless its computer is going', async () => {
    await show({ path: '/', panels: [{ kind: 'plan', taskId: 'shop' }] });
    expect(await button(en.plan.keepHere)).toBeInTheDocument();
  });

  it('starts with another computer that costs nothing when its own is going', async () => {
    const { user } = await show('end-site');
    await user.click(await button(new RegExp(en.end.moveFirst)));
    expect(await button(en.plan.moveTo('Studio PC'))).toBeEnabled();
  });
});

describe('a server the person already has', () => {
  it('is joined in Bridge, and offered only when Bridge is there', async () => {
    const { user } = await show('link', <span />);
    expect(await button(en.connect.server)).toBeEnabled();
    await user.keyboard('{Escape}');
  });
});

describe('one review, one press', () => {
  const rent = en.offers.rent;

  it('says what the new price is when it moved, and waits for another press', async () => {
    const fixture = await show('home', <Offer id="g16" />);
    const { user, controls } = fixture;
    await button(rent);
    controls.raisePrices(1.5);
    await user.click(await button(rent));
    expect(await screen.findByText(`${en.change.moved} ${en.change.was('$2.16', '$3.24')}`)).toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    const pressed = applied(fixture);
    expect((await fixture.clients.computers.listComputers({})).computers).toHaveLength(6);
    await user.click(await button(rent));
    await waitFor(() => { expect(applied(fixture)).toBe(pressed + 1); });
    await waitFor(async () => { expect((await fixture.clients.computers.listComputers({})).computers).toHaveLength(7); });
  });

  it('never looks again by itself after a press was turned down', async () => {
    const fixture = await show('home', <Offer id="g16" />);
    const { user, controls } = fixture;
    await button(rent);
    controls.turnDownNextPress();
    await user.click(await button(rent));
    await screen.findByRole('alert');
    const reviews = () => fixture.controls.calls.filter(call => call === 'ReviewChange').length;
    const before = reviews();
    act(() => { window.dispatchEvent(new Event('visibilitychange')); window.dispatchEvent(new Event('focus')); });
    await new Promise(resolve => setTimeout(resolve, 100));
    expect(reviews()).toBe(before);
    await user.click(await button(en.change.again));
    expect(await screen.findByText(en.change.same)).toBeInTheDocument();
    expect(await button(rent)).toBeEnabled();
  });

  it('doesn’t rent twice when two tabs press on the same review', async () => {
    const fixture = await show('home', <><Offer id="g16" /><Offer id="g16" /></>);
    const [first, second] = await screen.findAllByRole('button', { name: rent });
    if (!first || !second) throw new Error('Both offers show the button');
    await fixture.user.click(first);
    await fixture.user.click(second);
    await waitFor(() => { expect(applied(fixture)).toBeGreaterThan(0); });
    await new Promise(resolve => setTimeout(resolve, 100));
    expect((await fixture.clients.computers.listComputers({})).computers).toHaveLength(7);
  });

  it('shows the new price of a plan at once when it moved, and rents nothing until it is pressed', async () => {
    const fixture = await show('plan-rent');
    const press = /^Rent for up to/;
    await button(press);
    fixture.controls.raisePrices(1.5);
    await fixture.user.click(await button(press));
    expect(await screen.findByText(new RegExp(`^${en.change.moved}`))).toBeInTheDocument();
    expect((await fixture.clients.computers.listComputers({})).computers).toHaveLength(6);
    await fixture.user.click(await button(press));
    await waitFor(() => { expect(screen.queryByRole('dialog')).not.toBeInTheDocument(); });
  });

  it('holds for a plan that rents too', async () => {
    const fixture = await show('plan-rent');
    const press = /^Rent for up to/;
    await button(press);
    fixture.controls.turnDownNextPress();
    await fixture.user.click(await button(press));
    expect(await screen.findByText(/The provider said no/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: press })).not.toBeInTheDocument();
    await fixture.user.click(await button(en.change.again));
    await fixture.user.click(await button(press));
    await waitFor(() => { expect(screen.queryByRole('dialog')).not.toBeInTheDocument(); });
  });

  it('holds for a later round of a task', async () => {
    const fixture = await show('task-go-on');
    const press = /^Go on, up to/;
    await button(press);
    fixture.controls.turnDownNextPress();
    await fixture.user.click(await button(press));
    await fixture.user.click(await button(en.change.again));
    await fixture.user.click(await button(press));
    expect(await screen.findByText(en.task.didGoOn('Restyle new photos'))).toBeInTheDocument();
  });

  it('can try to end the same computer again, each time on a new review', async () => {
    const fixture = await show('stuck');
    fixture.controls.turnDownNextPress();
    await fixture.user.click(await button(en.stuck.tryNow));
    await fixture.user.click(await button(en.change.again));
    await fixture.user.click(await button(en.stuck.tryNow));
    expect(await screen.findByText(en.stuck.didTry('Harbor'))).toBeInTheDocument();
  });
});
