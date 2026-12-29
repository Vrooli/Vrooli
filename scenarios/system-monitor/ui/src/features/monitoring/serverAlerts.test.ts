import { create, type JsonObject } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';
import { AlertSchema, ListAlertsResponseSchema, RuleStateSchema, type Alert } from '@vrooli/proto-types/system-monitor/v1/alerts/alerts_pb';
import { toAlertFeed, warningBoundary } from './serverAlerts';

const evaluatedAt = timestampFromDate(new Date('2026-10-07T12:00:00Z'));

describe('toAlertFeed', () => {
  it('maps server condition alerts onto the panel model', () => {
    const response = create(ListAlertsResponseSchema, {
      monitoringActive: true,
      evaluatedAt,
      sustainSeconds: 300,
      evaluationIntervalSeconds: 20,
      alerts: [create(AlertSchema, {
        id: 'cond_memory_pressure_host_1',
        type: 'condition',
        severity: 'critical',
        ruleId: 'memory_pressure',
        message: 'Memory pressure is critical: swap-in 47.0 MiB/s.',
        openedAt: timestampFromDate(new Date('2026-10-07T11:50:00Z')),
        escalated: true,
        anomalyId: 'anomaly_memory_pressure_1',
      })],
      rules: [
        create(RuleStateSchema, { ruleId: 'cpu_usage', status: 'supported' }),
        create(RuleStateSchema, { ruleId: 'orphaned_agents', status: 'unsupported', reason: 'control plane does not classify orphans yet' }),
      ],
    });

    const { alerts, feed } = toAlertFeed(response);

    expect(alerts).toEqual([{
      id: 'cond_memory_pressure_host_1',
      timestamp: '2026-10-07T11:50:00.000Z',
      severity: 'critical',
      category: 'memory_pressure',
      operatorAck: true,
      message: 'Memory pressure is critical: swap-in 47.0 MiB/s.',
      resolved: false,
      details: 'Escalated to investigation (anomaly_memory_pressure_1)',
    }]);
    expect(feed.status).toBe('ready');
    expect(feed.evaluationIntervalSeconds).toBe(20);
    expect(feed.ruleIssues).toEqual([{ ruleId: 'orphaned_agents', status: 'unsupported', reason: 'control plane does not classify orphans yet' }]);
  });

  it('limits operator acknowledgments to open, unacknowledged conditions outside agent scopes', () => {
    const base = { type: 'condition', ruleId: 'cpu_usage', openedAt: evaluatedAt };
    const rows: Pick<Partial<Alert>, 'details' | 'ruleId' | 'ackedAt' | 'resolvedAt' | 'type'>[] = [
      { details: { owner_id: 'agent-scope:private' } },
      { details: { owner: 'agent-scope:private' } },
      { ruleId: 'owner_action_age' }, { ackedAt: evaluatedAt }, { resolvedAt: evaluatedAt }, { type: 'event' },
    ];
    const response = create(ListAlertsResponseSchema, {
      alerts: rows.map((row, i) => create(AlertSchema, { ...base, id: String(i), ...row })),
    });
    expect(toAlertFeed(response).alerts.some(a => a.operatorAck)).toBe(false);
  });

  it('keeps the warning severity the evaluator emits', () => {
    const response = create(ListAlertsResponseSchema, {
      monitoringActive: true,
      evaluatedAt,
      alerts: [create(AlertSchema, { id: 'a', severity: 'warning', ruleId: 'cpu_usage', message: 'CPU usage is 90.0%' })],
    });
    expect(toAlertFeed(response).alerts[0]?.severity).toBe('warning');
  });

  it('distinguishes a paused monitor and an evaluator that has not run from a healthy host', () => {
    expect(toAlertFeed(create(ListAlertsResponseSchema, { monitoringActive: false, evaluatedAt })).feed.status).toBe('paused');
    expect(toAlertFeed(create(ListAlertsResponseSchema, { monitoringActive: true })).feed.status).toBe('unevaluated');
  });

  it('maps an unrecognised severity, a missing open time and a ruleless alert without inventing data', () => {
    const response = create(ListAlertsResponseSchema, {
      monitoringActive: true,
      evaluatedAt,
      alerts: [create(AlertSchema, {
        id: 'legacy',
        type: 'threshold_violation',
        severity: 'severe',
        message: 'Disk usage spiked',
        resolvedAt: timestampFromDate(new Date('2026-10-07T12:05:00Z')),
      })],
    });

    expect(toAlertFeed(response).alerts[0]).toEqual({
      id: 'legacy',
      timestamp: '',
      severity: 'medium',
      category: 'threshold_violation',
      message: 'Disk usage spiked',
      resolved: true,
      details: undefined,
    });
  });
});

describe('warningBoundary', () => {
  it('requires a supported rule from the latest fresh pass and withdraws its marker on failure', () => {
    const { feed } = toAlertFeed(create(ListAlertsResponseSchema, {
      monitoringActive: true, evaluatedAt, evaluationIntervalSeconds: 20,
      rules: [
        { ruleId: 'cpu_usage', status: 'supported', warningPercent: 72.5, evaluatedAt },
        { ruleId: 'gpu_usage', status: 'unsupported', warningPercent: 70, evaluatedAt },
        { ruleId: 'memory_usage', status: 'supported', warningPercent: 80,
          evaluatedAt: timestampFromDate(new Date('2026-10-07T11:59:40Z')) },
      ],
    }));
    const now = Date.parse('2026-10-07T12:00:01Z');
    expect(warningBoundary(feed, 'cpu', now)).toBe(72.5);
    expect(warningBoundary(feed, 'gpu', now)).toBeUndefined();
    expect(warningBoundary(feed, 'memory', now)).toBeUndefined();
    expect(warningBoundary(feed, 'cpu', now + 120000)).toBeUndefined();
    expect(warningBoundary({ ...feed, status: 'error' }, 'cpu', now)).toBeUndefined();
  });
});

