import { randomUUID } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import {
  create,
  fromBinary,
  fromJson,
  toJson,
  type DescMessage,
  type DescMethodUnary,
  type JsonValue,
  type MessageInitShape,
  type MessageShape,
} from '@bufbuild/protobuf';
import {
  ActionDefinitionSchema,
  type ActionDefinition,
} from '@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb';
import {
  KeyboardParamsSchema,
  ShortcutParamsSchema,
  DragDropParamsSchema,
} from '@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb';
import {
  StepOutcomeSchema,
  type StepOutcome,
} from '@vrooli/proto-types/browser-automation-studio/v1/execution/driver_pb';
import { ExecutionMode } from '@vrooli/proto-types/browser-automation-studio/v1/workflows/definition_pb';
import { WorkflowsService } from '@vrooli/proto-types/browser-automation-studio/v1/api/service_pb';
import { actionTypeToString } from '../../src/proto/action-name';
import { SESSION_EXECUTION_HEADER, SESSION_LEASE_HEADER } from '../../src/routes/session-lease';
import { MAX_OUTCOME_BYTES } from '../../src/session/instruction-receipts';
import { openDriverFixture } from '../setup/protected-channel';
import { createTypedInstruction } from '../helpers/instruction-factory';
import type {
  CloseSessionRequest,
  SessionSpec,
  StartSessionRequest,
  StartSessionResponse,
} from '../../src/types';
export const TIMEOUT_MS = { request: 30000, wait: 10000 } as const;
export const VIEWPORT = { width: 640, height: 480 } as const;

type JourneyCleanup = { label: string; run: () => Promise<unknown> };

/** Own test-created resources and report every teardown failure after all attempts. */
export class JourneyResourceScope {
  private readonly cleanups: JourneyCleanup[] = [];

  add(label: string, cleanup: () => Promise<unknown>): void {
    this.cleanups.push({ label, run: cleanup });
  }

  async run<T>(body: (resources: this) => Promise<T>): Promise<T> {
    let value!: T;
    let bodyFailed = false;
    let bodyError: unknown;
    try {
      value = await body(this);
    } catch (error) {
      bodyFailed = true;
      bodyError = error;
    }

    const failures: Error[] = [];
    for (const cleanup of this.cleanups.splice(0).reverse()) {
      try {
        await cleanup.run();
      } catch (error) {
        failures.push(new Error(`Could not ${cleanup.label}`, { cause: error }));
      }
    }

    if (bodyFailed && failures.length > 0) {
      throw new AggregateError(
        [bodyError, ...failures],
        'Journey body and resource cleanup failed'
      );
    }
    if (bodyFailed) throw bodyError;
    if (failures.length > 0)
      throw new AggregateError(
        failures,
        `Journey resource cleanup failed: ${failures.map(({ message }) => message).join('; ')}`
      );
    return value;
  }
}

/** Run a journey body and always attempt every registered resource cleanup. */
export const withJourneyResources = <T>(
  body: (resources: JourneyResourceScope) => Promise<T>
): Promise<T> => new JourneyResourceScope().run(body);

type Box = { left: number; top: number; width: number; height: number };
const layout = JSON.parse(
  readFileSync(join(__dirname, '../../../fixtures/journey-site/layout.json'), 'utf8')
) as Record<'counter' | 'input' | 'paste' | 'compose' | 'challenge', Box>;
/** Viewport centre of a fixture control, for pointer input. */
export const target = (name: keyof typeof layout): { x: number; y: number } => {
  const box = layout[name];
  return { x: box.left + box.width / 2, y: box.top + box.height / 2 };
};

function required(name: string): string {
  const value = process.env[name];
  if (!value) throw new Error('Run this journey with jest.journeys.config.js');
  return value;
}

export const env = {
  get api(): string {
    return required('DEVICE_CONTROL_TEST_JOURNEY_API');
  },
  get projects(): string {
    return required('DEVICE_CONTROL_TEST_JOURNEY_ROOT');
  },
  get fixture(): string {
    return required('DEVICE_CONTROL_TEST_SITE');
  },
};

