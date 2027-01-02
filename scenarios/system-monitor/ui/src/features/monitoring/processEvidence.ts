import type { Alert } from '@vrooli/proto-types/system-monitor/v1/alerts/alerts_pb';
import { timestampDate } from '@bufbuild/protobuf/wkt';

export const processLabel = (value: unknown) => typeof value === 'string' && /^[\w][\w.+-]{0,79}$/.test(value) ? value : undefined;
export function ownerLabel(value: unknown) {
  if (typeof value !== 'string' || value === 'unknown') return 'Unattributed';
  if (value.startsWith('agent-scope:')) return 'Coding agent';
  const [kind, name, extra] = value.split(':');
  if (!name) return processLabel(value) ?? 'Unattributed';
  if (extra === undefined && (kind === 'desktop-app' || kind === 'vrooli-service') && processLabel(name)) return name.replace(/-[a-f0-9]{24,}$/i, '');
  if (kind === 'systemd-unit') return 'System service';
  return 'Unattributed';
}

const stamp = new Intl.DateTimeFormat(undefined, {
  month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit', second: '2-digit', timeZoneName: 'shortOffset',
});

// This is a group observed across samples. A representative PID may already
// have been reused, and free-form command lines can contain credentials.
export function processEvidence(alert: Alert) {
  if (alert.ruleId !== 'sustained_process_cpu') return undefined;
  const details = alert.details;
  const owner = ownerLabel(details?.owner);
  const command = processLabel(details?.command);
  const group = [owner, command ?? 'Process group'].join(' · ');
  const first = typeof details?.first_seen === 'string' ? Date.parse(details.first_seen) : NaN;
  const last = typeof details?.last_seen === 'string' ? Date.parse(details.last_seen) : NaN;
  const opened = alert.openedAt ? timestampDate(alert.openedAt).getTime() : NaN;
  const cpu = details?.cpu_percent;
  const count = details?.sample_count;
  if (!(first < last && last <= opened) || typeof cpu !== 'number' || !Number.isFinite(cpu) || cpu < 0 ||
      typeof count !== 'number' || !Number.isSafeInteger(count) || count < 1) {
    return { title: group + ' · Sustained CPU alert', evidence: 'Opening sample evidence unavailable.' };
  }
  const title = group + ' · ' + cpu.toFixed(1) + '% average CPU at opening';
  const evidence = [
    String(count) + ' samples from ' + stamp.format(first) + ' to ' + stamp.format(last) + '.',
    '100% equals one logical CPU. The group may include multiple processes.',
    details?.possibly_truncated ? 'Other groups may be missing from this ranking.' : '',
  ].filter(Boolean).join(' ');
  return { title, evidence };
}

function measured(status: unknown, value: unknown) {
  return status === 'measured' && typeof value === 'number' && Number.isFinite(value) && value >= 0 ? value : undefined;
}

// Use the evaluator's ranking and observation time. The representative PID
// identifies a historical sample only, never a target for a process action.
export function pressureEvidence(alert: Alert) {
  if (alert.ruleId !== 'memory_pressure') return;
  const d = alert.details;
  if (d?.observation_status !== 'measured' || (d.level !== 'elevated' && d.level !== 'critical')) return;
  const reason = typeof d.level_reason === 'string' ? d.level_reason.trim() : '';
  const title = 'Memory pressure is ' + d.level + (reason ? ' · ' + reason : '');
  const observedAt = d.observation_observed_at;
  if (typeof observedAt !== 'string' || !(Date.parse(observedAt) <= Date.now()) ||
    d.contributors_status !== 'measured' || !Array.isArray(d.contributors)) return { title };
  const contributors = d.contributors.flatMap((row: unknown) => {
    if (!row || typeof row !== 'object' || Array.isArray(row)) return [];
    const entry = row as Record<string, unknown>;
    const pid = entry.pid;
    if (typeof pid !== 'number' || !Number.isSafeInteger(pid) || pid <= 0) return [];
    const faults = measured(entry.fault_status, entry.major_faults_per_second);
    const swapKiB = measured(entry.swap_status, entry.swap_kb);
    if (!(faults || swapKiB)) return [];
    return [{ pid, name: processLabel(entry.name) ?? 'Process', owner: ownerLabel(entry.owner), faults, swapKiB }];
  });
  return { title, sample: contributors.length ? { observedAt, contributors } : undefined };
}
