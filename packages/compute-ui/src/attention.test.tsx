import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { ComputerState } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import axe from 'axe-core';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ActivityBell, AttentionStrip } from './attention.js';
import type { PanelRequest, Place } from './context.js';
import { useCompute } from './context.js';
import { createFixture } from './fixtures/index.js';
import type { Scene } from './fixtures/index.js';
import { ComputeProvider } from './provider.js';
import { useComputers, useTasks } from './queries.js';
import { dayItems } from './task.js';
import { DayTrack, trackStart } from './tasks.js';
import { ar } from './words/ar.js';
import { en } from './words/en.js';
import { ja } from './words/ja.js';

beforeEach(() => {
  sessionStorage.clear();
  window.history.replaceState({}, '');
});
afterEach(async () => {
  cleanup();
  await waitFor(() => { expect(window.history.state).not.toHaveProperty('computePanel'); });
});

interface Options {
  locale?: string;
  /** An app that draws its own panels says which one was asked for. */
  ownPanels?: boolean;
  children?: React.ReactNode;
}

async function show(scene: string | Scene, { locale = 'en-US', ownPanels = false, children = <><ActivityBell /><AttentionStrip /></> }: Options = {}) {
  const fixture = await createFixture(scene, { pace: 0.01 });
  const went = vi.fn<(place: Place) => void>();
  render(
    <ComputeProvider
      clients={fixture.clients} locale={locale} timeZone={fixture.timeZone} clock={fixture.clock} startWith={fixture.panels} go={went}
      {...(ownPanels ? { appPanel: (panel: Extract<PanelRequest, { kind: 'app' }>) => <p>{`own panel: ${panel.name}`}</p> } : {})}
    >
      {children}
    </ComputeProvider>,
  );
  return { ...fixture, went, user: userEvent.setup() };
}

const strip = (words = en) => screen.findByRole('list', { name: words.activity.needs });

describe('what needs the person', () => {
  it('names the task that waits, and opens the choice of a computer for it', async () => {
    const { user } = await show('home');
    await user.click(await within(await strip()).findByRole('button', { name: en.alert.find }));
    expect(await screen.findByRole('dialog', { name: en.plan.findTitle })).toBeInTheDocument();
  });

  it('takes no room when nothing does', async () => {
    const { controls } = await show('scene-first-time');
    await waitFor(() => { expect(controls.calls).toContain('ListActivity'); });
    expect(screen.queryByRole('list')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: en.activity.title })).toBeInTheDocument();
  });

  it('puts what can wait after what can’t, and counts only the first kind', async () => {
    await show('home');
    await waitFor(async () => { expect(within(await strip()).getAllByRole('listitem')).toHaveLength(2); });
    const [first, second] = within(await strip()).getAllByRole('listitem');
    expect(first).toHaveTextContent(en.alert.find);
    expect(second).toHaveTextContent(en.alert.saveDo);
    expect(await screen.findByRole('button', { name: en.activity.titleNeeds(1, '1') })).toBeInTheDocument();
  });

  it('says what an agent asks for, not only who asks', async () => {
    const { user, went } = await show('ask-home');
    const list = await strip();
    expect(await within(list).findByText(en.ask.rentCalled('Dubbing', '6 h'))).toBeInTheDocument();
    expect(within(list).getByText(en.alert.asks('Echo', '$8.37'))).toBeInTheDocument();
    await user.click(within(list).getByRole('button', { name: en.ask.answer }));
    expect(went.mock.calls[0]?.[0]).toEqual({ to: 'ask', operationId: 'ask-draw' });
  });

  const unwatched: Scene = { path: '/', world: world => { world.watcher = ''; } };

  it('leaves for the page of the app that has it, where this app has no such panel', async () => {
    const { user, went } = await show(unwatched);
    await user.click(await screen.findByRole('button', { name: en.alert.unwatchedDo }));
    expect(went.mock.calls[0]?.[0]).toEqual({ to: 'watcher' });
  });

  it('opens the app’s own panel where it has one', async () => {
    const { user, went } = await show(unwatched, { ownPanels: true });
    await user.click(await screen.findByRole('button', { name: en.alert.unwatchedDo }));
    expect(await screen.findByText('own panel: watcher')).toBeInTheDocument();
    expect(went).not.toHaveBeenCalled();
  });

  it.each([['ja', ja], ['ar', ar]] as const)('speaks %s', async (locale, words) => {
    await show('scene-a-computer-stops-answering', { locale });
    expect(await within(await strip(words)).findByText(words.alert.away('Test runner'))).toBeInTheDocument();
  });

  it('has no accessibility faults', async () => {
    await show('scene-a-computer-stops-answering');
    const { violations } = await axe.run(await strip(), { rules: { 'color-contrast': { enabled: false } } });
    expect(violations.map(v => v.id)).toEqual([]);
  });
});

