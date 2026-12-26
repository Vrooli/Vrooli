import { readFileSync } from 'node:fs';

// Synthetic DTI8 replay inputs. These are scenario definitions, not host
// observations or claims that a served build diagnosed a real incident.
const origin = '2026-12-01T12:00:00.000Z';
const at = seconds => new Date(Date.parse(origin) + seconds * 1000).toISOString();
const measured = (signal, value, unit, source, seconds, capability, details = {}) => {
  const interval = details.counterIntervalSeconds;
  return {
    signal, status: 'measured', value, unit, source, observedAt: at(seconds), capability,
    ...details,
    ...(Number.isFinite(interval) && interval > 0
      ? { counterStartAt: at(seconds - interval), counterEndAt: at(seconds) }
      : {}),
  };
};
const unavailable = (signal, status, source, seconds, capability, reason) => ({
  signal, status, source, capability, reason,
  ...(status === 'stale'
    ? { observedAt: at(seconds), checkedAt: at(seconds + 120), freshnessBudgetSeconds: 60 }
    : status === 'failed' || status === 'not_yet_sampled' ? { attemptedAt: at(seconds) } : {}),
});
const invalid = (signal, rejectedValue, unit, source, seconds, capability, reason) => ({
  signal, status: 'failed', source, attemptedAt: at(seconds), capability, reason,
  rejectedValue, rejectedUnit: unit,
});

