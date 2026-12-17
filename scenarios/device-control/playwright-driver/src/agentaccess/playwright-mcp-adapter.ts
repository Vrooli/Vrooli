/* eslint-disable @typescript-eslint/no-var-requires -- Playwright publishes the MCP tools as a CommonJS export. */
/* eslint-disable @typescript-eslint/require-await -- The façade mirrors asynchronous methods required by the official MCP context contract, including methods that reject or return local state. */
/* eslint-disable @typescript-eslint/no-unnecessary-type-assertion -- Upstream task JSON is runtime-validated at the boundary before this narrow cast. */

import { EventEmitter } from 'node:events';

/** The subset of the existing Device Control browser surface that this adapter can call. */
export interface BrokerTaskTransport {
  runTask(sessionId: string, task: Record<string, unknown>): Promise<unknown>;
  observe?(sessionId: string): Promise<unknown>;
  draftTrace?(sessionId: string, request: TraceDraftRequest): Promise<unknown>;
}

export interface TraceDraftRequest extends Record<string, unknown> {
  name: string;
  description?: string;
  assertions: Array<Record<string, unknown>>;
}

const MAX_BROKER_RESPONSE_BYTES = 2 << 20;

const REF = /^e[0-9]{1,90}$/;
const PRESSABLE_KEY =
  /^(?:[A-Za-z0-9]|Enter|Tab|Escape|Backspace|Delete|Arrow(?:Left|Right|Up|Down)|Home|End|PageUp|PageDown|Space|F(?:[1-9]|1[0-2]))$/i;

function keyboardTask(key: string): Record<string, unknown> | undefined {
  const parts = key.split('+');
  let pressed: string;
  let modifiers: string[] = [];
  if (parts.length === 1) pressed = parts[0] ?? '';
  else if (
    parts.length === 2 &&
    ['control', 'ctrl', 'meta'].includes((parts[0] ?? '').toLowerCase())
  ) {
    modifiers = [(parts[0] ?? '').toLowerCase() === 'meta' ? 'meta' : 'ctrl'];
    pressed = parts[1] ?? '';
  } else return undefined;
  if (!PRESSABLE_KEY.test(pressed)) return undefined;
  return { operation: 'keyboard', key: pressed, ...(modifiers.length ? { modifiers } : {}) };
}

export function validBrokerTask(task: Record<string, unknown>): boolean {
  if (
    !task ||
    typeof task !== 'object' ||
    Array.isArray(task) ||
    typeof task.operation !== 'string'
  )
    return false;
  if (task.operation === 'read' || task.operation === 'receipt')
    return onlyKeys(task, ['operation']);
  if (task.operation === 'click') return onlyKeys(task, ['operation', 'ref']) && isRef(task.ref);
  if (task.operation === 'fill')
    return (
      onlyKeys(task, ['operation', 'ref', 'value']) &&
      isRef(task.ref) &&
      typeof task.value === 'string'
    );
  if (task.operation === 'navigate')
    return (
      onlyKeys(task, ['operation', 'url']) &&
      validToolArguments('browser_navigate', { url: task.url })
    );
  if (task.operation === 'keyboard')
    return (
      onlyKeys(task, ['operation', 'key', 'modifiers']) &&
      typeof task.key === 'string' &&
      PRESSABLE_KEY.test(task.key) &&
      (task.modifiers === undefined ||
        (Array.isArray(task.modifiers) &&
          task.modifiers.length === 1 &&
          ['ctrl', 'meta'].includes(String(task.modifiers[0]))))
    );
  return false;
}

export function validTraceDraftRequest(
  request: Record<string, unknown>
): request is TraceDraftRequest {
  if (!request || typeof request !== 'object' || Array.isArray(request)) return false;
  if (!onlyKeys(request, ['name', 'description', 'assertions'])) return false;
  if (
    typeof request.name !== 'string' ||
    !request.name.trim() ||
    (request.description !== undefined && typeof request.description !== 'string') ||
    !Array.isArray(request.assertions) ||
    request.assertions.length === 0
  )
    return false;
  return request.assertions.every(
    (assertion) => assertion && typeof assertion === 'object' && !Array.isArray(assertion)
  );
}

export interface BrokerBackedMcpOptions {
  sessionId: string;
  transport: BrokerTaskTransport;
}