it('keeps sampled group evidence distinct from live host CPU and omits raw command data', () => {
  const alert = create(AlertSchema, {
    id: 'incident', ruleId: 'sustained_process_cpu', openedAt: evaluatedAt, message: 'private text',
    details: {owner: 'image-tools', command: 'sd-cli', first_seen: '2026-10-07T11:46:00Z', last_seen: '2026-10-07T11:59:50Z',
      cpu_percent: 509, sample_count: 161, possibly_truncated: true, cmdline: 'private arguments'},
  });
  const project = () => toAlertFeed(create(ListAlertsResponseSchema, {alerts:[alert]})).alerts[0];
  expect(project()?.message).toContain('image-tools · sd-cli · 509.0%');
  expect(project()?.details).toContain('161 samples');
  expect(project()?.details).toContain('Other groups may be missing');
  expect(JSON.stringify(project())).not.toContain('private');
  alert.details = {...alert.details, owner: 'desktop-app:chrome'};
  expect(project()?.message).toContain('chrome · sd-cli');
  alert.details = {...alert.details, owner: 'agent-scope:private-session'};
  expect(project()?.message).toContain('Coding agent');
  expect(JSON.stringify(project())).not.toContain('private');
  alert.details = {...alert.details, owner: 'unknown', command: 'private --password', last_seen: '2026-10-07T12:01:00Z'};
  expect(project()?.message).toContain('Unattributed');
  expect(project()?.details).toContain('unavailable');
  expect(JSON.stringify(project())).not.toContain('private');
});

describe('owner response notices', () => {
  const owner = 'agent-scope:vrooli-agent-codex-private';
  const source = create(AlertSchema, {
    id: 'cpu', ruleId: 'sustained_process_cpu', openedAt: evaluatedAt,
    ackedAt: timestampFromDate(new Date('2026-10-07T12:12:00Z')),
    details: { owner },
  });
  const notice = create(AlertSchema, {
    id: 'notice', ruleId: 'owner_action_age', message: owner,
    details: {
      source_alert_id: source.id, source_rule_id: source.ruleId, owner_id: owner,
      source_opened_at: '2026-10-07T12:00:00Z',
    },
  });

  it('links the active source and distinguishes a response from recovery', () => {
    const { alerts } = toAlertFeed(create(ListAlertsResponseSchema, { alerts: [notice, source] }));
    expect(alerts[0]).toMatchObject({ sourceAlertId: 'cpu', message: 'Owner responded after the deadline' });
    expect(alerts[1]).toMatchObject({ acknowledged: true, resolved: false });
    expect(JSON.stringify(alerts)).not.toContain(owner);
  });

  it('withholds navigation for stale, reassigned or resolved sources', () => {
    for (const change of [
      { openedAt: source.ackedAt }, { details: { owner: 'other' } },
      { resolvedAt: source.ackedAt }, { ruleId: 'other' },
    ]) {
      const { alerts } = toAlertFeed(create(ListAlertsResponseSchema, { alerts: [notice, { ...source, ...change }] }));
      expect(alerts[0]?.sourceAlertId).toBeUndefined();
      expect(alerts[0]?.message).toBe('Owner missed the acknowledgment deadline');
    }
  });
});

describe('memory pressure evidence', () => {
  const observedAt = '2025-12-14T10:10:00Z';
  const details: JsonObject = {
    observation_status: 'measured', observation_observed_at: observedAt, level: 'elevated',
    level_reason: 'Swap-in exceeded the limit', contributors_status: 'measured',
    contributors: [
      { pid: 73, name: 'compiler', owner: 'agent-scope:private-agent', fault_status: 'measured', major_faults_per_second: 4, swap_status: 'stale', swap_kb: 800 },
      { pid: 22, name: 'command --private', owner: 'unknown', swap_status: 'measured', swap_kb: 50 },
      { pid: 44, name: 'unmeasured', fault_status: 'failed', major_faults_per_second: 3 },
    ],
  };
  const read = (overrides = {}) => toAlertFeed(create(ListAlertsResponseSchema, {
    alerts: [{ ruleId: 'memory_pressure', message: 'raw private owner', details: { ...details, ...overrides } }],
  })).alerts[0];

  it('keeps the observed ranking and excludes command lines, scope IDs and stale counters', () => {
    const alert = read();
    expect(alert?.pressure).toEqual({ observedAt, contributors: [
      { name: 'compiler', pid: 73, owner: 'Coding agent', faults: 4 },
      { name: 'Process', pid: 22, owner: 'Unattributed', swapKiB: 50 },
    ] });
    expect(alert?.message).toContain('Swap-in exceeded the limit');
    expect(JSON.stringify(alert)).not.toContain('private');
  });

  it('drops contributor lists without measured, dated evidence', () => {
    expect(read({ contributors_status: 'stale' })?.pressure).toBeUndefined();
    expect(read({ observation_observed_at: 'invalid' })?.pressure).toBeUndefined();
    expect(read({ observation_observed_at: '2999-01-01T00:00:00Z' })?.pressure).toBeUndefined();
  });
});
