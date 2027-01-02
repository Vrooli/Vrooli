import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { combinedMachineReplay, incidentCorpus } from './incident-corpus.mjs';

const byId = Object.fromEntries(incidentCorpus.map(item => [item.id, item]));

test('diagnostic cases have unique synthetic identity and complete observation witnesses', () => {
  assert.equal(new Set(incidentCorpus.map(item => item.id)).size, incidentCorpus.length);
  for (const scenario of incidentCorpus) {
    assert.equal(scenario.synthetic, true, scenario.id);
    assert.ok(scenario.host, scenario.id);
    assert.equal(scenario.platformProfile, 'linux-amd64-fixture', scenario.id);
    assert.ok(scenario.evidence.length, scenario.id);
    assert.ok(scenario.expected.conclusion, scenario.id);
    assert.equal(scenario.expected.noFalseCertainty, true, scenario.id);
    for (const observation of scenario.evidence) {
      assert.ok(observation.signal, scenario.id);
      assert.ok(observation.source, `${scenario.id}/${observation.signal}: source`);
      assert.ok(observation.capability, `${scenario.id}/${observation.signal}: capability`);
      if (observation.status === 'measured') {
        assert.ok(Number.isFinite(Date.parse(observation.observedAt)), `${scenario.id}/${observation.signal}: observation time`);
        assert.ok(Number.isFinite(observation.value), `${scenario.id}/${observation.signal}: measured value`);
        assert.ok(observation.unit, `${scenario.id}/${observation.signal}: unit`);
        assert.equal(observation.reason, undefined, `${scenario.id}/${observation.signal}: measured reason`);
      } else {
        assert.equal(observation.value, undefined, `${scenario.id}/${observation.signal}: unavailable value`);
        assert.ok(observation.reason, `${scenario.id}/${observation.signal}: unavailable reason`);
        if (observation.status === 'failed' || observation.status === 'not_yet_sampled') {
          assert.equal(observation.observedAt, undefined, `${scenario.id}/${observation.signal}: no valid observation time`);
          assert.ok(Number.isFinite(Date.parse(observation.attemptedAt)), `${scenario.id}/${observation.signal}: attempt time`);
        }
        if (observation.status === 'unsupported') assert.equal(observation.observedAt, undefined);
        if (observation.status === 'stale') {
          assert.ok(Number.isFinite(Date.parse(observation.observedAt)), `${scenario.id}/${observation.signal}: last valid time`);
          assert.ok(Date.parse(observation.checkedAt) - Date.parse(observation.observedAt) > observation.freshnessBudgetSeconds * 1000);
        }
      }
    }
  }
});

test('replay distinguishes swap allocation from thrashing using the same stock', () => {
  const idle = byId['swap-stock-idle-flow'];
  const thrashing = byId['swap-flow-thrashing'];
  const stock = scenario => scenario.evidence.find(item => item.signal === 'swap_used_percent').value;
  const flow = scenario => scenario.evidence.find(item => item.signal === 'swap_in_bytes_per_second').value;
  assert.equal(stock(idle), stock(thrashing));
  assert.equal(flow(idle), 0);
  assert.ok(flow(thrashing) > 0);
  assert.equal(idle.expected.level, 'normal');
  assert.equal(thrashing.expected.level, 'critical');
});

test('replay separates capacity pressure from I/O saturation and preserves a healthy busy control', () => {
  const capacity = byId['disk-capacity-pressure'];
  const saturation = byId['disk-io-saturation'];
  const busy = byId['busy-cpu-no-pressure-evidence'];
  const reading = (scenario, key) => scenario.evidence.find(item => item.signal === key).value;
  assert.ok(reading(capacity, 'root_filesystem_capacity') < reading(saturation, 'root_filesystem_capacity'));
  assert.ok(reading(saturation, 'disk_queue_depth') > reading(capacity, 'disk_queue_depth'));
  assert.equal(busy.expected.conclusion, 'high_cpu_without_measured_pressure_or_proven_cause');
  assert.equal(busy.expected.noFalseCertainty, true);
});

