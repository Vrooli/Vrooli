import { timestampDate } from '@bufbuild/protobuf/wkt';
import type { MetricsResponse } from '../../types';
import { formatReading, overviewReading } from '../metrics/overviewReadings';

const labels = {
  cpu: 'CPU', memory: 'Memory', gpu: 'GPU', disk: 'Disk usage', network: 'Inbound network',
} as const;

// Only reviewed labels, numbers and timestamps can cross this boundary.
export function snapshotPrompt(metrics?: MetricsResponse | null, now = Date.now()) {
  if (!metrics) return;
  const groups = new Map<string, string[]>();
  for (const type of Object.keys(labels) as Array<keyof typeof labels>) {
    const { resolvedValue } = overviewReading(type, metrics, now);
    const at = (type === 'network' ? metrics.networkBandwidthIn : metrics[type])?.observedAt;
    if (!at || resolvedValue == null) continue;
    const stamp = timestampDate(at).toISOString();
    const group = groups.get(stamp) ?? [];
    group.push(`${labels[type]} ${formatReading(resolvedValue)}${type === 'network' ? ' Mbps' : '%'}`);
    groups.set(stamp, group);
  }
  if (!groups.size) return;
  const samples = Array.from(groups, ([stamp, values]) =>
    `Observed at ${stamp.slice(0, 10)} ${stamp.slice(11, 23)} UTC\n${values.join('\n')}`);
  return `Help me investigate a slowdown. Vega measured these values.

${samples.join('\n\n')}

Ask when the slowdown occurred and compare the times. Missing values are unknown. Explain what the readings support, what they cannot establish and which Vega view to check next. Do not infer a cause from one sample. Use only this text. Do not run commands or change anything.`;
}
