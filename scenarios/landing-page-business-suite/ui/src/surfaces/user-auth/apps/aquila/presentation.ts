import type { AsideApp } from '../../components/AppAside';

/** Web Console, sold as Aquila. Client id matches lpbsidentity hostedClients. */
export const aquila: AsideApp = {
  id: 'web-console',
  name: 'Aquila',
  // Dusk: the moon's warm cream and the setting sun, never the site's cyan.
  accent: {
    '--app-accent': '#f2b48c',
    '--app-accent-strong': '#fbe6c4',
    '--app-accent-soft': 'rgb(242 180 140 / .1)',
    '--app-accent-line': 'rgb(242 180 140 / .26)',
    '--app-accent-glow': 'rgb(216 144 114 / .45)',
  },
};
