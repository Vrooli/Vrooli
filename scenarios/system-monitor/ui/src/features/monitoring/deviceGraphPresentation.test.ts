import { create } from '@bufbuild/protobuf';
import { describe, expect, it } from 'vitest';
import { DeviceSchema, GraphSchema, SubsystemSchema } from '@vrooli/proto-types/system-monitor/v1/devicegraph/devicegraph_pb';
import { deviceGraphSummary } from './deviceGraphPresentation';

const graph = create(GraphSchema, {
  available: true,
  devices: [create(DeviceSchema), create(DeviceSchema)],
  subsystems: [create(SubsystemSchema)],
});

describe('deviceGraphSummary', () => {
  it('distinguishes initial loading from a failed graph request', () => {
    expect(deviceGraphSummary(null)).toBe('Loading');
    expect(deviceGraphSummary(null, 'device graph request failed')).toBe('Unavailable');
  });

  it('never calls an unavailable graph ready', () => {
    expect(deviceGraphSummary(create(GraphSchema, { available: false }))).toBe('Unavailable');
  });

  it('reports the measured inventory and scopes a refresh failure to that inventory', () => {
    expect(deviceGraphSummary(graph)).toBe('2 devices · 1 subsystems');
    expect(deviceGraphSummary(graph, 'device graph refresh failed')).toBe('2 devices · 1 subsystems · Refresh failed');
  });
});
