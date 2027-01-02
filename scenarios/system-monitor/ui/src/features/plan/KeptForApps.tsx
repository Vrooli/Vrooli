import type { CapacityOverview } from '../capacity/types';
import { amountIn, poolKind, toNumber } from '../capacity/capacityFormat';

interface Held {
  name: string;
  parts: string[];
  givesWay: boolean;
}

/** "image-tools" as a person reads it: "Image tools". The part after a colon names one job, not the app. */
const appName = (owner: string): string => {
  const words = (owner.split(':')[0] ?? owner).replace(/[-_]+/g, ' ').trim();
  return words ? words.charAt(0).toUpperCase() + words.slice(1) : 'An app';
};

const PART = { cpu: '', ram: ' memory', vram: ' graphics', other: '' };

/** One line for each app, however many separate holds it has. */
function heldBy(overview: CapacityOverview): Held[] {
  const apps = new Map<string, { amounts: Map<string, number>; givesWay: boolean }>();
  for (const claim of overview.claims) {
    const name = appName(claim.ownerId);
    const app = apps.get(name) ?? { amounts: new Map<string, number>(), givesWay: true };
    app.amounts.set(claim.resourceKind, (app.amounts.get(claim.resourceKind) ?? 0) + toNumber(claim.amountBytes));
    app.givesWay &&= claim.yieldWhenIdle && !claim.protected;
    apps.set(name, app);
  }
  return [...apps].map(([name, { amounts, givesWay }]) => ({
    name, givesWay,
    parts: [...amounts].filter(([, amount]) => amount > 0).map(([kind, amount]) => amountIn(kind, amount).text + PART[poolKind(kind)]),
  })).filter(app => app.parts.length > 0);
}

const SHOWN = 5;

interface KeptForAppsProps {
  /** Null while it hasn't been read. */
  overview: CapacityOverview | null;
  failed: boolean;
  detailsOpen: boolean;
  onDetails: () => void;
}

export function KeptForApps({ overview, failed, detailsOpen, onDetails }: KeptForAppsProps) {
  const held = overview ? heldBy(overview) : [];
  return (
    <section className="plan-box" aria-label="Kept for apps">
      <h2>Kept for apps</h2>
      {held.length > 0 && (
        <ul className="plan-held">
          {held.slice(0, SHOWN).map(({ name, parts, givesWay }) => (
            <li key={name}><b>{name}</b>{parts.join(', ')}{givesWay && '. Gives way when needed'}</li>
          ))}
        </ul>
      )}
      {held.length > SHOWN && <p className="plan-none">And {held.length - SHOWN} more below.</p>}
      {held.length === 0 && <p className="plan-none">{overview ? 'Nothing is held here.' : failed ? 'This couldn’t be read.' : 'Reading…'}</p>}
      <p className="plan-none">A task only starts when its memory is free, and never while this computer is short of memory.</p>
      <button type="button" className="vc-link" aria-expanded={detailsOpen} onClick={onDetails}>
        Rules, queue and run history
      </button>
    </section>
  );
}