type Params = Record<string, unknown>;
type Tool = { name: string; description: string; inputSchema: Params };
export type ToolResult = { content: [{ type: 'text'; text: string }]; isError?: boolean };
interface PlaywrightPeer {
  call(name: string, args: Params): Promise<ToolResult>;
  checkTools(names: string[]): Promise<void>;
  close(): Promise<void>;
}
interface BrokerHarness {
  list(): Promise<{ tools: Tool[] }>;
  call(name: string, input?: Params): Promise<ToolResult>;
  close(): Promise<void>;
}

const ref = {
  type: 'string',
  pattern: '^e[0-9]{1,90}$',
  description: 'Current reference from browser_snapshot',
};
const text = { type: 'string' };
function tool(
  name: string,
  description: string,
  properties: Params = {},
  required = Object.keys(properties)
): Tool {
  return {
    name,
    description,
    inputSchema: { type: 'object', properties, required, additionalProperties: false },
  };
}

const pageTools = [
  tool(
    'browser_snapshot',
    'Read accessible controls in the current tab. Use the newest references.'
  ),
  tool('browser_click', 'Click a control by reference.', { target: ref }),
  tool(
    'browser_type',
    'Replace a field with non-sensitive text. Ask the user to handle passwords and private information.',
    { target: ref, text }
  ),
  tool('browser_navigate', 'Visit a permitted HTTP or HTTPS URL in this tab.', {
    url: { type: 'string', format: 'uri' },
  }),
  tool('browser_press_key', 'Press a single supported key, optionally with Control or Meta.', {
    key: text,
  }),
];
const tools = [
  ...pageTools,
  tool('browser_receipt', 'Read this session’s settlement status and receipt.'),
  tool(
    'browser_draft_trace',
    'Preview an unsaved workflow from the accepted trace and typed assertions.',
    {
      name: { type: 'string', minLength: 1 },
      description: text,
      assertions: { type: 'array', minItems: 1, items: { type: 'object' } },
    },
    ['name', 'assertions']
  ),
];

export type Adapter = 'playwright-mcp' | 'typed-flow' | 'accessibility-first';
type RpcMessage = { id?: number; result?: unknown; error?: unknown };
interface Wire {
  onmessage?: (message: unknown) => void;
  onclose?: () => void;
  send(message: RpcMessage): Promise<void>;
  start(): Promise<void>;
  close(): Promise<void>;
}
interface PlaywrightTools {
  createConnection(
    config: Params,
    contextGetter: () => Promise<BrokerContextFacade>
  ): Promise<{
    connect(wire: Wire): Promise<void>;
    close(): Promise<void>;
  }>;
}

/** Use the published package export and MCP transport. The upstream server has no
 * listener and receives only fixed initialization data and validated tool calls. */