async function send(url: string, body?: unknown, expectedStatus?: number): Promise<unknown> {
  const response = await fetch(url, {
    method: body === undefined ? 'GET' : 'POST',
    headers: {
      'Content-Type': 'application/json',
      'Connect-Protocol-Version': '1',
      'X-Journey-Key': required('DEVICE_CONTROL_TEST_JOURNEY_KEY'),
    },
    body: body === undefined ? undefined : JSON.stringify(body),
    redirect: 'error',
    signal: AbortSignal.timeout(TIMEOUT_MS.request),
  });
  const text = await response.text();
  if (expectedStatus === undefined ? !response.ok : response.status !== expectedStatus) {
    const operation = new URL(url).pathname.split('/').at(-1);
    const name = operation && /^[a-zA-Z-]{1,50}$/.test(operation) ? operation : 'request';
    throw new Error(`Journey owner returned ${response.status} for ${name}`);
  }
  const result: unknown = text ? JSON.parse(text) : {};
  return result;
}

/** Call a browser Connect method by its generated descriptor. */
export async function rpc<I extends DescMessage, O extends DescMessage>(
  method: DescMethodUnary<I, O>,
  request: MessageInitShape<I>
): Promise<MessageShape<O>> {
  const body = await send(
    `${env.api}/${method.parent.typeName}/${method.name}`,
    toJson(method.input, create(method.input, request))
  );
  return fromJson(method.output, body as JsonValue, { ignoreUnknownFields: true });
}

/** Call a Device Control browser route whose body is a generated message. */
export async function rest<O extends DescMessage>(
  schema: O,
  path: string,
  body?: unknown
): Promise<MessageShape<O>> {
  return fromJson(schema, (await send(`${env.api}/api/v1/browser${path}`, body)) as JsonValue, {
    ignoreUnknownFields: true,
  });
}

/** Call a Device Control browser route whose body has no generated message. */
export const apiRoute = <T>(path: string, body?: unknown, expectedStatus?: number): Promise<T> =>
  send(`${env.api}/api/v1/browser${path}`, body, expectedStatus) as Promise<T>;

let direct: ReturnType<typeof openDriverFixture> | undefined;

// Only recording journeys need the local callback listener. The port is
// fixed before the first instruction and never comes from the running owner.
export async function startJourneyDriver(callbackPort?: number): Promise<void> {
  if (direct && callbackPort) throw new Error('Driver already bound to its owner');
  await (direct ??= openDriverFixture(callbackPort));
}

/** Instrument only the fresh page already bound to this exact fixture lease. */
export async function fixturePage(lease: Lease): Promise<import('playwright-core').Page> {
  if (!direct || lease.settled) throw new Error('No active fixture lease');
  return (await direct).leasePage(lease.sessionId, lease.executionId, lease.leaseId);
}

afterAll(async () => {
  await (await direct)?.close();
});

async function driverResponse(
  path: string,
  body?: unknown,
  expectedStatus?: number,
  headers?: Record<string, string>
): Promise<Response> {
  const fixture = await (direct ??= openDriverFixture());
  const response = await fixture.request(path, {
    method: body === undefined ? 'GET' : 'POST',
    headers: { 'Content-Type': 'application/json', ...headers },
    body: body === undefined ? undefined : JSON.stringify(body),
    signal: AbortSignal.timeout(TIMEOUT_MS.request),
  });
  if (expectedStatus === undefined ? !response.ok : response.status !== expectedStatus) {
    // A response can contain a screenshot, storage state, or page content.
    const failure = (await response.json().catch(() => null)) as { error?: unknown } | null;
    const code =
      typeof failure?.error === 'string' && /^[A-Z_]{1,64}$/.test(failure.error)
        ? failure.error
        : 'DRIVER_REQUEST_FAILED';
    throw new Error(`Driver returned HTTP ${response.status} (${code})`);
  }
  return response;
}

export async function driver<T>(path: string, body: unknown, expectedStatus?: number): Promise<T> {
  const response = await driverResponse(path, body, expectedStatus);
  return response.json() as Promise<T>;
}

export async function readSession<T>(lease: Lease, resource: string): Promise<T> {
  const response = await driverResponse(`/session/${lease.sessionId}/${resource}`, undefined, 200, {
    [SESSION_EXECUTION_HEADER]: lease.executionId,
    [SESSION_LEASE_HEADER]: lease.leaseId,
  });
  return response.json() as Promise<T>;
}

