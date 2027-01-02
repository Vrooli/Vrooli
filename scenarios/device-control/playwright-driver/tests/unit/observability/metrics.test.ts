import { handleMetrics } from '../../../src/observability/route';
import { metrics } from '../../../src/utils/metrics';
import { createMockHttpRequest, createMockHttpResponse, createTestConfig } from '../../helpers';

it('returns each metric once with its native names and exact labels', async () => {
  const escaped = 'nested, "key"';
  metrics.instructionErrors.inc({ type: escaped, error_kind: 'unavailable' });
  metrics.frameProcessingLatency.observe({ strategy: 'polling' }, 16);
  const res = createMockHttpResponse();
  const req = createMockHttpRequest({ method: 'GET', url: '/observability/metrics' });
  await handleMetrics(req, res, { config: createTestConfig() });
  expect(res.statusCode).toBe(200);
  const { summary, metrics: snapshot } = res.getJSON();
  expect(summary.total_metrics).toBe(Object.keys(snapshot).length);
  expect(snapshot.playwright_driver_instruction_errors_total).toMatchObject({
    type: 'counter',
    values: [{ value: 1, labels: { type: escaped, error_kind: 'unavailable' } }],
  });
  expect(snapshot.playwright_driver_instruction_errors).toBeUndefined();
  expect(snapshot.playwright_driver_frame_processing_ms.values).toContainEqual({
    metricName: 'playwright_driver_frame_processing_ms_sum',
    labels: { strategy: 'polling' },
    value: 16,
  });
});
