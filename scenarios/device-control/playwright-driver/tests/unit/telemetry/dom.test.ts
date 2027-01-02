import { timestampMs } from '@bufbuild/protobuf/wkt';
import { captureDOMSnapshot } from '../../../src/telemetry/dom';
import { createMockPage, createTestConfig } from '../../helpers';

describe('Structural DOM evidence', () => {
  it('collects one bounded snapshot in the browser and keeps its preview and timestamp', async () => {
    const page = createMockPage();
    const config = createTestConfig();
    const html = '<html><body>' + 'x'.repeat(700) + '</body></html>';
    const evaluate = jest.spyOn(page, 'evaluate').mockResolvedValue(html);
    const content = jest.spyOn(page, 'content');
    const before = Date.now();
    const snapshot = await captureDOMSnapshot(page, config);
    expect(evaluate).toHaveBeenCalledTimes(1);
    expect(evaluate).toHaveBeenCalledWith(
      expect.any(Function),
      expect.objectContaining({
        maxBytes: config.telemetry.dom.maxSizeBytes,
      })
    );
    expect(content).not.toHaveBeenCalled();
    expect(snapshot).toMatchObject({ html, preview: html.slice(0, 512), truncated: false });
    if (!snapshot?.collectedAt) throw new Error('Missing collection time');
    expect(timestampMs(snapshot.collectedAt)).toBeGreaterThanOrEqual(before);
    expect(timestampMs(snapshot.collectedAt)).toBeLessThanOrEqual(Date.now());
  });

  it('ends the preview before a split Unicode character', async () => {
    const page = createMockPage();
    const prefix = 'a'.repeat(511);
    page.evaluate.mockResolvedValue(prefix + '🙂');
    const snapshot = await captureDOMSnapshot(page, createTestConfig());
    expect(snapshot?.preview).toBe(prefix);
    expect(snapshot?.html).toBe(prefix + '🙂');
  });

  it.each([
    ['a🙂b', 4, 'a', true],
    ['a🙂', 5, 'a🙂', false],
    ['1234567', 6, '123456', true],
    ['12345', 6, '12345', false],
  ] as const)('bounds %s within %i UTF-8 bytes', async (source, maxSizeBytes, html, truncated) => {
    const page = createMockPage();
    const config = createTestConfig();
    page.evaluate.mockResolvedValue(source);
    config.telemetry.dom.maxSizeBytes = maxSizeBytes;
    expect(await captureDOMSnapshot(page, config)).toMatchObject({
      html,
      preview: html,
      truncated,
    });
  });

  it('leaves the document alone with capture disabled', async () => {
    const page = createMockPage();
    const config = createTestConfig();
    config.telemetry.dom.enabled = false;
    const evaluate = jest.spyOn(page, 'evaluate');
    expect(await captureDOMSnapshot(page, config)).toBeUndefined();
    expect(evaluate).not.toHaveBeenCalled();
  });

  it('drops a failed observation without falling back to the raw document', async () => {
    const page = createMockPage();
    const content = jest.spyOn(page, 'content');
    page.evaluate.mockRejectedValue(new Error('Document detached'));
    expect(await captureDOMSnapshot(page, createTestConfig())).toBeUndefined();
    expect(content).not.toHaveBeenCalled();
  });
});
