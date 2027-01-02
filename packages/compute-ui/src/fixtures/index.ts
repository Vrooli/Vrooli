import type { Transport } from '@connectrpc/connect';
import type { ComputeClients } from '../clients.js';
import { createComputeClients } from '../clients.js';
import type { PanelRequest } from '../context.js';
import { wordsFor } from '../words/index.js';
import type { OwnerDoor, Session } from '../door.js';
import { doorOver, toSession } from '../door.js';
import type { Scene, Step } from './scenes.js';
import { SCENES } from './scenes.js';
import type { FixtureControls } from './services.js';
import { createFixtureServices } from './services.js';
import { NOW, World, ZONE, dateAt } from './world.js';

export type { FixtureControls, Scene, Step, World };
export { SCENES, createFixtureServices };

export interface Fixture {
  clients: ComputeClients;
  /** Answers for every service, wherever it is served from. */
  transport: Transport;
  controls: FixtureControls;
  world: World;
  clock: () => Date;
  timeZone: string;
  /** The page to open on. */
  path: string;
  panels: readonly PanelRequest[];
  dark: boolean;
  /** Does what the scene still needs a person for, once the page is there. */
  play: (locale: string) => Promise<void>;
}

/** The owner's password in the invented world is "open", and the code 123456. */
function fixtureDoor(world: World): OwnerDoor {
  const now = (more: Record<string, unknown> = {}): Session | undefined => toSession({
    state: world.session, new_password: world.newPassword && world.session === 'proven', ...(world.session === 'signed_out' ? { forgot: 'Open this page through your tunnel address, which proves it is you, and set a new one.' } : {}), ...more,
  });
  return doorOver((_, action, sent = {}) => {
    if (action === 'account') world.session = 'proven';
    else if (action === 'password') return Promise.resolve(now({ new_password: false, email: 'you@example.com' }));
    else if (action === 'sign-in') {
      if (world.session === 'code_needed' ? sent.code !== '123456' : sent.password !== 'open') return Promise.resolve(now({ error: 'That is not right. Try again.', challenge: 'c-1' }));
      world.session = 'proven';
    }
    return Promise.resolve(now({ challenge: world.session === 'code_needed' ? 'c-1' : '' }));
  }, { everywhere: true });
}

/** Everything an app needs to run without a server, in one of the known scenes. */
export async function createFixture(name: string | Scene = 'home', { pace }: { pace?: number } = {}): Promise<Fixture> {
  const scene = typeof name === 'string' ? SCENES[name] : name;
  if (!scene) throw new Error(`There is no scene called ${String(name)}. There are: ${Object.keys(SCENES).join(', ')}`);
  const world = new World();
  scene.world?.(world);
  const { transport, controls } = createFixtureServices(world, { pace: scene.pace ?? pace ?? 1, loading: scene.loading === true });
  const clients = createComputeClients({ compute: transport, tasks: transport, pairing: transport, door: fixtureDoor(world) });
  const path = await scene.before?.(clients, controls) ?? scene.path;
  controls.calls.length = 0;
  return {
    clients, transport, controls, world, path,
    clock: () => dateAt(NOW), timeZone: ZONE, panels: scene.panels ?? [], dark: scene.dark === true,
    play: locale => play(scene.steps ?? [], locale, controls),
  };
}

const PATIENCE_MS = 8000;
const TICK_MS = 40;

async function until<T>(find: () => T | null | undefined, what: string): Promise<T> {
  const last = Date.now() + PATIENCE_MS;
  for (;;) {
    const found = find();
    if (found) return found;
    if (Date.now() > last) throw new Error(`The scene never showed ${what}`);
    await new Promise(resolve => { setTimeout(resolve, TICK_MS); });
  }
}

const ready = (element: Element | null | undefined): HTMLElement | undefined =>
  element instanceof HTMLElement && !element.matches(':disabled') ? element : undefined;
const said = (words: string) => () =>
  ready([...document.querySelectorAll('button')].find(b => b.getAttribute('aria-label') === words || (b.textContent ?? '').trim().startsWith(words)));

/** Sets a field the way typing does, so React notices. */
const type = (field: HTMLInputElement | HTMLSelectElement, value: string) => {
  Object.getOwnPropertyDescriptor(Object.getPrototypeOf(field) as object, 'value')?.set?.call(field, value);
  field.dispatchEvent(new Event(field instanceof HTMLSelectElement ? 'change' : 'input', { bubbles: true }));
};

async function play(steps: readonly Step[], locale: string, controls: FixtureControls): Promise<void> {
  const words = wordsFor(locale);
  for (const step of steps) {
    if ('press' in step) {
      const { press } = step;
      for (let i = 0; i < (step.times ?? 1); i++) {
        const find = typeof press === 'string' ? () => ready(document.querySelector(press)) : said(press(words));
        const button = await until(find, typeof press === 'string' ? press : press(words));
        button.click();
        await new Promise(resolve => { setTimeout(resolve, TICK_MS); });
      }
    } else if ('meanwhile' in step) {
      step.meanwhile(controls);
    } else if ('see' in step) {
      await until(() => document.querySelector(step.see), step.see);
    } else if ('choose' in step) {
      const label = step.on(words);
      const list = await until(() => [...document.querySelectorAll('label')].find(l => (l.textContent ?? '').startsWith(label))?.querySelector('select'), label);
      type(list, step.choose);
    } else {
      const target = await until(() => ready(document.querySelector(step.on)), step.on);
      target.focus();
      if (target instanceof HTMLInputElement && target.type === 'text') type(target, step.key);
      else {
        for (let i = 0; i < (step.times ?? 1); i++) {
          target.dispatchEvent(new KeyboardEvent('keydown', { key: step.key, bubbles: true }));
          await new Promise(resolve => { setTimeout(resolve, TICK_MS); });
        }
      }
    }
  }
}