async function connectPlaywright(context: BrokerContextFacade): Promise<PlaywrightPeer> {
  const runtime = require('playwright-core/lib/coreBundle') as { tools: PlaywrightTools };
  const server = await runtime.tools.createConnection(
    {
      browser: { isolated: false },
      capabilities: ['core-input', 'core-navigation'],
      // An automatic snapshot would silently replace the caller's current refs.
      snapshot: { mode: 'none' },
      // The broker waits for the real browser. This façade has no network
      // requests of its own to settle after receiving an action result.
      timeouts: { settle: 0 },
      sharedBrowserContext: true,
      codegen: 'none',
      outputMaxSize: 0,
      saveSession: false,
      allowUnrestrictedFileAccess: false,
      ignoreRoots: true,
    },
    async () => context
  );
  let id = 0;
  let pending: ((message: RpcMessage) => void) | undefined;
  const wire: Wire = {
    async send(message) {
      if (message.id === id) pending?.(message);
    },
    async start() {},
    async close(): Promise<void> {
      wire.onclose?.();
    },
  };
  const request = (method: string, params: Params = {}): Promise<unknown> =>
    new Promise<unknown>((resolve, reject) => {
      if (pending || !wire.onmessage) return reject(new Error('Playwright connection unavailable'));
      const timer = setTimeout(() => {
        pending = undefined;
        reject(new Error('Playwright response timed out'));
      }, 45000);
      pending = (message): void => {
        clearTimeout(timer);
        pending = undefined;
        if (message.error) reject(new Error('Playwright request denied'));
        else resolve(message.result);
      };
      try {
        wire.onmessage({ jsonrpc: '2.0', id: ++id, method, params });
      } catch {
        clearTimeout(timer);
        pending = undefined;
        reject(new Error('Playwright request unavailable'));
      }
    });
  try {
    await server.connect(wire);
    const init = (await request('initialize', {
      protocolVersion: '2025-06-18',
      capabilities: {},
      clientInfo: { name: 'Device Control', version: '1' },
    })) as { serverInfo?: { version?: string } };
    if (init.serverInfo?.version !== '1.65.0')
      throw new Error('The approved Playwright runtime is required');
    wire.onmessage?.({ jsonrpc: '2.0', method: 'notifications/initialized' });
  } catch (error) {
    await server.close();
    throw error;
  }
  return {
    async call(name: string, args: Params): Promise<ToolResult> {
      const result = (await request('tools/call', { name, arguments: args })) as {
        isError?: boolean;
        content: Array<{ type: string; text: string }>;
      };
      if (result.isError || !Array.isArray(result.content))
        return denied('Device Control declined this browser action');
      // Never echo generated code, typed text, diagnostics or file references.
      if (name !== 'browser_snapshot') return success('Action completed');
      return success(
        result.content
          .filter((part) => part.type === 'text')
          .map((part) => part.text)
          .join('\n')
      );
    },
    async checkTools(names: string[]): Promise<void> {
      const list = (await request('tools/list')) as { tools: Array<{ name: string }> };
      if (!names.every((name) => list.tools.some((candidate) => candidate.name === name)))
        throw new Error('Missing required Playwright tools');
    },
    close: (): Promise<void> => server.close(),
  };
}

function success(value: unknown): ToolResult {
  return {
    content: [{ type: 'text', text: typeof value === 'string' ? value : JSON.stringify(value) }],
  };
}

function nativeTask(name: string, args: Params): Params | undefined {
  switch (name) {
    case 'browser_snapshot':
      return { operation: 'read' };
    case 'browser_click':
      return { operation: 'click', ref: args.target };
    case 'browser_type':
      return { operation: 'fill', ref: args.target, value: args.text };
    case 'browser_press_key':
      return keyboardTask(String(args.key));
    case 'browser_navigate':
      return { operation: 'navigate', url: args.url };
    default:
      return undefined;
  }
}

export async function createBrokerHarness(
  options: BrokerBackedMcpOptions,
  adapter: Adapter
): Promise<{ server: BrokerHarness; context: BrokerContextFacade }> {
  const { sessionId, transport } = options;
  if (!sessionId.trim()) throw new Error('A pre-existing Device Control session ID is required');
  const context = new BrokerContextFacade(sessionId, transport);
  const official = adapter === 'playwright-mcp' ? await connectPlaywright(context) : undefined;
  const selected =
    adapter === 'accessibility-first'
      ? tools.filter((tool) => tool.name === 'browser_snapshot')
      : tools;
  const server = {
    async list(): Promise<{ tools: Tool[] }> {
      if (official) await official.checkTools(pageTools.map((t) => t.name));
      return { tools: selected };
    },
    async call(name: string, input: Params = {}): Promise<ToolResult> {
      if (
        !selected.some((tool) => tool.name === name) ||
        !input ||
        typeof input !== 'object' ||
        Array.isArray(input)
      ) {
        return denied('This tool is outside the selected Device Control harness');
      }
      try {
        if (name === 'browser_receipt') {
          if (Object.keys(input).length)
            return denied('Receipt accepts no account or reservation fields');
          return success(await transport.runTask(sessionId, { operation: 'receipt' }));
        }
        if (name === 'browser_draft_trace') {
          if (!validTraceDraftRequest(input) || !transport.draftTrace)
            return denied('Expected a named draft with typed assertions');
          return success(await transport.draftTrace(sessionId, input));
        }
        if (!validToolArguments(name, input)) return denied('Invalid browser tool arguments');
        if (official) return await official.call(name, input);
        const task = nativeTask(name, input);
        if (!task) return denied('Invalid task');
        const result = await transport.runTask(sessionId, task);
        return success(task.operation === 'read' ? result : { accepted: true });
      } catch {
        return denied(
          'Device Control declined this request. Check the active grant and the latest snapshot.'
        );
      }
    },
    async close(): Promise<void> {
      await official?.close();
    },
  };
  return { server, context };
}

