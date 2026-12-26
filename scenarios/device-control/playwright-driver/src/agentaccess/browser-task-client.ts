/** Optional programmatic client. The installed driver never loads an agent identity. */
import {
  type BrokerTaskTransport,
  type TraceDraftRequest,
  validTraceDraftRequest,
  validBrokerTask,
} from './playwright-mcp-adapter';

/** An owner-held authenticated request closure; it adds identity/grant headers out of band. */
export type AuthorizedPost = (
  url: string,
  body: Record<string, unknown>
) => Promise<{
  status: number;
  json(): Promise<unknown>;
  body?: ReadableStream<Uint8Array> | null;
}>;

const MAX_BROKER_RESPONSE_BYTES = 2 << 20;

/** Read production fetch bodies incrementally so a compromised/misconfigured
 * Broker cannot make an adapter retain an unbounded response. The json-only
 * fallback supports caller-owned transports that do not expose a stream. */
async function readBrokerJSON(response: {
  json(): Promise<unknown>;
  body?: ReadableStream<Uint8Array> | null;
}): Promise<unknown> {
  if (!response.body) return response.json();
  const reader = response.body.getReader();
  const chunks: Uint8Array[] = [];
  let total = 0;
  let done = false;
  try {
    while (!done) {
      const result = await reader.read();
      if (result.done) {
        done = true;
        continue;
      }
      const { value } = result;
      total += value.byteLength;
      if (total > MAX_BROKER_RESPONSE_BYTES) {
        await reader.cancel();
        throw new Error('Device Control response exceeds the size limit');
      }
      chunks.push(value);
    }
  } finally {
    reader.releaseLock();
  }
  const bytes = new Uint8Array(total);
  let offset = 0;
  for (const chunk of chunks) {
    bytes.set(chunk, offset);
    offset += chunk.byteLength;
  }
  try {
    return JSON.parse(new TextDecoder().decode(bytes)) as unknown;
  } catch {
    throw new Error('Device Control response is not valid JSON');
  }
}

/** HTTP transport for Device Control Agent Access task and observation routes. Credentials
 * stay in the trusted request closure and never enter MCP arguments or request bodies. */
export class BrowserTaskTransport implements BrokerTaskTransport {
  private readonly baseURL: string;
  constructor(
    apiURL: string,
    private readonly sessionId: string,
    private readonly authorizedPost: AuthorizedPost
  ) {
    if (
      !sessionId.trim() ||
      sessionId.trim() === '.' ||
      sessionId.trim() === '..' ||
      sessionId.length > 512
    )
      throw new Error('a pre-existing Device Control session ID is required');
    const parsed = new URL(apiURL);
    if (
      !['http:', 'https:'].includes(parsed.protocol) ||
      !/^https?:\/\/[^/?#]+\/?$/i.test(apiURL) ||
      /[\s@\\]/.test(apiURL) ||
      parsed.port === '0' ||
      parsed.username ||
      parsed.password ||
      parsed.pathname !== '/' ||
      parsed.search ||
      parsed.hash
    ) {
      throw new Error(
        'Device Control API URL must be an HTTP(S) origin without credentials, path, query, or fragment'
      );
    }
    this.baseURL = parsed.origin;
  }

  async runTask(sessionId: string, task: Record<string, unknown>): Promise<unknown> {
    if (!validBrokerTask(task))
      throw new Error('Device Control task is outside the fixed typed adapter contract');
    const result = await this.post(sessionId, 'task', task);
    if (task.operation === 'read' || task.operation === 'receipt') return result;
    const action = result as { session_id?: unknown; outcome?: { success?: unknown } } | null;
    if (action?.session_id !== sessionId || action.outcome?.success !== true)
      throw new Error('Device Control could not confirm the browser outcome');
    return { accepted: true };
  }

  async observe(sessionId: string): Promise<unknown> {
    return this.post(sessionId, 'observe', {});
  }

  async draftTrace(sessionId: string, request: TraceDraftRequest): Promise<unknown> {
    if (!validTraceDraftRequest(request))
      throw new Error('Device Control trace draft is outside the fixed typed contract');
    return this.post(sessionId, 'trace/draft', request);
  }

  private async post(
    sessionId: string,
    operation: 'task' | 'observe' | 'trace/draft',
    body: Record<string, unknown>
  ): Promise<unknown> {
    if (sessionId !== this.sessionId)
      throw new Error('Device Control transport is bound to a different session');
    if (Buffer.byteLength(JSON.stringify(body)) > 1 << 20)
      throw new Error('Device Control request exceeds the size limit');
    const response = await this.authorizedPost(
      `${this.baseURL}/api/v1/browser/sessions/${encodeURIComponent(sessionId)}/${operation}`,
      body
    );
    if (response.status < 200 || response.status >= 300) {
      await response.body?.cancel();
      if (response.status >= 300 && response.status < 400)
        throw new Error('BROKER_REDIRECT_DENIED');
      if (response.status === 422) throw new Error('BROWSER_ACTION_FAILED');
      throw new Error('Device Control denied or could not confirm the operation');
    }
    return readBrokerJSON(response);
  }
}

/**
 * Bind the adapter to Agent Manager's existing run environment. These values
 * are injected by the run owner (the CLI uses the same names); they are never
 * MCP arguments, and Device Control revalidates the identity/grant for every task call.
 */
export function createAgentManagerTaskTransport(sessionId: string): BrowserTaskTransport {
  const apiURL = process.env.DEVICE_CONTROL_API_BASE_URL?.trim();
  const identityToken = process.env.VROOLI_AGENT_IDENTITY_TOKEN?.trim();
  const grantReceipt = process.env.VROOLI_BROWSER_GRANT_RECEIPT?.trim();
  if (!apiURL)
    throw new Error('DEVICE_CONTROL_API_BASE_URL is required from the Agent Manager run context');
  if (!identityToken || !grantReceipt)
    throw new Error('Agent Manager identity and browser grant are required from the run context');

  const authorizedPost: AuthorizedPost = (url, body) => {
    return fetch(url, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Accept: 'application/json',
        'X-Agent-Identity-Token': identityToken,
        'X-Vrooli-Browser-Grant-Receipt': grantReceipt,
      },
      body: JSON.stringify(body),
      redirect: 'manual',
      signal: AbortSignal.timeout(45000),
    });
  };
  return new BrowserTaskTransport(apiURL, sessionId, authorizedPost);
}