describe('files that may not be saved', () => {
  it('says until when there is enough time, and leads to the computer', async () => {
    const fixture = await createFixture('home', { pace: 0.01 });
    const answer = await fixture.clients.activity.listActivity({});
    const [entry] = answer.needsYou;
    if (!entry) throw new Error('The invented world needs something from the person');
    const { needsYou: _, ...rest } = answer;
    const risk = { ...entry, id: 'risk', kind: 'files_at_risk', subjectId: 'graphics', subjectName: 'Graphics box', at: timestampFromDate(new Date(fixture.clock().getTime() + 3_600_000)) };
    vi.spyOn(fixture.clients.activity, 'listActivity').mockResolvedValue({ ...rest, needsYou: [risk] });
    const went = vi.fn<(place: Place) => void>();
    render(
      <ComputeProvider clients={fixture.clients} locale="en-US" timeZone={fixture.timeZone} clock={fixture.clock} go={went}><AttentionStrip /></ComputeProvider>,
    );
    const line = (await screen.findByText(en.files.risk('Graphics box'))).closest('li');
    expect(line).toHaveTextContent(/enough time if it ends \d/);
    if (line) await userEvent.click(within(line).getByRole('button'));
    expect(went.mock.calls[0]?.[0]).toEqual({ to: 'computer', id: 'graphics' });
  });
});

describe('Activity', () => {
  it('opens from the bell, with what needs the person first', async () => {
    const { user } = await show('home');
    await user.click(await screen.findByRole('button', { name: en.activity.titleNeeds(1, '1') }));
    const panel = await screen.findByRole('dialog', { name: en.activity.title });
    const heads = await within(panel).findAllByRole('heading', { level: 3 });
    expect(heads[0]).toHaveTextContent(en.activity.needs);
    expect(await within(panel).findByRole('heading', { name: en.activity.today })).toBeInTheDocument();
  });

  it('keeps what a person wants to be told about', async () => {
    const { user, clients } = await show('activity');
    const ends = await screen.findByRole('switch', { name: new RegExp(en.activity.noticeEnds) });
    const before = ends.getAttribute('aria-checked') === 'true';
    await user.click(ends);
    await waitFor(async () => { expect((await clients.activity.getNotices({})).notices?.rentalEnded).toBe(!before); });
    expect(screen.getByRole('switch', { name: new RegExp(en.activity.noticeEnds) })).toHaveAttribute('aria-checked', String(!before));
  });

  it('shows the old choice again, and says so, when it couldn’t be kept', async () => {
    const { user, clients } = await show('activity');
    const ends = await screen.findByRole('switch', { name: new RegExp(en.activity.noticeEnds) });
    const before = ends.getAttribute('aria-checked');
    vi.spyOn(clients.activity, 'setNotices').mockRejectedValue(new Error('gone'));
    await user.click(ends);
    expect(await screen.findByText(en.common.failed)).toBeInTheDocument();
    await waitFor(() => { expect(ends).toHaveAttribute('aria-checked', before); });
  });
});

describe('a day of one computer', () => {
  function Day({ dense = false }: { dense?: boolean }) {
    const { now } = useCompute();
    const computer = useComputers().data?.computers.find(c => c.id === 'studio');
    const tasks = useTasks().data?.tasks.filter(task => task.computerId === 'studio');
    return computer && tasks ? <DayTrack computer={computer} items={dayItems(tasks, now)} from={trackStart(now)} label={computer.name} dense={dense} /> : null;
  }

  it('is named after its computer, and every bar opens its task', async () => {
    const { user } = await show('home', { children: <Day /> });
    const day = await screen.findByRole('group', { name: 'Studio PC' });
    const [bar] = within(day).getAllByRole('button');
    if (bar) await user.click(bar);
    expect(await screen.findByRole('dialog')).toBeInTheDocument();
  });

  it.each([['on', ComputerState.ON], ['still starting', ComputerState.STARTING]])('marks the time after the end of a rental that is %s', async (_, state) => {
    function Rented() {
      const { now } = useCompute();
      const computer = useComputers().data?.computers.find(c => c.id === 'graphics');
      return computer ? <DayTrack computer={{ ...computer, state }} items={[]} from={trackStart(now)} label={computer.name} /> : null;
    }
    await show('home', { children: <Rented /> });
    const day = await screen.findByRole('group', { name: 'Graphics box' });
    expect(day.querySelector('.vc-gone')).toBeInTheDocument();
  });

  it('says the same tasks when it is too thin to press', async () => {
    await show('home', { children: <><Day /><Day dense /></> });
    const names = within(await screen.findByRole('group', { name: 'Studio PC' })).getAllByRole('button').map(bar => bar.getAttribute('aria-label') ?? '');
    const thin = await screen.findByRole('img', { name: /^Studio PC/ });
    expect(names.length).toBeGreaterThan(0);
    for (const name of names) expect(thin).toHaveAccessibleName(expect.stringContaining(name));
    expect(within(thin).queryByRole('button')).not.toBeInTheDocument();
  });
});