export const incidentCorpus = [
  {
    id: 'swap-stock-idle-flow', family: 'memory', host: 'machine-a', synthetic: true,
    evidence: [
      measured('swap_used_percent', 82, 'percent', 'fixture/proc-meminfo', 0, 'memory.swap_capacity'),
      measured('swap_in_bytes_per_second', 0, 'bytes per second', 'fixture/proc-vmstat', 0, 'memory.swap_in_counter', { counterIntervalSeconds: 10, counterDelta: 0, counterUnit: 'bytes' }),
      measured('psi_some_avg60', 1.2, 'percent', 'fixture/proc-pressure-memory', 0, 'linux.memory_pressure_stall'),
      measured('psi_full_avg60', 0, 'percent', 'fixture/proc-pressure-memory', 0, 'linux.memory_pressure_stall'),
    ],
    expected: { conclusion: 'allocated_swap_without_current_thrashing', level: 'normal', noFalseCertainty: true },
  },
  {
    id: 'swap-flow-thrashing', family: 'memory', host: 'machine-a', synthetic: true,
    evidence: [
      measured('swap_used_percent', 82, 'percent', 'fixture/proc-meminfo', 0, 'memory.swap_capacity'),
      measured('swap_in_bytes_per_second', 60 * 1024 * 1024, 'bytes per second', 'fixture/proc-vmstat', 0, 'memory.swap_in_counter', { counterIntervalSeconds: 10, counterDelta: 60 * 1024 * 1024 * 10, counterUnit: 'bytes' }),
      measured('psi_some_avg60', 22, 'percent', 'fixture/proc-pressure-memory', 0, 'linux.memory_pressure_stall'),
      measured('psi_full_avg60', 7, 'percent', 'fixture/proc-pressure-memory', 0, 'linux.memory_pressure_stall'),
      measured('major_faults_per_second', 1800, 'per second', 'fixture/proc-vmstat', 0, 'memory.major_fault_counter', { counterIntervalSeconds: 10, counterDelta: 18000, counterUnit: 'faults' }),
    ],
    expected: { conclusion: 'active_memory_thrashing', level: 'critical', noFalseCertainty: true },
  },
  {
    id: 'disk-capacity-pressure', family: 'disk', host: 'machine-a', synthetic: true,
    evidence: [
      measured('root_filesystem_capacity', 3, 'percent', 'fixture/statfs', 0, 'filesystem.capacity', { dimension: 'available_percent' }),
      measured('disk_read_rate', 0.4096, 'MB/s', 'fixture/linux-proc-diskstats', 0, 'linux.physical_disk_io_counters', { counterIntervalSeconds: 10, counterDelta: 8000, counterUnit: '512-byte sectors' }),
      measured('disk_write_rate', 0.2048, 'MB/s', 'fixture/linux-proc-diskstats', 0, 'linux.physical_disk_io_counters', { counterIntervalSeconds: 10, counterDelta: 4000, counterUnit: '512-byte sectors' }),
      measured('disk_queue_depth', 0, 'requests', 'fixture/linux-proc-diskstats', 0, 'linux.physical_disk_io_counters'),
    ],
    expected: { conclusion: 'capacity_pressure_without_io_saturation', level: 'warning', noFalseCertainty: true },
  },
  {
    id: 'disk-io-saturation', family: 'disk', host: 'machine-a', synthetic: true,
    evidence: [
      measured('root_filesystem_capacity', 58, 'percent', 'fixture/statfs', 0, 'filesystem.capacity', { dimension: 'available_percent' }),
      measured('disk_read_rate', 440, 'MB/s', 'fixture/linux-proc-diskstats', 0, 'linux.physical_disk_io_counters', { counterIntervalSeconds: 10, counterDelta: 8593750, counterUnit: '512-byte sectors' }),
      measured('disk_write_rate', 300, 'MB/s', 'fixture/linux-proc-diskstats', 0, 'linux.physical_disk_io_counters', { counterIntervalSeconds: 10, counterDelta: 5859375, counterUnit: '512-byte sectors' }),
      measured('disk_queue_depth', 15, 'requests', 'fixture/linux-proc-diskstats', 0, 'linux.physical_disk_io_counters'),
      measured('mode_breakdown', 34, 'percent', 'fixture/proc-stat', 0, 'cpu.mode_counters', { mode: 'iowait' }),
    ],
    expected: { conclusion: 'high_io_queue_and_iowait_without_capacity_pressure', level: 'warning', noFalseCertainty: true },
  },
  {
    id: 'network-transport-degradation', family: 'network', host: 'machine-a', synthetic: true,
    evidence: [
      measured('per_interface_counters', 1000, 'drops', 'fixture/proc-net-dev', 0, 'network.interface_counters.per_interface', { interface: 'eth0', counterField: 'receive_drops' }),
      measured('per_interface_counters', 2800, 'drops', 'fixture/proc-net-dev', 10, 'network.interface_counters.per_interface', { interface: 'eth0', counterField: 'receive_drops' }),
    ],
    expected: { conclusion: 'interface_receive_drop_counter_increased', level: 'warning', noFalseCertainty: true },
  },
  {
    id: 'busy-cpu-no-pressure-evidence', family: 'healthy-control', host: 'machine-a', synthetic: true,
    evidence: [
      measured('usage_percent', 94, 'percent', 'fixture/proc-stat', 0, 'cpu.counters'),
      measured('run_queue_depth', 1, 'processes', 'fixture/proc-loadavg', 0, 'cpu.run_queue'),
      measured('cpu_psi_some_avg10', 0.2, 'percent', 'fixture/proc-pressure', 0, 'linux.cpu_pressure_stall'),
      measured('cpu_psi_full_avg10', 0, 'percent', 'fixture/proc-pressure', 0, 'linux.cpu_pressure_stall'),
    ],
    expected: { conclusion: 'high_cpu_without_measured_pressure_or_proven_cause', level: 'unknown', noFalseCertainty: true },
  },
  {
    id: 'pressure-collector-lost', family: 'degraded-observation', host: 'machine-a', synthetic: true,
    evidence: [
      unavailable('psi_full_avg60', 'failed', 'fixture/proc-pressure-memory', 90, 'linux.memory_pressure_stall', 'collector unavailable'),
      unavailable('swap_in_bytes_per_second', 'stale', 'fixture/proc-vmstat', 0, 'memory.swap_in_counter', 'last observation exceeded freshness limit'),
    ],
    expected: { conclusion: 'memory_pressure_unknown', level: 'unknown', mayClearExistingAlert: false, noFalseCertainty: true },
  },
  {
    id: 'cpu-contention-with-pressure', family: 'cpu', host: 'machine-a', synthetic: true,
    evidence: [
      measured('usage_percent', 96, 'percent', 'fixture/proc-stat', 120, 'cpu.counters'),
      measured('run_queue_depth', 18, 'processes', 'fixture/proc-loadavg', 120, 'cpu.run_queue'),
      measured('cpu_psi_some_avg10', 31, 'percent', 'fixture/proc-pressure', 120, 'linux.cpu_pressure_stall'),
      measured('cpu_psi_full_avg10', 8, 'percent', 'fixture/proc-pressure', 120, 'linux.cpu_pressure_stall'),
    ],
    expected: { conclusion: 'cpu_contention_supported_by_queue_and_pressure', level: 'critical', noFalseCertainty: true },
  },
  {
    id: 'network-loss-bandwidth-unavailable', family: 'network', host: 'machine-a', synthetic: true,
    evidence: [
      measured('per_interface_counters', 10, 'drops', 'fixture/proc-net-dev', 180, 'network.interface_counters.per_interface', { interface: 'eth0', counterField: 'receive_drops' }),
      measured('per_interface_counters', 100, 'drops', 'fixture/proc-net-dev', 190, 'network.interface_counters.per_interface', { interface: 'eth0', counterField: 'receive_drops' }),
      unavailable('bandwidth_in_mbps', 'failed', 'fixture/proc-net-dev', 200, 'network.interface_counters', 'counter read failed'),
      unavailable('bandwidth_out_mbps', 'stale', 'fixture/proc-net-dev', 0, 'network.interface_counters', 'last rate exceeded freshness budget'),
    ],
    expected: { conclusion: 'interface_receive_drop_count_increased_bandwidth_unknown', level: 'warning', noFalseCertainty: true },
  },
  {
    id: 'disk-capacity-io-evidence-failed', family: 'disk', host: 'machine-a', synthetic: true,
    evidence: [
      measured('root_filesystem_capacity', 2, 'percent', 'fixture/statfs', 240, 'filesystem.capacity', { dimension: 'available_percent' }),
      unavailable('disk_read_rate', 'failed', 'fixture/linux-proc-diskstats', 240, 'linux.physical_disk_io_counters', 'device counter read failed'),
      unavailable('disk_write_rate', 'failed', 'fixture/linux-proc-diskstats', 240, 'linux.physical_disk_io_counters', 'device counter read failed'),
      unavailable('disk_queue_depth', 'not_yet_sampled', 'fixture/linux-proc-diskstats', 240, 'linux.physical_disk_io_counters', 'no queue observation in this cycle'),
    ],
    expected: { conclusion: 'capacity_pressure_io_state_unknown', level: 'warning', ioConclusion: 'unknown', noFalseCertainty: true },
  },
  {
    id: 'cpu-core-observation-stale', family: 'degraded-observation', host: 'machine-a', synthetic: true,
    evidence: [
      unavailable('usage_percent', 'stale', 'fixture/proc-stat', 0, 'cpu.counters', 'last CPU observation exceeded freshness budget'),
      unavailable('cpu_psi_some_avg10', 'unsupported', 'fixture/proc-pressure', 0, 'linux.cpu_pressure_stall', 'host does not expose this capability'),
      unavailable('cpu_psi_full_avg10', 'unsupported', 'fixture/proc-pressure', 0, 'linux.cpu_pressure_stall', 'host does not expose this capability'),
    ],
    expected: { conclusion: 'cpu_health_unknown_without_fresh_core_observation', level: 'unknown', noFalseCertainty: true },
  },
  {
    id: 'cpu-out-of-domain-value-rejected', family: 'degraded-observation', host: 'machine-a', synthetic: true,
    evidence: [
      invalid('usage_percent', 140, 'percent', 'fixture/proc-stat', 300, 'cpu.counters', 'value exceeded the 0–100 percent domain'),
      unavailable('run_queue_depth', 'not_yet_sampled', 'fixture/proc-loadavg', 300, 'cpu.run_queue', 'no run-queue sample in this cycle'),
    ],
    expected: { conclusion: 'cpu_health_unknown_after_invalid_core_value', level: 'unknown', noFalseCertainty: true },
  },
];

// Fixture compatibility is explicit and distinct from a native qualification.
for (const scenario of incidentCorpus) scenario.platformProfile = 'linux-amd64-fixture';

export const combinedMachineReplay = JSON.parse(readFileSync(new URL('./combined-machine-replay.json', import.meta.url), 'utf8'));