/** A typed action, built by the shared instruction factory. */
export const action = (type: string, params: Record<string, unknown>): ActionDefinition =>
  type === 'shortcut'
    ? create(ActionDefinitionSchema, {
        type: 21,
        params: {
          case: 'shortcut',
          value: create(ShortcutParamsSchema, {
            shortcut: String(params.shortcut),
            selector: params.selector as string | undefined,
          }),
        },
      })
    : type === 'keyboard'
      ? create(ActionDefinitionSchema, {
          type: 9,
          params: {
            case: 'keyboard',
            value: create(KeyboardParamsSchema, {
              key: params.key as string | undefined,
              keys: (params.keys as string[] | undefined) ?? [],
            }),
          },
        })
      : type === 'drag-drop'
        ? create(ActionDefinitionSchema, {
            type: 22,
            params: {
              case: 'dragDrop',
              value: create(DragDropParamsSchema, {
                sourceSelector: String(params.source),
                targetSelector: String(params.target),
                steps: 3,
              }),
            },
          })
        : (createTypedInstruction(type, params).action ?? create(ActionDefinitionSchema));

export type Lease = {
  sessionId: string;
  leaseId: string;
  executionId: string;
  sequence: number;
  settled?: boolean;
};
export const ownership = (lease: Lease): CloseSessionRequest => ({
  execution_id: lease.executionId,
  lease_id: lease.leaseId,
});

export async function openLease(
  options: {
    storageState?: SessionSpec['storage_state'];
    reuseMode?: SessionSpec['reuse_mode'];
    labels?: SessionSpec['labels'];
    viewport?: SessionSpec['viewport'];
    sessionProfileVersion?: SessionSpec['session_profile_version'];
    locale?: SessionSpec['locale'];
    timezone?: SessionSpec['timezone'];
    userAgent?: SessionSpec['user_agent'];
    browserProfile?: SessionSpec['browser_profile'];
  } = {}
): Promise<Lease> {
  const request: StartSessionRequest = {
    execution_id: randomUUID(),
    workflow_id: randomUUID(),
    session_options: {
      viewport: options.viewport ?? VIEWPORT,
      reuse_mode: options.reuseMode ?? 'fresh',
      frame_scale: 'css',
      base_url: env.fixture,
      storage_state: options.storageState,
      labels: options.labels,
      session_profile_version: options.sessionProfileVersion,
      locale: options.locale,
      timezone: options.timezone,
      user_agent: options.userAgent,
      browser_profile: options.browserProfile,
    },
  };
  const started = await driver<StartSessionResponse>('/session/start', request);
  if (!started.session_id || !started.lease_id) throw new Error('Driver returned no lease');
  return {
    sessionId: started.session_id,
    leaseId: started.lease_id,
    executionId: request.execution_id,
    sequence: started.last_instruction_sequence,
  };
}

export async function runAction(lease: Lease, definition: ActionDefinition): Promise<StepOutcome> {
  const sequence = ++lease.sequence;
  const invocation = `${lease.executionId}:${sequence}`;
  const nodeId = `journey-${sequence}`;
  const response = await driverResponse(
    `/session/${lease.sessionId}/run`,
    {
      ...ownership(lease),
      operation_sequence: sequence,
      invocation_id: invocation,
      attempt: 1,
      instruction: {
        index: sequence - 1,
        node_id: nodeId,
        action: toJson(ActionDefinitionSchema, definition),
      },
    },
    200,
    { 'X-Idempotency-Key': `${lease.leaseId}:${sequence}` }
  );
  const size = Number(response.headers.get('content-length'));
  if (
    response.headers.get('content-type') !== 'application/protobuf' ||
    !Number.isSafeInteger(size) ||
    size <= 0 ||
    size > MAX_OUTCOME_BYTES
  ) {
    await response.body?.cancel();
    throw new Error('Invalid driver receipt envelope');
  }
  const outcome = fromBinary(StepOutcomeSchema, new Uint8Array(await response.arrayBuffer()));
  if (
    outcome.executionId !== lease.executionId ||
    outcome.nodeId !== nodeId ||
    outcome.stepIndex !== sequence - 1 ||
    outcome.attempt !== 1 ||
    outcome.stepType !== actionTypeToString(definition.type) ||
    outcome.notes.invocation_id !== invocation ||
    outcome.notes.operation_sequence !== String(sequence)
  ) {
    throw new Error('Driver receipt does not belong to this instruction');
  }
  if (!outcome.success) {
    const code = outcome.failure?.code ?? '';
    throw new Error(
      `Driver rejected ${definition.params.case} (${/^[A-Z_]{1,64}$/.test(code) ? code : 'FAILED'}, kind ${outcome.failure?.kind})`
    );
  }
  return outcome;
}

export const closeLease = async (lease: Lease): Promise<unknown> => {
  const result = await driver(`/session/${lease.sessionId}/close`, ownership(lease));
  lease.settled = true;
  return result;
};
export const releaseLease = async (lease: Lease): Promise<unknown> => {
  const result = await driver(`/session/${lease.sessionId}/release`, ownership(lease));
  lease.settled = true;
  return result;
};