function validToolArguments(name: string, input: Record<string, unknown>): boolean {
  if (!input || typeof input !== 'object' || Array.isArray(input)) return false;
  if (name === 'browser_snapshot') return Object.keys(input).length === 0;
  if (name === 'browser_click') return onlyKeys(input, ['target']) && isRef(input.target);
  if (name === 'browser_type')
    return (
      onlyKeys(input, ['target', 'text']) && isRef(input.target) && typeof input.text === 'string'
    );
  if (name === 'browser_navigate') {
    if (!onlyKeys(input, ['url']) || typeof input.url !== 'string') return false;
    try {
      const url = new URL(input.url);
      return ['http:', 'https:'].includes(url.protocol) && !url.username && !url.password;
    } catch {
      return false;
    }
  }
  if (name === 'browser_press_key')
    return (
      onlyKeys(input, ['key']) &&
      typeof input.key === 'string' &&
      keyboardTask(input.key) !== undefined
    );
  return false;
}

function onlyKeys(input: Record<string, unknown>, allowed: string[]): boolean {
  return Object.keys(input).every((key) => allowed.includes(key));
}

function isRef(value: unknown): value is string {
  return typeof value === 'string' && REF.test(value);
}

function denied(message: string): ToolResult {
  return { ...success(message), isError: true };
}

interface AccessibilityNode {
  role?: string;
  name?: string;
  description?: string;
  states?: string[];
  ref?: string;
  children?: AccessibilityNode[];
}

interface AccessibilityTreeDocument {
  url?: string;
  current_url?: string;
  root: AccessibilityNode;
}

export class BrokerContextFacade extends EventEmitter {
  readonly page: BrokerPageFacade;
  readonly debugger = { pausedDetails: (): null => null };

  constructor(
    readonly sessionId: string,
    transport: BrokerTaskTransport
  ) {
    super();
    this.page = new BrokerPageFacade(this, transport);
  }

  pages(): BrokerPageFacade[] {
    return [this.page];
  }
  async settlementReceipt(): Promise<unknown> {
    return this.page.settlementReceipt();
  }
  browser(): undefined {
    return undefined;
  }
  isClosed(): boolean {
    return false;
  }
  checkUrlAllowed(url: string): void {
    if (/^(file|javascript|data):/i.test(url))
      throw new Error('URL scheme is outside the Device Control browser task contract');
  }
  route(): never {
    throw new Error('network routing is outside the Device Control browser task contract');
  }
  unroute(): never {
    throw new Error('network routing is outside the Device Control browser task contract');
  }
  addInitScript(): never {
    throw new Error('page scripts are outside the Device Control browser task contract');
  }
  newPage(): never {
    throw new Error('Device Control owns browser lifecycle; a new page cannot be created here');
  }
  close(): never {
    throw new Error('Device Control owns browser lifecycle; this façade cannot close the session');
  }
  cookies(): never {
    throw new Error('cookies are outside the Device Control browser task contract');
  }
  addCookies(): never {
    throw new Error('cookies are outside the Device Control browser task contract');
  }
}

export class BrokerPageFacade extends EventEmitter {
  private currentUrl = 'about:blank';
  private pageTitle = '';
  private readonly mainFrameFacade = {
    url: (): string => this.currentUrl,
    webmcp: { tools: async (): Promise<never[]> => [] },
  };
  readonly keyboard = {
    press: async (key: string): Promise<void> => {
      const task = keyboardTask(key);
      if (!task) throw new Error('key is outside the bounded Device Control keyboard contract');
      await this.transport.runTask(this.browserContext.sessionId, task);
    },
  };

  constructor(
    private readonly browserContext: BrokerContextFacade,
    private readonly transport: BrokerTaskTransport
  ) {
    super();
  }

