import aquila from './img/aquila.png';
import vega from './img/vega.svg';
import worlds from './img/worlds.svg';
import type { World } from './theme';

/** The world each product was drawn in. Names, prices and routes stay with their owners. */
export interface NightApp { world: Extract<World, 'aquila' | 'vega' | 'worlds'>; icon: string }

const NIGHT_APPS: Readonly<Record<string, NightApp>> = {
  'web-console': { world: 'aquila', icon: aquila },
  'system-monitor': { world: 'vega', icon: vega },
  'prompt-manager': { world: 'worlds', icon: worlds },
};

export function nightApp(appKey: string | undefined): NightApp | undefined {
  return appKey && Object.prototype.hasOwnProperty.call(NIGHT_APPS, appKey) ? NIGHT_APPS[appKey] : undefined;
}
