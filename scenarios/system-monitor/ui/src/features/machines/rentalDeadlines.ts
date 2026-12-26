import { useEffect, useReducer } from 'react';
import type { Machine } from '../../types';
import { readingBinding } from './presence';

export const providerLabel = {
  hetzner: 'Hetzner',
  digitalocean: 'DigitalOcean',
  'adopted-vps': 'Existing VPS',
} satisfies Record<NonNullable<Machine['rental']>['provider'], string>;

export function linkedTerms(machine: Machine) {
  return machine.id && readingBinding(machine) ? machine.rental : undefined;
}

const warningWindow = 30 * 60_000;

export function cleanupState(due: string | undefined, now: number) {
  if (!due) return;
  const remaining = Date.parse(due) - now;
  if (!Number.isFinite(remaining)) return;
  return remaining <= 0 ? 'overdue' : remaining <= warningWindow ? 'soon' : 'scheduled';
}

// Schedule only the next transition across the full inventory. Background tabs
// can suspend timers, so recompute from wall time on return.
export function useRentalClock(machines: Machine[]) {
  const [tick, refresh] = useReducer((tick: number) => tick + 1, 0);
  const now = Date.now();
  let next = Infinity;
  for (const machine of machines) {
    const due = linkedTerms(machine)?.cleanup_due_at;
    if (!due) continue;
    const deadline = Date.parse(due);
    if (deadline > now) next = Math.min(next, deadline - now > warningWindow ? deadline - warningWindow : deadline);
  }
  useEffect(() => {
    if (!Number.isFinite(next)) return;
    const timer = window.setTimeout(refresh, Math.min(2_147_483_647, Math.max(0, next - Date.now())));
    const resume = () => { if (!document.hidden) refresh(); };
    document.addEventListener('visibilitychange', resume);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener('visibilitychange', resume);
    };
  }, [next, tick]);
  return now;
}