test('collector loss stays unknown and cannot clear an existing alert', () => {
  const lost = byId['pressure-collector-lost'];
  assert.equal(lost.expected.level, 'unknown');
  assert.equal(lost.expected.mayClearExistingAlert, false);
  assert.ok(lost.evidence.some(item => item.status === 'stale'));
  assert.ok(lost.evidence.some(item => item.status === 'failed'));
});

test('partial evidence keeps diagnosis scoped to the signals that are actually measured', () => {
  const cpuPressure = byId['cpu-contention-with-pressure'];
  const networkLoss = byId['network-loss-bandwidth-unavailable'];
  const diskCapacity = byId['disk-capacity-io-evidence-failed'];
  const staleCPU = byId['cpu-core-observation-stale'];
  const invalidCPU = byId['cpu-out-of-domain-value-rejected'];
  assert.equal(cpuPressure.expected.level, 'critical');
  assert.ok(cpuPressure.evidence.filter(item => item.signal.startsWith('cpu_')).every(item => item.status === 'measured'));
  assert.equal(networkLoss.expected.conclusion, 'interface_receive_drop_count_increased_bandwidth_unknown');
  const networkSamples = networkLoss.evidence.filter(item => item.signal === 'per_interface_counters');
  assert.ok(networkSamples.every(item => item.status === 'measured' && item.interface === 'eth0' && item.counterField === 'receive_drops'));
  assert.equal((networkSamples[1].value - networkSamples[0].value) / (Date.parse(networkSamples[1].observedAt) - Date.parse(networkSamples[0].observedAt)) * 1000, 9);
  assert.notEqual(networkLoss.evidence.find(item => item.signal === 'bandwidth_in_mbps').status, 'measured');
  assert.equal(diskCapacity.expected.ioConclusion, 'unknown');
  assert.equal(diskCapacity.evidence.find(item => item.signal === 'root_filesystem_capacity').status, 'measured');
  assert.ok(diskCapacity.evidence.filter(item => item.signal !== 'root_filesystem_capacity').every(item => item.status !== 'measured'));
  assert.equal(staleCPU.expected.level, 'unknown');
  assert.ok(staleCPU.evidence.every(item => item.status !== 'measured'));
  const rejected = invalidCPU.evidence.find(item => item.signal === 'usage_percent');
  assert.equal(rejected.status, 'failed');
  assert.equal(rejected.rejectedValue, 140);
  assert.equal(rejected.rejectedUnit, 'percent');
  assert.equal(rejected.value, undefined);
  assert.equal(invalidCPU.expected.level, 'unknown');
  const transport = byId['network-transport-degradation'].evidence;
  assert.equal((transport[1].value - transport[0].value) / (Date.parse(transport[1].observedAt) - Date.parse(transport[0].observedAt)) * 1000, 180);
  for (const scenario of [networkLoss, diskCapacity, staleCPU, invalidCPU]) {
    assert.equal(scenario.expected.noFalseCertainty, true);
    assert.ok(scenario.evidence.some(item => item.status !== 'measured'));
  }
});

test('combined replay preserves subject identity, discards late data, and recovers only when fresh', () => {
  const events = combinedMachineReplay.events;
  assert.ok(events.every((event, i) => i === 0 || Date.parse(events[i - 1].at) < Date.parse(event.at)));
  assert.equal(events[0].at, combinedMachineReplay.origin);
  const incident = events.find(event => event.host === 'machine-a' && event.cycle === 'a-1');
  const switchToB = events.find(event => event.type === 'switch_subject' && event.host === 'machine-b');
  const control = events.find(event => event.host === 'machine-b' && event.cycle === 'b-1');
  const late = events.find(event => event.type === 'late_response');
  const lost = events.find(event => event.type === 'collector_lost');
  const recovery = events.find(event => event.host === 'machine-a' && event.diagnosis === 'cpu_signal_recovered');
  assert.equal(incident.signal, 'usage_percent');
  assert.equal(incident.value, 96);
  assert.equal(control.value, 24);
  assert.equal(incident.source, control.source);
  assert.equal(incident.capability, control.capability);
  assert.equal(switchToB.generation, 2);
  assert.equal(late.generation, 1);
  assert.equal(late.disposition, 'discard');
  assert.equal(late.value, 100);
  assert.ok(Date.parse(late.observed_at) < Date.parse(late.at));
  assert.equal(lost.state, 'failed');
  assert.equal(lost.reason, 'collector unavailable');
  assert.equal(events.find(event => event.host === 'machine-a' && event.cycle === 'a-4').displayedLevel, 'unknown');
  assert.equal(recovery.value, 0);
  assert.equal(recovery.source, incident.source);
  assert.equal(recovery.capability, incident.capability);
  assert.equal(recovery.fresh, true);
  assert.equal(combinedMachineReplay.expected.recoveryRequiresFreshEvidence, true);
  assert.equal(incident.observed_at, incident.at);
  assert.equal(control.health_scope, 'cpu_signal_only');
  assert.equal(recovery.health_scope, 'cpu_signal_only');
  assert.equal(late.source_cycle, 'a-2');
  assert.equal(lost.observed_at, undefined);
  assert.ok(lost.attempted_at);
  assert.equal(combinedMachineReplay.expected.wholeMachineHealthVerdict, false);
  assert.deepEqual(combinedMachineReplay.expected.outcomes, ['incident', 'unknown', 'unknown']);
});

