import type { ComputeInstance, ComputeSpendReceipt } from './types.js';

const currencyFormats = new Map<string, Intl.NumberFormat>();

export function formatMoney(minor: number, currency: string): string {
  const code = (currency || '').trim().toUpperCase();
  if (!Number.isFinite(minor) || !code) return `${String(minor)} minor units`;
  const whole = Math.trunc(minor / 100);
  const fraction = Math.abs(minor % 100).toString().padStart(2, '0');
  try {
    let format = currencyFormats.get(code);
    if (!format) {
      format = new Intl.NumberFormat(undefined, { style: 'currency', currency: code, currencyDisplay: 'code' });
      currencyFormats.set(code, format);
    }
    const digits = format.resolvedOptions().maximumFractionDigits ?? 2;
    if (digits === 2) return format.format(whole + Number(fraction) / 100);
  } catch {
    // Fall through to an unambiguous code-prefixed amount.
  }
  return `${code} ${whole}.${fraction}`;
}

export function formatTimestamp(value?: string): string {
  if (!value) return '—';
  const at = new Date(value);
  if (!Number.isFinite(at.getTime())) return '—';
  return at.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
}

export function formatClock(value?: string): string {
  if (!value) return '—';
  const at = new Date(value);
  if (!Number.isFinite(at.getTime())) return '—';
  return at.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' });
}

export function formatDuration(seconds?: number): string {
  if (seconds === undefined || !Number.isFinite(seconds)) return '—';
  const whole = Math.max(0, Math.floor(seconds));
  if (whole < 60) return `${whole} s`;
  if (whole < 3600) return `${Math.floor(whole / 60)} min`;
  if (whole < 86400) {
    const hours = Math.floor(whole / 3600);
    const minutes = Math.floor((whole % 3600) / 60);
    return minutes ? `${hours} h ${minutes} min` : `${hours} h`;
  }
  const days = Math.floor(whole / 86400);
  const hours = Math.floor((whole % 86400) / 3600);
  return hours ? `${days} d ${hours} h` : `${days} d`;
}

export function formatCountdown(seconds: number): string {
  const whole = Math.max(0, Math.floor(seconds));
  return `${Math.floor(whole / 60)}:${String(whole % 60).padStart(2, '0')}`;
}

export function providerLabel(provider: string): string {
  switch (provider) {
    case 'hetzner': return 'Hetzner';
    case 'digitalocean': return 'DigitalOcean';
    case 'adopted-vps': return 'Existing server';
    case 'local-qemu': return 'Local sandbox';
    case 'akash': return 'Akash';
    default: return provider || 'Provider';
  }
}

export function instanceName(instance: ComputeInstance): string {
  const display = instance.display_name?.trim();
  if (display) return display;
  if (instance.id) return instance.id.slice(0, 8);
  return providerLabel(instance.provider);
}

export function instanceStateLabel(state: string): string {
  switch (state) {
    case 'INSTANCE_STATE_RUNNING': return 'Online';
    case 'INSTANCE_STATE_REQUESTED':
    case 'INSTANCE_STATE_CREATING': return 'Starting';
    case 'INSTANCE_STATE_DRAINING': return 'Draining';
    case 'INSTANCE_STATE_DESTROYED': return 'Expired';
    case 'INSTANCE_STATE_ORPHANED': return 'Orphaned';
    case 'INSTANCE_STATE_UNKNOWN': return 'Unknown';
    default: return state ? state.replace(/^INSTANCE_STATE_/, '').toLowerCase().replace(/_/g, ' ') : 'Unknown';
  }
}

export function instanceTone(state: string): 'ok' | 'warn' | 'muted' {
  if (state === 'INSTANCE_STATE_RUNNING') return 'ok';
  if (state === 'INSTANCE_STATE_DESTROYED') return 'muted';
  return 'warn';
}

export function isTerminalReceipt(receipt: ComputeSpendReceipt): boolean {
  return ['fulfilled', 'refused', 'abandoned'].includes(receipt.request_state);
}

export function quoteCurrent(expiresAt: string | undefined, now = Date.now()): boolean {
  if (!expiresAt) return false;
  const expires = Date.parse(expiresAt);
  return Number.isFinite(expires) && expires > now;
}

export function errorText(error: unknown, fallback = 'The request could not be completed. Try again.'): string {
  if (error instanceof Error && error.message.trim()) return error.message;
  if (typeof error === 'string' && error.trim()) return error;
  return fallback;
}

export function sameScopes(left: string[] | undefined, right: string[] | undefined): boolean {
  if (!left || !right || left.length !== right.length) return false;
  const set = new Set(left.map(scope => scope.trim()));
  return right.every(scope => set.has(scope.trim()));
}