  context(): BrokerContextFacade {
    return this.browserContext;
  }
  url(): string {
    return this.currentUrl;
  }
  frames(): Array<typeof this.mainFrameFacade> {
    return [this.mainFrameFacade];
  }
  mainFrame(): typeof this.mainFrameFacade {
    return this.mainFrameFacade;
  }
  async title(): Promise<string> {
    return this.pageTitle;
  }
  async settlementReceipt(): Promise<unknown> {
    return this.transport.runTask(this.browserContext.sessionId, { operation: 'receipt' });
  }
  isClosed(): boolean {
    return false;
  }
  async goto(url: string): Promise<void> {
    this.browserContext.checkUrlAllowed(url);
    const result = await this.transport.runTask(this.browserContext.sessionId, {
      operation: 'navigate',
      url,
    });
    this.currentUrl = resultString(result, ['url', 'current_url', 'final_url']) || url;
  }
  async waitForLoadState(): Promise<void> {
    /* Broker action receipts are the completion boundary. */
  }
  async ariaSnapshot(): Promise<string> {
    const tree = await this.readTree();
    this.currentUrl = resultString(tree, ['url', 'current_url']) || this.currentUrl;
    this.pageTitle = tree.root?.name ?? this.pageTitle;
    return formatTree(tree.root);
  }
  async ariaSnapshotJSON(): Promise<unknown> {
    return (await this.readTree()).root;
  }
  getByRef(ref: string): BrokerLocatorFacade {
    if (!isRef(ref)) throw new Error('only Device Control opaque accessibility refs are accepted');
    return new BrokerLocatorFacade(this, ref);
  }
  locator(selector: string): BrokerLocatorFacade {
    const match = /^aria-ref=(e[0-9]{1,90})$/.exec(selector);
    if (!match?.[1]) throw new Error('only Device Control opaque accessibility refs are accepted');
    return this.getByRef(match[1] ?? '');
  }
  $(selector: string): never {
    void selector;
    throw new Error('CSS/DOM element handles are not exposed by the Device Control façade');
  }
  evaluate(): never {
    throw new Error('page script execution is not exposed by the Device Control façade');
  }
  evaluateHandle(): never {
    throw new Error('page script execution is not exposed by the Device Control façade');
  }
  close(): never {
    throw new Error('Device Control owns browser lifecycle; this façade cannot close the session');
  }
  newPage(): never {
    throw new Error('Device Control owns browser lifecycle; this façade cannot create a page');
  }
  setViewportSize(): never {
    throw new Error('viewport changes are outside the Device Control task contract');
  }
  bringToFront(): never {
    throw new Error('page selection is owned by the Device Control session');
  }
  async consoleMessages(): Promise<never[]> {
    return [];
  }
  async pageErrors(): Promise<never[]> {
    return [];
  }
  async requests(): Promise<never[]> {
    return [];
  }
  async clearConsoleMessages(): Promise<void> {}
  async clearPageErrors(): Promise<void> {}

  async screenshot(): Promise<Buffer> {
    if (!this.transport.observe)
      throw new Error('Device Control observation transport is unavailable');
    const observation = (await this.transport.observe(this.browserContext.sessionId)) as {
      screenshot?: { data?: unknown; media_type?: unknown };
    } | null;
    const image = observation?.screenshot;
    if (
      !image ||
      (image.media_type !== 'image/png' && image.media_type !== 'image/jpeg') ||
      typeof image.data !== 'string' ||
      image.data.length === 0 ||
      !/^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/.test(image.data)
    ) {
      throw new Error('Device Control did not return a bounded PNG or JPEG screenshot');
    }
    const bytes = Buffer.from(image.data, 'base64');
    if (bytes.length === 0 || bytes.length > MAX_BROKER_RESPONSE_BYTES) {
      throw new Error('Device Control screenshot is empty or exceeds the adapter size limit');
    }
    return bytes;
  }
  async reload(): Promise<never> {
    throw new Error('reload is outside the Device Control task contract');
  }
  async goBack(): Promise<never> {
    throw new Error('history navigation is outside the Device Control task contract');
  }
  async goForward(): Promise<never> {
    throw new Error('history navigation is outside the Device Control task contract');
  }

  private async readTree(): Promise<AccessibilityTreeDocument> {
    const response = (await this.transport.runTask(this.browserContext.sessionId, {
      operation: 'read',
    })) as { tree?: AccessibilityTreeDocument; url?: string };
    const tree = response?.tree;
    if (!tree?.root || typeof tree.root !== 'object')
      throw new Error('Device Control did not return an accessibility tree');
    return { ...tree, url: response.url ?? tree.url };
  }