export function registerLeaseCleanup(resources: JourneyResourceScope, lease: Lease): void {
  resources.add('close driver lease', async () => {
    if (!lease.settled) await closeLease(lease);
  });
}

export function registerRecordingCleanup(resources: JourneyResourceScope, lease: Lease): void {
  resources.add('stop and acknowledge recording', () => stopAndAcknowledgeRecording(lease));
}

/** Stop capture and acknowledge the resulting durable timeline before closing its lease. */
export async function stopAndAcknowledgeRecording(lease: Lease): Promise<void> {
  const record = `/session/${lease.sessionId}/record`;
  await driver(`${record}/stop`, ownership(lease));
  const { entries } = await readSession<{ entries: Array<{ id?: string }> }>(
    lease,
    'record/actions'
  );
  const entry_ids = entries.flatMap(({ id }) => (id ? [id] : []));
  if (entry_ids.length > 0)
    await driver(`${record}/actions/ack`, { ...ownership(lease), entry_ids });
}

/** Run `body` with open leases and close every one afterwards, newest first. */
export async function withLeases<T>(
  body: (open: typeof openLease, resources: JourneyResourceScope) => Promise<T>
): Promise<T> {
  return withJourneyResources(async (resources) =>
    body(async (options) => {
      const lease = await openLease(options);
      registerLeaseCleanup(resources, lease);
      return lease;
    }, resources)
  );
}

/** A one-node observer workflow for ExecuteAdhocWorkflow. */
export function adhoc(
  name: string,
  nodeAction: ActionDefinition,
  waitForCompletion: boolean,
  resilience?: { maxAttempts: number; delayMs: number }
): MessageInitShape<typeof WorkflowsService.method.executeAdhocWorkflow.input> {
  return {
    metadata: { name: `${name} ${randomUUID()}` },
    flowDefinition: {
      metadata: { name, executionMode: ExecutionMode.OBSERVER },
      settings: { headless: true, timeoutMs: 20000 },
      nodes: [
        {
          id: randomUUID(),
          action: nodeAction,
          executionSettings: { timeoutMs: 20000, resilience },
        },
      ],
    },
    waitForCompletion,
    parameters: { headless: true, viewportWidth: VIEWPORT.width, viewportHeight: VIEWPORT.height },
  };
}

export type FixtureEffect = { sequence: number; context: string; held?: boolean };
export type FixtureState = {
  effects: FixtureEffect[];
  released: Array<{ sequence: number }>;
  inputs: Array<{ type: string; value: string; context: string }>;
  scrolls: Array<{ y: number }>;
  fingerprints: Array<Record<string, unknown>>;
  challenges: Array<{ context: string; completedBy: string }>;
  challengeVisits: Array<{ context: string }>;
  profileObservations: Array<{ context: string; localStorage: string | null }>;
  authObservations: Array<{ context: string; hasSyntheticAuth: boolean }>;
  retryAttempts: number;
};

export async function fixtureState(): Promise<FixtureState> {
  return (await fetch(new URL('/journey-state', env.fixture))).json() as Promise<FixtureState>;
}

/** Long-poll the fixture until more than `after` records of `kind` exist. */
export async function fixtureAfter(
  kind:
    | 'effect'
    | 'release'
    | 'input'
    | 'scroll'
    | 'fingerprint'
    | 'challenge'
    | 'challenge-visit'
    | 'profile-observation'
    | 'auth-observation',
  after: number
): Promise<FixtureState> {
  const url = new URL('/journey-wait', env.fixture);
  url.search = new URLSearchParams({
    kind,
    after: String(after),
    timeout_ms: String(TIMEOUT_MS.wait),
  }).toString();
  const response = await fetch(url, { signal: AbortSignal.timeout(TIMEOUT_MS.wait + 1000) });
  if (!response.ok) throw new Error(`Fixture saw no ${kind} after ${after} (${response.status})`);
  return response.json() as Promise<FixtureState>;
}

/** Wait until the fixture observes a matching input, without sleeping. */
export async function fixtureInput(
  match: (input: FixtureState['inputs'][number]) => boolean
): Promise<FixtureState['inputs'][number]> {
  let state = await fixtureState();
  for (;;) {
    const found = state.inputs.find(match);
    if (found) return found;
    state = await fixtureAfter('input', state.inputs.length).catch((error: Error) => {
      throw new Error(`${error.message} after ${state.inputs.length} fixture inputs`);
    });
  }
}
