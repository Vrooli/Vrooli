import type { DeviceGraph } from '../../types';

export function deviceGraphSummary(graph: DeviceGraph | null, error?: string): string {
  if (!graph) return error ? 'Unavailable' : 'Loading';
  if (!graph.available) return 'Unavailable';
  const count = `${String(graph.devices.length)} devices · ${String(graph.subsystems.length)} subsystems`;
  return error ? `${count} · Refresh failed` : count;
}