  async act(operation: 'click' | 'fill' | 'type', ref: string, value?: string): Promise<void> {
    if (!isRef(ref)) throw new Error('only Device Control opaque accessibility refs are accepted');
    const payload: Record<string, unknown> = { operation, ref };
    if (value !== undefined) payload.value = value;
    await this.transport.runTask(this.browserContext.sessionId, payload);
  }
}

export class BrokerLocatorFacade {
  constructor(
    private readonly page: BrokerPageFacade,
    private readonly ref: string
  ) {}
  describe(): BrokerLocatorFacade {
    return this;
  }
  async normalize(): Promise<{ toString(): string; selectorForQuery(): string }> {
    if (!isRef(this.ref)) throw new Error('invalid Device Control accessibility ref');
    return { toString: () => this.ref, selectorForQuery: () => `aria-ref=${this.ref}` };
  }
  async ariaSnapshot(): Promise<string> {
    const tree = await this.page.ariaSnapshot();
    const lines = tree.split('\n');
    const marker = `[ref=${this.ref}]`;
    const index = lines.findIndex((line) => line.includes(marker));
    return index < 0 ? '' : (lines[index] ?? '');
  }
  async ariaSnapshotJSON(): Promise<unknown> {
    return await this.page.ariaSnapshotJSON();
  }
  async click(options: Record<string, unknown> = {}): Promise<void> {
    assertSimpleClick(options);
    await this.page.act('click', this.ref);
  }
  async dblclick(): Promise<never> {
    throw new Error('double click is outside the Device Control task contract');
  }
  async fill(value: string): Promise<void> {
    await this.page.act('fill', this.ref, value);
  }
  async pressSequentially(value: string): Promise<void> {
    await this.page.act('type', this.ref, value);
  }
  async press(): Promise<never> {
    throw new Error('key presses are outside the Device Control task contract');
  }
  async check(): Promise<never> {
    throw new Error('checkbox actions are outside the Device Control task contract');
  }
  async uncheck(): Promise<never> {
    throw new Error('checkbox actions are outside the Device Control task contract');
  }
  async selectOption(): Promise<never> {
    throw new Error('selection actions are outside the Device Control task contract');
  }
  async hover(): Promise<never> {
    throw new Error('hover actions are outside the Device Control task contract');
  }
  async setInputFiles(): Promise<never> {
    throw new Error('file upload is outside the Device Control task contract');
  }
  async evaluate(): Promise<never> {
    throw new Error('page script execution is not exposed by the Device Control façade');
  }
}

function assertSimpleClick(options: Record<string, unknown>): void {
  if (options.button !== undefined && options.button !== 'left')
    throw new Error('only a left click is supported');
  if (
    options.modifiers !== undefined &&
    (!Array.isArray(options.modifiers) || options.modifiers.length)
  )
    throw new Error('modified clicks are outside the Device Control task contract');
  if (options.force === true)
    throw new Error('forced clicks are outside the Device Control task contract');
}

function resultString(value: unknown, keys: string[]): string {
  if (!value || typeof value !== 'object') return '';
  const source = value as Record<string, unknown>;
  for (const key of keys) if (typeof source[key] === 'string') return source[key] as string;
  return '';
}

// A page label must not forge another line, an actionable ref or the closing
// fence in a Playwright snapshot. Preserve the original text as JSON escapes.
function quotedLabel(value: string): string {
  return JSON.stringify(value).replace(
    /[[\]`\u2028\u2029]/g,
    (ch) => '\\u' + ch.charCodeAt(0).toString(16).padStart(4, '0')
  );
}

function formatTree(node: AccessibilityNode | undefined, depth = 0): string {
  if (!node) return '';
  const lines: string[] = [];
  const visit = (current: AccessibilityNode, level: number): void => {
    const indent = '  '.repeat(level);
    const token = /^[a-z][a-z0-9_-]*$/i;
    const role = current.role && token.test(current.role) ? current.role : 'generic';
    let line = `${indent}- ${role}`;
    if (current.name) line += ` ${quotedLabel(current.name)}`;
    for (const state of current.states ?? []) {
      if (token.test(state)) line += ` [${state}]`;
    }
    if (isRef(current.ref)) line += ` [ref=${current.ref}]`;
    lines.push(line);
    for (const child of current.children ?? []) visit(child, level + 1);
  };
  visit(node, depth);
  return lines.join('\n');
}