test('rate observations include a positive two-counter interval and unavailable states do not claim observation time', () => {
  for (const scenario of incidentCorpus) {
    for (const observation of scenario.evidence) {
      if (observation.status === 'measured' && /_per_second$|_rate$|_mbps$/.test(observation.signal)) {
        assert.ok(observation.counterIntervalSeconds > 0, `${scenario.id}/${observation.signal}: interval`);
        assert.ok(Number.isFinite(observation.counterDelta) && observation.counterDelta >= 0, `${scenario.id}/${observation.signal}: counter delta`);
        assert.ok(observation.counterUnit, `${scenario.id}/${observation.signal}: counter unit`);
        assert.equal(Date.parse(observation.counterEndAt), Date.parse(observation.observedAt));
        assert.equal(Date.parse(observation.counterEndAt) - Date.parse(observation.counterStartAt), observation.counterIntervalSeconds * 1000);
      }
      if (observation.status === 'failed' || observation.status === 'not_yet_sampled') {
        assert.equal(observation.observedAt, undefined, `${scenario.id}/${observation.signal}: no valid observation time`);
        assert.ok(observation.attemptedAt, `${scenario.id}/${observation.signal}: attempt time`);
      }
      if (observation.status === 'unsupported') assert.equal(observation.observedAt, undefined);
      if (observation.status === 'stale') {
        assert.ok(observation.observedAt);
        assert.ok(Date.parse(observation.checkedAt) - Date.parse(observation.observedAt) > observation.freshnessBudgetSeconds * 1000);
      }
    }
  }
  const rates = incidentCorpus.flatMap(scenario => scenario.evidence).filter(item => item.status === 'measured' && /_per_second$|_rate$|_mbps$/.test(item.signal));
  assert.ok(rates.length > 0);
});

test('every fixture signal and capability is declared in the metric contract', () => {
  const contract = readFileSync(new URL('../../docs/internal/METRIC_CONTRACT.md', import.meta.url), 'utf8');
  const rows = new Map(contract.split('\n').filter(line => line.startsWith('|')).map(line => {
    const cells = line.slice(1, -1).split('|').map(cell => cell.trim());
    return [cells[0].replaceAll('`', ''), cells];
  }));
  for (const scenario of incidentCorpus) {
    for (const observation of scenario.evidence) {
      const cells = rows.get(observation.signal);
      assert.ok(cells, `${scenario.id}/${observation.signal}: missing contract row`);
      assert.ok(cells[5]?.includes(`\`${observation.capability}\``), `${scenario.id}/${observation.signal}: capability mismatch`);
      if (observation.status === 'measured') {
        assert.ok(!cells[6]?.toLowerCase().startsWith('unsupported'), `${scenario.id}/${observation.signal}: measured on a platform the contract marks unsupported`);
      }
      if (observation.unit) assert.ok(cells[3]?.toLowerCase().includes(observation.unit.toLowerCase()), `${scenario.id}/${observation.signal}: unit ${observation.unit} missing from ${cells[3]}`);
    }
  }
});
