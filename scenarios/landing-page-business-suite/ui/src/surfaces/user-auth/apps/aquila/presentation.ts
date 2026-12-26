import type { AppPresentation } from '../registry';
import { AquilaSceneAside } from './AquilaSceneAside';

/** Web Console, sold as Aquila. Client id matches lpbsidentity hostedClients. */
export const aquila: AppPresentation = {
  id: 'web-console',
  name: 'Aquila',
  Aside: AquilaSceneAside,
  // Dusk: the moon's warm cream and the setting sun, never the site's cyan.
  accent: {
    '--app-accent': '#f2b48c',
    '--app-accent-strong': '#fbe6c4',
    '--app-accent-soft': 'rgb(242 180 140 / .1)',
    '--app-accent-line': 'rgb(242 180 140 / .26)',
    '--app-accent-glow': 'rgb(216 144 114 / .45)',
  },
  purposes: {
    credits: {
      headline: 'Sign in to add credits',
      lede: 'Sign in or create your account to add credits — {app} picks up where you left off.',
    },
  },
};
