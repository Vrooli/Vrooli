import { timestampMs } from '@bufbuild/protobuf/wkt';
import type { Machine, MetricValue, ChartDataPoint } from '../../types';
import { protoFetch } from '../../shared/api/apiFetch';
import { parseMetricsTimelineResponse } from '../../shared/api/proto-contracts/metrics-snapshot';
import { requestWithDeadline } from '../../shared/asyncRequest';
import { observationMetadataIssue } from '../metrics/metricEvidence';
import { readingBinding } from './presence';

export const pageSize = 4;
export const windowSeconds = 600;
const interval = 30;
export type Timeline = ReturnType<typeof parseMetricsTimelineResponse>;
type Reading = { value: number; at: number };

function observation(metric: MetricValue | undefined, cycle: string, now: number): Reading | undefined {
  if (!metric?.observedAt || !cycle || metric.cycleId !== cycle || metric.state.case !== 'measured' ||
      metric.units !== 'percent' || observationMetadataIssue(metric.observedAt, metric.provenance, now)) return;
  const value = metric.state.value;
  const at = timestampMs(metric.observedAt);
  if (value >= 0 && value <= 100 && at >= now - windowSeconds * 1000) return { value, at };
}

export function snapshot(data: Timeline, now: number) {
  const series: ChartDataPoint[] = [];
  let cpu: Reading | undefined;
  let ram: Reading | undefined;
  let gap = false;
  const samples = data.samples.flatMap(sample => sample.timestamp ? [{ sample, at: timestampMs(sample.timestamp) }] : [])
    .sort((a, b) => a.at - b.at);
  for (const { sample, at } of samples) {
    cpu = observation(sample.cpu, sample.cycleId, now);
    ram = observation(sample.memory, sample.cycleId, now);
    if (at > now || at < now - windowSeconds * 1000) { cpu = ram = undefined; gap = true; continue; }
    if (ram) {
      const timestamp = new Date(ram.at).toISOString();
      if (series.at(-1)?.timestamp !== timestamp) series.push({ timestamp, value: ram.value, gapBefore: gap });
    }
    gap = !ram;
  }
  const times = [cpu, ram].flatMap(r => r ? [r.at] : []);
  return { cpu, ram, series, times, interval: data.sampleIntervalSeconds };
}

// Fetch one bounded page on demand. Registry refreshes that leave access
// unchanged never fan out into another round of telemetry requests.
export function loadPage(machines: Machine[], publish: (id: string, data: Timeline | null) => void) {
  const pending = machines.slice(0, pageSize).filter(m => !m.id || readingBinding(m));
  const active = new Set<AbortController>();
  async function run() {
    while (pending.length) {
      const machine = pending.shift();
      if (!machine) return;
      const params = new URLSearchParams({ view: 'fleet', window: String(windowSeconds), interval: String(interval) });
      if (machine.id) {
        params.set('node', machine.id);
        const binding = readingBinding(machine);
        if (!binding) continue;
        params.set('binding', binding);
      }
      const controller = new AbortController();
      active.add(controller);
      try {
        const result = await requestWithDeadline(controller, signal =>
          protoFetch(`/metrics/timeline?${params}`, parseMetricsTimelineResponse, { signal }));
        if (active.has(controller)) publish(machine.id, result.kind === 'value' && result.value.windowSeconds === windowSeconds
          && result.value.sampleIntervalSeconds === interval ? result.value : null);
      } catch {
        if (active.has(controller)) publish(machine.id, null);
      } finally {
        active.delete(controller);
      }
    }
  }
  void run();
  void run();
  return () => { pending.length = 0; for (const controller of active) controller.abort(); active.clear(); };
}
