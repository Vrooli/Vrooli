import { AIGatewayVisionClient, type GatewayRunRequest } from '../../../../src/ai/vision-client/gateway';
import { VisionModelError } from '../../../../src/ai/vision-client/types';
import { fetchJsonResponse, installFetchMock } from '../../../helpers';

const mockFetch = installFetchMock();

function payloadAt(index = 0): GatewayRunRequest {
  const body = mockFetch.mock.calls[index]?.[1]?.body;
  if (typeof body !== 'string') throw new Error('Expected a gateway request');
  return JSON.parse(body) as GatewayRunRequest;
}

function png(width = 1280, height = 720): Buffer {
  const image = Buffer.alloc(24);
  image.writeUInt32BE(0x89504e47, 0);
  image.writeUInt32BE(width, 16);
  image.writeUInt32BE(height, 20);
  return image;
}

function jpeg(width = 1280, height = 720): Buffer {
  const image = Buffer.alloc(24);
  image[0] = 0xff;
  image[1] = 0xd8;
  image[2] = 0xff;
  image[3] = 0xc0;
  image.writeUInt16BE(17, 4);
  image[6] = 8;
  image.writeUInt16BE(height, 7);
  image.writeUInt16BE(width, 9);
  return image;
}

const request = {
  screenshot: png(),
  goal: 'Click the login button',
  currentUrl: 'https://example.com/login',
  operationId: 'a'.repeat(64),
  recentActions: [
    { step: 1, type: 'scroll' as const, direction: 'down' as const, success: true, pageChanged: false },
    { step: 2, type: 'click' as const, success: false, pageChanged: false },
  ],
};

