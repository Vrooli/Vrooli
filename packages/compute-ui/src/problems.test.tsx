import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { WatchState } from '@vrooli/proto-types/compute-manager/v1/watch/watch_pb';
import axe from 'axe-core';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Place } from './context.js';
import { createFixture } from './fixtures/index.js';
import type { Scene } from './fixtures/index.js';
import { ComputerProblems } from './problems.js';
import { ComputeProvider } from './provider.js';
import { useComputers } from './queries.js';
import { en } from './words/en.js';

beforeEach(() => {
  sessionStorage.clear();
  window.history.replaceState({}, '');
});
afterEach(async () => {
  cleanup();
  await waitFor(() => { expect(window.history.state).not.toHaveProperty('computePanel'); });
});

type Fixture = Awaited<ReturnType<typeof createFixture>>;

/** Shows every computer the fixture has under its own name, as each one's page would lead. */
async function show(scene: string | Scene, before?: (fixture: Fixture) => void) {
  const fixture = await createFixture(scene, { pace: 0.01 });
  before?.(fixture);
  const went = vi.fn<(place: Place) => void>();
  function All() {
    return useComputers().data?.computers.map(one => <section key={one.id} aria-label={one.name}><ComputerProblems computer={one} /></section>);
  }
  render(
    <ComputeProvider clients={fixture.clients} locale="en-US" timeZone={fixture.timeZone} clock={fixture.clock} go={went}><All /></ComputeProvider>,
  );
  const of = (name: string) => screen.findByRole('region', { name });
  return { ...fixture, went, of, user: userEvent.setup() };
}
const count = (calls: readonly string[], name: string) => calls.filter(one => one === name).length;

