import { act, cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { renderWithProviders } from '@vrooli/api-base/testing';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { decodeProductPresentation } from '../presentation/decode';
import { publicConfig } from '../presentation/publicTestFixtures';
import { AquilaScene } from '../../user-auth/apps/aquila/AquilaScene';
import { NightPage } from './NightPage';
import type { LiveBlock } from './nightModel';
import type { PieceProduct } from './Piece';

const cleanups: (() => void)[] = [];
function render(page: React.JSX.Element) {
  const mountedPage = renderWithProviders(page);
  cleanups.push(mountedPage.unmount);
  return mountedPage;
}
const apps = [
  ['web-console', 'aquila', 'Aquila'],
  ['system-monitor', 'vega', 'Vega'],
  ['prompt-manager', 'worlds', 'Worlds'],
] as const;

function page(app: string | undefined, ...samples: string[]) {
  const presentation = decodeProductPresentation(publicConfig(app ? '/apps/aquila' : '/').presentation);
  if (app) presentation.app_key = app;
  presentation.spotlights = apps.map(([app_key, slug, name]) => ({
    app_key, slug, name, detail_route: '/apps/' + slug, tagline: '', description: '',
  }));
  presentation.page.theme.variant = 'night';
  presentation.page.blocks = samples.map((renderer_ref): LiveBlock => ({
    id: renderer_ref.split('-')[1]!, kind: 'product-demo', version: 1, variant: 'live',
    content: { renderer_ref, heading: renderer_ref, description: '', alt_text: 'Preview ' + renderer_ref },
  }));
  return presentation;
}

type Props = {
  onHandBack?: () => void; onDecision?: () => void;
  onAnswer?: (answer: string) => void; onChoose?: (name: string) => void;
  onHand?: (task: object) => void; onLock?: (tasks: object[]) => void;
  walk?: boolean; answered?: number; gpu?: number;
};
const mounted = new Map<string, Props>();

// Exercise the actual component loader and the callback boundary. Browser
// tests run the compiled pieces themselves against the same owner.
beforeEach(() => {
  vi.stubGlobal('IntersectionObserver', undefined);
  vi.spyOn(Element.prototype, 'clientWidth', 'get').mockReturnValue(390);
  window.Pieces = {};
  for (const product of ['aquila', 'vega', 'worlds'] as PieceProduct[]) {
    window.Pieces[product] = { mount(host, name, props) {
      const section = host.closest('[data-block]')?.id;
      const key = [product, section, name].join('/');
      mounted.set(key, props);
      return {
        ready: Promise.resolve(),
        update(next) { mounted.set(key, { ...mounted.get(key), ...next }); },
        unmount() { mounted.delete(key); },
      };
    } };
  }
});

async function load() {
  await act(async () => {
    document.querySelectorAll('script[src*="/pieces/"]').forEach(node => {
      fireEvent.load(node);
      node.remove();
    });
    await Promise.resolve();
  });
}

afterEach(() => {
  cleanups.splice(0).forEach(unmount => { unmount(); });
  cleanup();
  expect(mounted.size).toBe(0);
  delete window.Pieces;
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

it('credits only the two intentional Aquila actions even when visibility observation is unavailable', async () => {
  const select = vi.fn();
  const presentation = page('web-console', 'aquila-launcher', 'aquila-browser', 'aquila-tab', 'aquila-files');
  render(<NightPage presentation={presentation} onArtifactSelect={select} />);
  await load();
  expect(select).not.toHaveBeenCalled();
  act(() => mounted.get('aquila/launcher/launcher')?.onChoose?.('codex'));
  expect(screen.getByRole('link', { name: 'Start with Codex' })).toHaveProperty('hash', '#browser');
  expect(select).not.toHaveBeenCalled();
  act(() => mounted.get('aquila/browser/browser')?.onHandBack?.());
  act(() => mounted.get('aquila/tab/tab')?.onDecision?.());
  expect(select.mock.calls).toEqual([['browser', 'browser_handoff'], ['tab', 'tab_decision']]);
});

it('keeps the current section in view on a narrow screen with absolute links', () => {
  const observed: Array<() => void> = [];
  vi.stubGlobal('IntersectionObserver', class {
    constructor(private readonly change: (entries: object[]) => void) {}
    observe(node: Element) {
      if (node.id === 'files') observed.push(() => { this.change([{ target: node, isIntersecting: true, boundingClientRect: { top: 50 } }]); });
    }
    disconnect() {}
  });
  render(<NightPage presentation={page('web-console', 'aquila-tab', 'aquila-files')} />);
  const list = within(screen.getByRole('navigation', { name: 'On this page' })).getByRole('list');
  const scrollTo = vi.fn();
  list.scrollTo = scrollTo;
  Object.defineProperty(list, 'scrollWidth', { value: 620 });
  act(() => { observed.forEach(run => { run(); }); });
  expect(within(list).getByRole('link', { name: 'aquila-files' })).toHaveAttribute('aria-current', 'true');
  expect(scrollTo).toHaveBeenCalledOnce();
});

it('keeps a Vega schedule and the selected reading local to its own sample', async () => {
  render(<NightPage presentation={page('system-monitor', 'vega-fleet', 'vega-tonight', 'vega-overview', 'vega-heatmap')} />);
  await load();
  const hour = screen.getByRole('button', { name: '09:30' });
  fireEvent.click(hour);
  expect(hour).toHaveAttribute('aria-pressed', 'true');
  expect(mounted.get('vega/overview/overview')?.gpu).toBe(12);
  act(() => mounted.get('vega/tonight/tonight')?.onLock?.([{}, {}, {}]));
  expect(screen.getByRole('heading', { name: 'Sleep well.' })).toBeVisible();
});

it('keeps answering a question separate from walking through a Worlds sample', async () => {
  render(<NightPage presentation={page('prompt-manager', 'worlds-roster', 'worlds-sea', 'worlds-question', 'worlds-stroll', 'worlds-orbit')} />);
  await load();
  act(() => mounted.get('worlds/question/island')?.onAnswer?.('Ship it'));
  expect(mounted.get('worlds/question/island')?.answered).toBe(1);
  const walk = screen.getByRole('button', { name: 'Take a walk' });
  fireEvent.click(walk);
  expect(walk).toHaveAttribute('aria-pressed', 'true');
  expect(mounted.get('worlds/stroll/island')?.walk).toBe(true);
  expect(mounted.get('worlds/orbit/island')?.walk).toBeUndefined();
});

it('summarizes only chosen actions in the morning list without sending them to checkout', async () => {
  const presentation = page(undefined, 'aquila-evening', 'vega-fleet', 'vega-tonight', 'worlds-question');
  presentation.page.blocks.push({ id: 'ledger', kind: 'product-story', variant: 'ledger', version: 1, content: { heading: 'This morning', body: '', items: [] } });
  const select = vi.fn();
  render(<NightPage presentation={presentation} onArtifactSelect={select} />);
  await load();
  const list = document.getElementById('ledger')!;
  expect(list).toHaveTextContent('Echo is waiting for an answer');
  act(() => {
    mounted.get('aquila/evening/evening')?.onHand?.({ id: 'private', name: 'Reviewed the drop' });
    mounted.get('vega/tonight/tonight')?.onLock?.([{ id: 'b', at: '03:12' }]);
    mounted.get('worlds/question/island')?.onAnswer?.('Leave them');
    fireEvent.resize(window);
  });
  await waitFor(() => { expect(list).toHaveTextContent('Reviewed the drop'); });
  expect(list).toHaveTextContent('Rendered the product video');
  expect(list).toHaveTextContent('Left the old avatars alone');
  expect(list).not.toHaveTextContent('Echo is waiting for an answer');
  expect(select).not.toHaveBeenCalled();
});

it('scopes each sign-in illustration to its own document IDs and leaves it out of the accessible login form', () => {
  const { container } = render(<><AquilaScene /><AquilaScene /></>);
  const scenes = container.querySelectorAll('svg[data-illustration="aquila-sign-in"]');
  expect(scenes).toHaveLength(2);
  const ids = [...container.querySelectorAll('[id]')].map(node => node.id);
  expect(ids.length).toBeGreaterThan(2);
  expect(new Set(ids).size).toBe(ids.length);
  scenes.forEach(scene => {
    expect(scene).toHaveAttribute('aria-hidden', 'true');
    for (const [, id] of scene.outerHTML.matchAll(/url\(#([^)]+)\)/g)) {
      expect(scene.contains(document.getElementById(id!))).toBe(true);
    }
  });
});