describe('AIGatewayVisionClient', () => {
  beforeEach(() => mockFetch.mockReset());

  it('sends only the server-resolved active browser binding and reuses its LPBS reservation', async () => {
    const valueJson = JSON.stringify({
      action: { type: 'click', elementId: 1 }, reasoning: 'continue', goalAchieved: false, confidence: 0.9,
    });
    mockFetch
      .mockResolvedValueOnce(fetchJsonResponse({ validated: true, valueJson, billingOperationId: 'lpbs-session-reservation' }))
      .mockResolvedValueOnce(fetchJsonResponse({ validated: true, valueJson, billingOperationId: 'lpbs-session-reservation' }));
    const client = new AIGatewayVisionClient({
      gatewayUrl: 'http://ai-gateway.test',
      browserSession: { runId: '87026a72-90ba-4e0b-9897-b2b09dc8a750', sessionId: 'bas-session-1', grantReceipt: 'opaque-grant' },
    });
    await client.analyze(request);
    await client.analyze({ ...request, operationId: 'b'.repeat(64) });

    const first = payloadAt(0);
    const second = payloadAt(1);
    expect(first.role).toBe('browser.extract');
    expect(first.browserSession).toEqual({
      runId: '87026a72-90ba-4e0b-9897-b2b09dc8a750', sessionId: 'bas-session-1', grantReceipt: 'opaque-grant',
    });
    expect(second.browserSession).toEqual({
      runId: '87026a72-90ba-4e0b-9897-b2b09dc8a750', sessionId: 'bas-session-1', grantReceipt: 'opaque-grant', reservationId: 'lpbs-session-reservation',
    });
  });

  it('sends an ordered multimodal conversation to the gateway', async () => {
    mockFetch.mockResolvedValueOnce(
      fetchJsonResponse({
        provider: 'lpbs',
        model: 'provider/model-verified',
        providerCallsMade: 1,
        applied: {
          maxOutputTokensEffective: 4096,
          maxOutputTokensSource: 'OUTPUT_CAP_SOURCE_ROLE_POLICY',
        },
        validated: true,
        valueJson: JSON.stringify({
          action: { type: 'click', elementId: 1 },
          reasoning: 'Clicking login',
          goalAchieved: false,
          confidence: 0.9,
        }),
        usage: {
          inputTokens: '1200',
          outputTokens: '30',
          inputTokensProvenance: 'USAGE_PROVENANCE_PROVIDER_REPORTED',
          outputTokensProvenance: 'USAGE_PROVENANCE_PROVIDER_REPORTED',
          costMicros: '48',
          costProvenance: 'USAGE_PROVENANCE_PROVIDER_REPORTED',
          creditsCharged: '3',
          accountingStatus: 'settled',
        },
      })
    );

    const client = new AIGatewayVisionClient({
      gatewayUrl: 'http://ai-gateway.test',
      profile: 'remote_only',
      authorization: 'Bearer signed-session-token',
      aiSource: 'vrooli-credits',
      privacyConsentGrant: 'opaque-signed-receipt',
    });
    const result = await client.analyze(request);

    expect(result.action).toEqual({ type: 'click', elementId: 1 });
    expect(result.tokensUsed).toEqual({
      promptTokens: 1200,
      completionTokens: 30,
      totalTokens: 1230,
    });
    expect(result.inferenceReceipt).toEqual({
      rootOperationId: request.operationId,
      source: 'vrooli-credits',
      providerCallsMade: 1,
      provider: 'lpbs',
      model: 'provider/model-verified',
      inputTokens: 1200,
      outputTokens: 30,
      inputTokensProvenance: 'USAGE_PROVENANCE_PROVIDER_REPORTED',
      outputTokensProvenance: 'USAGE_PROVENANCE_PROVIDER_REPORTED',
      costMicros: '48',
      costProvenance: 'USAGE_PROVENANCE_PROVIDER_REPORTED',
      creditsCharged: '3',
      accountingStatus: 'settled',
      applied: {
        maxOutputTokensEffective: 4096,
        maxOutputTokensSource: 'OUTPUT_CAP_SOURCE_ROLE_POLICY',
      },
    });
    const payload = payloadAt();
    expect(payload.role).toBe('extract.structured');
    expect(payload.profile).toBe('PROFILE_REMOTE_ONLY');
    expect(payload.privacyClass).toBe('PRIVACY_CLASS_CONFIDENTIAL');
    expect(payload.privacyProvenance).toBe('device_control.vision_navigation');
    expect(payload.rootOperationId).toBe(request.operationId);
    expect(payload.turns).toHaveLength(1);
    const turn = payload.turns[0];
    if (!turn) throw new Error('Missing observation');
    expect(turn.text.split(request.goal)).toHaveLength(2);
    expect(turn.text).toContain('1 scroll down ok');
    expect(turn.text).toContain('2 click failed');
    expect(turn.attachments).toHaveLength(1);
    expect(turn.attachments?.[0]?.mediaType).toBe('image/png');
    expect(turn.attachments?.[0]?.inlineBytes).toBe(request.screenshot.toString('base64'));
    expect(payload).not.toHaveProperty('apiKey');
    expect(payload).not.toHaveProperty('model');
    expect(mockFetch.mock.calls[0]?.[1]?.headers).toMatchObject({
      Authorization: 'Bearer signed-session-token',
    });
    expect(mockFetch.mock.calls[0]?.[1]?.headers).toMatchObject({
      'X-Vrooli-AI-Source': 'vrooli-credits',
    });
    expect(mockFetch.mock.calls[0]?.[1]?.headers).toMatchObject({
      'X-Vrooli-AI-Consent-Grant': 'opaque-signed-receipt',
    });
  });

  it('keeps the root operation identity visible when confidential remote routing is refused', async () => {
    mockFetch.mockResolvedValueOnce(
      fetchJsonResponse(
        { error: { message: 'confidential requests require a local provider' } },
        { status: 400 }
      )
    );
    const client = new AIGatewayVisionClient({
      gatewayUrl: 'http://ai-gateway.test',
      profile: 'remote_only',
    });
    await expect(client.analyze(request)).rejects.toThrow(
      `root_operation_id=${request.operationId}`
    );
  });

  it('preserves Gateway uncertain-outcome category and exact retry identity', async () => {
    mockFetch.mockResolvedValueOnce(
      fetchJsonResponse({
        error: {
          code: 'INFERENCE_ERROR_CODE_OUTCOME_UNCERTAIN',
          message: 'hosted outcome uncertain',
        },
      })
    );
    const client = new AIGatewayVisionClient({ gatewayUrl: 'http://ai-gateway.test' });
    try {
      await client.analyze(request);
      throw new Error('expected uncertain outcome');
    } catch (error) {
      expect(error).toBeInstanceOf(VisionModelError);
      expect(error).toMatchObject({ code: 'OUTCOME_UNCERTAIN', retryable: false });
      expect((error as Error).message).toContain(`root_operation_id=${request.operationId}`);
    }
  });

  it('preserves the actionable no-route category without suggesting a provider retry', async () => {
    mockFetch.mockResolvedValueOnce(
      fetchJsonResponse({
        error: {
          code: 'INFERENCE_ERROR_CODE_NO_ELIGIBLE_ROUTE',
          message: 'select an available source; no provider was called',
        },
      })
    );
    const client = new AIGatewayVisionClient({ gatewayUrl: 'http://ai-gateway.test' });
    try {
      await client.analyze(request);
      throw new Error('expected no eligible route');
    } catch (error) {
      expect(error).toBeInstanceOf(VisionModelError);
      expect(error).toMatchObject({ code: 'NO_ELIGIBLE_ROUTE', retryable: false });
      expect((error as Error).message).toContain('select an available source');
      expect((error as Error).message).not.toContain('root_operation_id=');
    }
  });

  it('sends only the current semantic labels in accessibility mode and omits address credentials', async () => {
    mockFetch.mockResolvedValueOnce(fetchJsonResponse({
      validated: true,
      valueJson: JSON.stringify({
        action: { type: 'click', elementId: 3 }, reasoning: 'Submit', goalAchieved: false, confidence: 0.95,
      }),
    }));
    const client = new AIGatewayVisionClient({ gatewayUrl: 'http://ai-gateway.test' });
    await client.analyze({
      ...request,
      screenshot: undefined,
      currentUrl: 'https://private:private@example.test/order?value=private#private',
      elementLabels: [{
        id: 3, tagName: 'button', selector: 'private', text: 'Submit',
        bounds: { x: 0, y: 0, width: 120, height: 40 },
      }],
    });
    const payload = payloadAt();
    expect(JSON.stringify(payload)).not.toContain('private');
    expect(payload.turns[0]?.text).toContain('[3] button "Submit"');
    expect(payload.turns[0]?.attachments).toBeUndefined();
  });

  it('propagates takeover to an in-flight inference and never retries it', async () => {
    const controller = new AbortController();
    mockFetch.mockImplementationOnce((_url, init) => new Promise((_resolve, reject) => {
      const pending = init?.signal;
      if (!pending) return reject(new Error('Missing cancellation signal'));
      pending.addEventListener('abort', () => reject(pending.reason), { once: true });
    }));
    const client = new AIGatewayVisionClient({ gatewayUrl: 'http://ai-gateway.test' });
    const pending = client.analyze({ ...request, signal: controller.signal });
    controller.abort(new Error('Human takeover'));
    await expect(pending).rejects.toThrow('Human takeover');
    await expect(client.analyze({ ...request, signal: controller.signal })).rejects.toThrow('Human takeover');
    expect(mockFetch).toHaveBeenCalledTimes(1);
  });

  it('accepts the JPEG screenshots produced by the browser capture path', async () => {
    mockFetch.mockResolvedValueOnce(
      fetchJsonResponse({
        validated: true,
        valueJson: JSON.stringify({
          action: { type: 'done' },
          reasoning: 'The page is ready.',
          goalAchieved: true,
          confidence: 0.9,
        }),
      })
    );

    const client = new AIGatewayVisionClient({ gatewayUrl: 'http://ai-gateway.test' });
    await client.analyze({ ...request, screenshot: jpeg(800, 600) });

    const payload = payloadAt();
    expect(payload.turns.at(-1)?.attachments?.[0]).toMatchObject({
      mediaType: 'image/jpeg',
      width: 800,
      height: 600,
    });
  });

  it('keeps the completion verdict in the decision envelope', async () => {
    mockFetch.mockResolvedValueOnce(
      fetchJsonResponse({
        validated: true,
        valueJson: JSON.stringify({
          action: { type: 'done', result: 'The page is visible.' },
          reasoning: 'The application page is visible.',
          goalAchieved: true,
          confidence: 0.9,
        }),
      })
    );

    const client = new AIGatewayVisionClient({ gatewayUrl: 'http://ai-gateway.test' });
    const result = await client.analyze(request);

    expect(result.action).toEqual({
      type: 'done',
      result: 'The page is visible.',
    });
    expect(result.goalAchieved).toBe(true);
  });

  it('rejects screenshots whose dimensions cannot be determined', async () => {
    jest.useFakeTimers();
    try {
      const client = new AIGatewayVisionClient({ gatewayUrl: 'http://ai-gateway.test' });
      await expect(
        client.analyze({ ...request, screenshot: Buffer.from('not an image') })
      ).rejects.toMatchObject({ code: 'PARSE_ERROR' });
      expect(mockFetch).not.toHaveBeenCalled();
      expect(jest.getTimerCount()).toBe(0);
    } finally {
      jest.useRealTimers();
    }
  });

  it('requires a configured gateway URL', () => {
    expect(() => new AIGatewayVisionClient({ gatewayUrl: '' })).toThrow(VisionModelError);
  });
});