describe('what is wrong with one computer', () => {
  it('takes no room when nothing is', async () => {
    const { of } = await show('home');
    await of('Graphics box');
    expect(screen.queryByRole('list')).not.toBeInTheDocument();
  });

  it('says since when it still charges and what it has cost, and asks again right there', async () => {
    const { of, user, controls } = await show('one-stuck');
    const box = await of('Graphics box');
    expect(box).toHaveTextContent(en.alert.stuck('Graphics box'));
    expect(box).toHaveTextContent(/Since .+\. \$\d+\.\d\d so far\./);
    const press = within(box).getByRole('button', { name: en.stuck.tryNow });
    await waitFor(() => { expect(press).toBeEnabled(); });
    expect(count(controls.calls, 'ApplyChange')).toBe(0);
    await user.click(press);
    expect(await screen.findByText(en.stuck.didTry('Harbor'))).toBeInTheDocument();
    expect(count(controls.calls, 'ApplyChange')).toBe(1);
  });

  it('shows why a press was turned down, and presses again only when the person does', async () => {
    const { of, user, controls } = await show('one-stuck');
    const box = await of('Graphics box');
    const press = await within(box).findByRole('button', { name: en.stuck.tryNow });
    await waitFor(() => { expect(press).toBeEnabled(); });
    controls.turnDownNextPress();
    await user.click(press);
    expect(await within(box).findByRole('alert')).toBeInTheDocument();
    await user.click(within(box).getByRole('button', { name: en.change.again }));
    await waitFor(() => { expect(within(box).getByRole('button', { name: en.stuck.tryNow })).toBeEnabled(); });
    expect(count(controls.calls, 'ApplyChange')).toBe(1);
  });

  it('names the files that won’t be copied, and gives them time for a price that is on the button', async () => {
    const { of, user, clients } = await show('files-late');
    const box = await of('Graphics box');
    expect(box).toHaveTextContent(/~\/Files won’t be copied before it ends \d/);
    const press = await within(box).findByRole('button', { name: /^Give it more time, up to \$\d+\.\d\d$/ });
    await user.click(press);
    await waitFor(() => { expect(within(box).queryByRole('list')).not.toBeInTheDocument(); });
    const { computer } = await clients.computers.getComputer({ id: 'graphics' });
    expect(computer?.rental?.files?.risk).toBe('');
  });

  it('offers no time when more time wouldn’t save them', async () => {
    const { of } = await show('files-late', ({ clients }) => {
      const list = clients.computers.listComputers.bind(clients.computers);
      clients.computers.listComputers = async (...asked) => {
        const answer = await list(...asked);
        for (const { rental } of answer.computers) if (rental?.files) {
          Object.assign(rental.files, { what: 'lost', risk: 'cannot', riskDetail: 'Its disk can’t be read.' });
          delete rental.files.enoughUntil;
        }
        return answer;
      };
    });
    const box = await of('Graphics box');
    expect(box).toHaveTextContent('Its disk can’t be read.');
    expect(within(box).queryByRole('button')).not.toBeInTheDocument();
  });

  it('offers the next best for one that never started, by name and with its price, and the task goes with it', async () => {
    const { user, clients, controls } = await show('one-failed');
    const press = await screen.findByRole('button', { name: /^Try .+, at most \$[\d.]+$/ });
    await user.click(press);
    await waitFor(() => { expect(controls.calls).toContain('UpdateTask'); });
    await waitFor(async () => {
      const { task } = await clients.tasks.getTask({ id: 'voice' });
      expect(task?.computerId).toMatch(/^new2$|^new[3-9]/);
    });
  });

  it('opens that offer with its price, not every choice, when one press can’t rent it', async () => {
    const { user, clients } = await show('one-failed', ({ clients }) => {
      const list = clients.rental.listOperations.bind(clients.rental);
      clients.rental.listOperations = async (...asked) => {
        const answer = await list(...asked);
        for (const { change } of answer.operations) {
          // Two tasks were for it, so no one press can move them.
          if (change?.action.case === 'rent' && change.action.value.term.case === 'forTasks') change.action.value.term.value.taskIds.push('another');
        }
        return answer;
      };
    });
    const { operations } = await clients.rental.listOperations({ computerId: 'new1', open: false });
    const offered = operations.find(one => one.nextBest)?.nextBest?.name ?? '';
    await user.click(await screen.findByRole('button', { name: en.alert.failedDo }));
    const panel = await screen.findByRole('dialog');
    await waitFor(() => { expect(within(panel).getByRole('button', { pressed: true, name: new RegExp(offered) })).toBeInTheDocument(); });
  });

  it('warns only the rental that ends by itself that nothing keeps watch', async () => {
    const { of, user, went } = await show('one-unwatched');
    const box = await of('Graphics box');
    expect(box).toHaveTextContent(en.alert.unwatchedOne('Graphics box', 'Studio PC'));
    expect(screen.getAllByRole('list')).toHaveLength(1);
    await user.click(within(box).getByRole('button', { name: en.alert.unwatchedDo }));
    expect(went.mock.calls[0]?.[0]).toEqual({ to: 'watcher' });
  });

  it('asks for no watcher while one is being set up', async () => {
    const { of } = await show('one-unwatched', ({ clients }) => {
      const get = clients.watch.getWatcher.bind(clients.watch);
      clients.watch.getWatcher = async (...asked) => {
        const answer = await get(...asked);
        if (answer.watcher) answer.watcher.state = WatchState.INSTALLING;
        return answer;
      };
    });
    const box = await of('Graphics box');
    await waitFor(() => { expect(within(box).queryByRole('list')).not.toBeInTheDocument(); });
  });

  it('has an agent’s question about it, and nothing on the other pages', async () => {
    const { of, user, went } = await show('one-ask');
    const box = await of('Graphics box');
    expect(await within(box).findByText(en.alert.asks('Echo', '$1.92'))).toBeInTheDocument();
    expect(await within(box).findByText(en.ask.until('Graphics box', '5:30 PM'))).toBeInTheDocument();
    expect(within(await of('Test runner')).queryByRole('list')).not.toBeInTheDocument();
    await user.click(within(box).getByRole('button', { name: en.ask.answer }));
    expect(went.mock.calls[0]?.[0]).toEqual({ to: 'ask', operationId: 'ask-draw' });
  });

  it.each(['one-ask', 'one-stuck', 'files-late', 'one-failed', 'one-unwatched', 'one-away'])('%s has no accessibility faults', async scene => {
    await show(scene);
    const { violations } = await axe.run(await screen.findByRole('list', { name: en.activity.needs }), { rules: { 'color-contrast': { enabled: false } } });
    expect(violations.map(v => v.id)).toEqual([]);
  });
});

describe('a browser with an unusual language', () => {
  it('still gets its page', async () => {
    const fixture = await createFixture('home', { pace: 0.01 });
    function Names() { return useComputers().data?.computers.map(one => <p key={one.id}>{one.name}</p>); }
    render(<ComputeProvider clients={fixture.clients} locale="en-US@posix" clock={fixture.clock} go={() => undefined}><Names /></ComputeProvider>);
    expect(await screen.findByText('Studio PC')).toBeInTheDocument();
  });
});
