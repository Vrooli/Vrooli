import { handleRecordInput, handleRecordViewport } from '../../../src/routes/record-mode/recording-input';
import { enqueuePageMutation, isPointerButtonDown, resetPageInputState, setPointerButtonDown, settlePageInput } from '../../../src/session/live-input';
import { createDeferred, createMockHttpRequest, createMockHttpResponse, createMockPage, createTestConfig } from '../../helpers';
import type { SessionManager } from '../../../src/session';
import { updateFrameStreamViewport } from '../../../src/frame-streaming';
import { SessionNotFoundError } from '../../../src/utils';
import { DriverPageBindings } from '../../../src/session/page-bindings';
import { activePageInputSource, selectActivePage } from '../../../src/session/active-page';
import { recordingTarget } from '../../../src/session/recording-target';

jest.mock('../../../src/session/recording-target', () => ({ recordingTarget: jest.fn() }));

jest.mock('../../../src/frame-streaming', () => ({
  updateFrameStreamViewport: jest.fn().mockResolvedValue({ success: true }),
}));

describe('recording input routes', () => {
  const config = createTestConfig();
  let mockPage: ReturnType<typeof createMockPage>;
  let sessionManager: Pick<SessionManager, 'getSession' | 'getSessionForLease' | 'updateActivity'>;

  beforeEach(() => {
    jest.clearAllMocks();
    mockPage = createMockPage({
      mouse: {
        move: jest.fn().mockResolvedValue(undefined),
        down: jest.fn().mockResolvedValue(undefined),
        up: jest.fn().mockResolvedValue(undefined),
        click: jest.fn().mockResolvedValue(undefined),
        wheel: jest.fn().mockResolvedValue(undefined),
      } as unknown as ReturnType<typeof createMockPage>['mouse'],
      keyboard: {
        type: jest.fn().mockResolvedValue(undefined),
        press: jest.fn().mockResolvedValue(undefined),
        down: jest.fn().mockResolvedValue(undefined),
        up: jest.fn().mockResolvedValue(undefined),
      } as unknown as ReturnType<typeof createMockPage>['keyboard'],
      setViewportSize: jest.fn().mockResolvedValue(undefined),
      viewportSize: jest.fn().mockReturnValue({ width: 800, height: 600 }),
    });
    const pageBindings = new DriverPageBindings(); pageBindings.register(mockPage, 'selected-page');
    const session = { phase: 'ready', ownerExecutionId: 'owner', leaseId: 'lease', page: mockPage, pageBindings, createdAt: new Date(), instructionCount: 0 } as ReturnType<SessionManager['getSession']>;
    sessionManager = {
      getSession: (): ReturnType<SessionManager['getSession']> => session,
      getSessionForLease: (id: string, owner: string, lease: string): ReturnType<SessionManager['getSession']> => {
        if (owner !== session.ownerExecutionId || lease !== session.leaseId) throw new SessionNotFoundError(id);
        return session;
      },
      updateActivity: jest.fn(),
    };
  });

  it.each(['missing', 'stale', 'released', 'current'])('admits only the current caller lease before input effects: %s [REQ:BAS-RH-J17]', async (envelope) => {
    const session = { phase: 'ready', ownerExecutionId: 'owner', leaseId: 'lease', page: mockPage };
    const manager = {
      getSession: jest.fn(() => session),
      getSessionForLease: (_id: string, owner: string, lease: string) => {
        if (owner !== session.ownerExecutionId || lease !== session.leaseId || envelope === 'released') throw new SessionNotFoundError('input');
        return session;
      },
      updateActivity: jest.fn(),
    } as unknown as SessionManager;
    const lease = envelope === 'missing' ? {} : envelope === 'stale'
      ? { execution_id: 'old-owner', lease_id: 'old-lease' } : { execution_id: 'owner', lease_id: 'lease' };
    const res = createMockHttpResponse();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: { ...lease, type: 'pointer', action: 'click', x: 12, y: 34 } }), res, 'input', manager, config);
    expect(res.statusCode).toBe(envelope === 'current' ? 200 : envelope === 'missing' ? 400 : 404);
    expect(mockPage.mouse.click).toHaveBeenCalledTimes(envelope === 'current' ? 1 : 0);
    if (envelope !== 'current') {
      expect(manager.getSession).not.toHaveBeenCalled();
      expect(manager.updateActivity).not.toHaveBeenCalled();
    }
  });

  it('denies mutation under an observe-only profile and admits an in-scope act profile', async () => {
    const session = sessionManager.getSession('test');
    Object.assign(session, { spec: { permission_profile: {
      effect: 'observe', approval: 'none', view: true, control: false, url_allow: ['https://example.com/*'],
    } } });
    const denied = createMockHttpResponse();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'click', x: 12, y: 34,
    } }), denied, 'test', sessionManager as SessionManager, config);
    expect(denied.statusCode).toBe(403);
    expect(mockPage.mouse.click).not.toHaveBeenCalled();

    Object.assign(session, { spec: { permission_profile: {
      effect: 'act', approval: 'none', view: true, control: true, url_allow: ['https://example.com/*'],
    } } });
    const allowed = createMockHttpResponse();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'click', x: 12, y: 34,
    } }), allowed, 'test', sessionManager as SessionManager, config);
    expect(allowed.statusCode).toBe(200);
    expect(mockPage.mouse.click).toHaveBeenCalledTimes(1);
  });

  it('allows exact-lease release cleanup after revocation but denies page input before effect', async () => {
    const session = sessionManager.getSession('test');
    Object.assign(session, { spec: { permission_profile: {
      effect: 'observe', approval: 'none', view: true, control: false, url_allow: ['https://example.com/*'],
    } } });
    setPointerButtonDown(mockPage, 'left', true);

    const release = createMockHttpResponse();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'release', button: 'left', modifiers: [],
    } }), release, 'test', sessionManager as SessionManager, config);
    expect(release.statusCode).toBe(200);
    expect(mockPage.mouse.up).toHaveBeenCalledTimes(1);
    expect(mockPage.mouse.move).not.toHaveBeenCalled();
    expect(mockPage.keyboard.down).not.toHaveBeenCalled();

    const click = createMockHttpResponse();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'click', x: 4, y: 8,
    } }), click, 'test', sessionManager as SessionManager, config);
    expect(click.statusCode).toBe(403);
    expect(mockPage.mouse.click).not.toHaveBeenCalled();
  });

  it('denies stale-lease cleanup and malformed release modifiers before any input effect', async () => {
    const stale = createMockHttpResponse();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'wrong-owner', lease_id: 'old-lease', type: 'pointer', action: 'release', button: 'left', modifiers: [],
    } }), stale, 'test', sessionManager as SessionManager, config);
    expect(stale.statusCode).toBe(404);
    expect(mockPage.mouse.up).not.toHaveBeenCalled();

    const malformed = createMockHttpResponse();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'release', button: 'left', modifiers: ['Control'],
    } }), malformed, 'test', sessionManager as SessionManager, config);
    expect(malformed.statusCode).toBe(400);
    expect(mockPage.mouse.up).not.toHaveBeenCalled();
    expect(mockPage.mouse.move).not.toHaveBeenCalled();
    expect(mockPage.keyboard.down).not.toHaveBeenCalled();
  });

  it.each(['down', 'up'] as const)('rejects a lease handoff before the second pointer %s operation', async (action) => {
    const session = sessionManager.getSession('test');
    jest.mocked(mockPage.mouse.move).mockImplementation(() => { session.leaseId = 'replacement'; return Promise.resolve(); });
    const res = createMockHttpResponse();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: { execution_id: 'owner', lease_id: 'lease', type: 'pointer', action, x: 12, y: 34 } }), res, 'test', sessionManager as SessionManager, config);
    expect(res.statusCode).toBe(404);
    expect(mockPage.mouse.down).not.toHaveBeenCalled();
    expect(mockPage.mouse.up).not.toHaveBeenCalled();
  });

  it('rejects input when ownership changes while reading the body', async () => {
    const res = createMockHttpResponse();
    const pending = handleRecordInput(createMockHttpRequest({ method: 'POST', body: { execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'click' } }), res, 'test', sessionManager as SessionManager, config);
    sessionManager.getSession('test').leaseId = 'replacement';
    await pending;
    expect(res.statusCode).toBe(404);
    expect(mockPage.mouse.click).not.toHaveBeenCalled();
    expect(sessionManager.updateActivity).not.toHaveBeenCalled();
  });

  it('handles pointer move input', async () => {
    const req = createMockHttpRequest({
      method: 'POST',
      url: '/session/test/record/input',
      body: { execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'move', x: 10, y: 20 },
    });
    const res = createMockHttpResponse();

    await handleRecordInput(req, res, 'test', sessionManager as SessionManager, config);

    expect(mockPage.mouse.move).toHaveBeenCalledWith(10, 20);
    expect(res.statusCode).toBe(200);
  });

  it('refuses stale positional input after a queued resize and clears a held button without moving', async () => {
    const resize = createDeferred<void>();
    const inFlightResize = enqueuePageMutation(mockPage, async () => {
      await resize.promise;
      jest.mocked(mockPage.viewportSize).mockReturnValue({ width: 640, height: 480 });
    });
    setPointerButtonDown(mockPage, 'left', true);
    const receipt = createMockHttpResponse();
    const input = handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'up',
      x: 200, y: 200, expected_viewport_width: 800, expected_viewport_height: 600,
    } }), receipt, 'test', sessionManager as SessionManager, config);
    resize.resolve();
    await Promise.all([inFlightResize, input]);
    expect(receipt.statusCode).toBe(409);
    expect(JSON.parse(receipt.getBody())).toMatchObject({ error: 'VIEWPORT_CHANGED' });
    expect(mockPage.mouse.move).not.toHaveBeenCalled();
    expect(mockPage.mouse.up).toHaveBeenCalledWith({ button: 'left' });
    expect(isPointerButtonDown(mockPage, 'left')).toBe(false);
  });

  it('does not apply a wheel event with half a viewport pair', async () => {
    const receipt = createMockHttpResponse();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'wheel',
      delta_y: 40, expected_viewport_width: 800,
    } }), receipt, 'test', sessionManager as SessionManager, config);
    expect(receipt.statusCode).toBe(400);
    expect(mockPage.mouse.wheel).not.toHaveBeenCalled();
  });

  it('rejects queued text after a same-size active tab round trip before its browser effect', async () => {
    const session = sessionManager.getSession('test');
    const source = activePageInputSource(session);
    const unblock = createDeferred<void>();
    const admitted = createDeferred<void>();
    const blocked = enqueuePageMutation(mockPage, () => unblock.promise);
    jest.mocked(sessionManager.updateActivity).mockImplementation(() => admitted.resolve());
    const receipt = createMockHttpResponse();
    const input = handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'keyboard', text: 'retired',
      expected_input_source: source,
    } }), receipt, 'test', sessionManager as SessionManager, config);
    try {
      await admitted.promise;
      selectActivePage(session, createMockPage());
      selectActivePage(session, mockPage);
      expect(activePageInputSource(session)).not.toBe(source);
    } finally {
      unblock.resolve();
      await Promise.all([blocked, input, settlePageInput(mockPage)]);
    }
    expect(receipt.statusCode).toBe(409);
    expect(receipt.getJSON()).toMatchObject({ error: 'INPUT_SOURCE_CHANGED' });
    expect(mockPage.keyboard.type).not.toHaveBeenCalled();
  });

  it('rejects a malformed expected input source before native input', async () => {
    const receipt = createMockHttpResponse();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'keyboard', key: 'Enter',
      expected_input_source: 'not-a-source',
    } }), receipt, 'test', sessionManager as SessionManager, config);
    expect(receipt.statusCode).toBe(400);
    expect(receipt.getJSON()).toMatchObject({ error: 'INVALID_INPUT_SOURCE' });
    expect(mockPage.keyboard.press).not.toHaveBeenCalled();
  });

  it('captures a click target only while recording and returns the same hint on retry', async () => {
    const body = { execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'click', x: 12, y: 34 };
    const run = async (payload: object): Promise<Record<string, unknown>> => {
      const res = createMockHttpResponse();
      await handleRecordInput(createMockHttpRequest({ method: 'POST', body: payload }), res, 'test', sessionManager as SessionManager, config);
      return res.getJSON();
    };
    const recorded = { ...body, recording_hint: true, input_id: 'record-1' };
    jest.mocked(recordingTarget).mockResolvedValueOnce({selector:'#submit', width:800,height:600});
    expect(await run(body)).not.toHaveProperty('selector');
    await run({ ...recorded, lease_id: 'stale' });
    expect(recordingTarget).not.toHaveBeenCalled();
    const first = await run(recorded);
    expect(first).toMatchObject({ selector: '#submit', width: 800, height: 600, applied_sequence: 2 });
    expect(await run(recorded)).toEqual({ ...first, replayed: true });
    expect(await run({ ...recorded, recording_hint: false })).toMatchObject({ replayed: true, applied_sequence: 2 });
    expect(recordingTarget).toHaveBeenCalledTimes(1);
    expect(mockPage.mouse.click).toHaveBeenCalledTimes(2);
  });

  it('returns the original receipt for a retried input ID without applying the click twice', async () => {
    const body = { execution_id: 'owner', lease_id: 'lease', input_id: 'input-retry-1', type: 'pointer', action: 'click', x: 12, y: 34 };
    const first = createMockHttpResponse();
    const retry = createMockHttpResponse();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body }), first, 'test', sessionManager as SessionManager, config);
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body }), retry, 'test', sessionManager as SessionManager, config);

    expect(mockPage.mouse.click).toHaveBeenCalledTimes(1);
    expect(JSON.parse(retry.getBody())).toEqual({ ...JSON.parse(first.getBody()), replayed: true });
    expect(JSON.parse(retry.getBody())).toMatchObject({ input_id: 'input-retry-1', status: 'ok', applied_sequence: 1 });
  });

  it('rejects reusing an input ID for a different event', async () => {
    const first = createMockHttpResponse();
    const conflict = createMockHttpResponse();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: { execution_id: 'owner', lease_id: 'lease', input_id: 'input-conflict-1', type: 'pointer', action: 'click', x: 12, y: 34 } }), first, 'test', sessionManager as SessionManager, config);
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: { execution_id: 'owner', lease_id: 'lease', input_id: 'input-conflict-1', type: 'pointer', action: 'click', x: 99, y: 34 } }), conflict, 'test', sessionManager as SessionManager, config);

    expect(conflict.statusCode).toBe(409);
    expect(mockPage.mouse.click).toHaveBeenCalledTimes(1);
  });

  it('serializes concurrent pointer transitions so up cannot overtake down', async () => {
    const applied: string[] = [];
    let completeDownMove!: () => void;
    let downMoveStarted!: () => void;
    let upApplied!: () => void;
    const downMoveGate = new Promise<void>((resolve) => { completeDownMove = resolve; });
    const started = new Promise<void>((resolve) => { downMoveStarted = resolve; });
    const up = new Promise<void>((resolve) => { upApplied = resolve; });
    let moveCount = 0;
    jest.mocked(mockPage.mouse.move).mockImplementation(async () => {
      moveCount += 1;
      if (moveCount === 1) {
        downMoveStarted();
        await downMoveGate;
      }
    });
    jest.mocked(mockPage.mouse.down).mockImplementation(() => { applied.push('down'); return Promise.resolve(); });
    jest.mocked(mockPage.mouse.up).mockImplementation(() => { applied.push('up'); upApplied(); return Promise.resolve(); });

    const downCall = handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'down', button: 'left',
    } }), createMockHttpResponse(), 'test', sessionManager as SessionManager, config);
    await started;
    const upCall = handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'up', button: 'left',
    } }), createMockHttpResponse(), 'test', sessionManager as SessionManager, config);

    try {
      const upOvertookDown = await Promise.race([
        up.then(() => true),
        new Promise<boolean>((resolve) => setTimeout(() => resolve(false), 25)),
      ]);
      completeDownMove();
      await Promise.all([downCall, upCall]);
      expect(upOvertookDown).toBe(false);
      expect(applied).toEqual(['down', 'up']);
    } finally {
      completeDownMove();
      await Promise.allSettled([downCall, upCall]);
    }
  });

  it('drains and rejects queued input after the session becomes non-operational', async () => {
    const session = sessionManager.getSession('test');
    let releaseMove!: () => void;
    let moveStarted!: () => void;
    const gate = new Promise<void>((resolve) => { releaseMove = resolve; });
    const started = new Promise<void>((resolve) => { moveStarted = resolve; });
    jest.mocked(mockPage.mouse.move).mockImplementationOnce(async () => {
      moveStarted();
      await gate;
    });
    const firstResponse = createMockHttpResponse();
    const secondResponse = createMockHttpResponse();
    const first = handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'move', x: 1, y: 1,
    } }), firstResponse, 'test', sessionManager as SessionManager, config);
    await started;
    const second = handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'wheel', delta_y: 1,
    } }), secondResponse, 'test', sessionManager as SessionManager, config);
    session.phase = 'resetting';
    const settled = settlePageInput(mockPage);
    let settledBeforeRelease = false;
    void settled.then(() => { settledBeforeRelease = true; });
    await new Promise<void>((resolve) => setImmediate(resolve));
    expect(settledBeforeRelease).toBe(false);
    releaseMove();
    await Promise.allSettled([first, second, settled]);
    expect(firstResponse.statusCode).toBe(404);
    expect(secondResponse.statusCode).toBe(404);
    expect(mockPage.mouse.wheel).not.toHaveBeenCalled();
  });

  it('coalesces queued pointer motion and acknowledges its final applied sequence', async () => {
    let releaseMove!: () => void;
    let moveStarted!: () => void;
    let allAdmitted!: () => void;
    let admissionCount = 0;
    const gate = new Promise<void>((resolve) => { releaseMove = resolve; });
    const started = new Promise<void>((resolve) => { moveStarted = resolve; });
    const admissions = new Promise<void>((resolve) => { allAdmitted = resolve; });
    jest.mocked(sessionManager.updateActivity).mockImplementation(() => {
      admissionCount += 1;
      if (admissionCount === 4) allAdmitted();
    });
    jest.mocked(mockPage.mouse.move).mockImplementationOnce(async () => {
      moveStarted();
      await gate;
    });
    const send = (body: Record<string, unknown>): { response: ReturnType<typeof createMockHttpResponse>; pending: Promise<void> } => {
      const response = createMockHttpResponse();
      const pending = handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
        execution_id: 'owner', lease_id: 'lease', ...body,
      } }), response, 'test', sessionManager as SessionManager, config);
      return { response, pending };
    };
    const down = send({ type: 'pointer', action: 'down', x: 1, y: 1 });
    await started;
    const moves = [10, 20, 30].map((x) => send({ type: 'pointer', action: 'move', x, y: x }));

    try {
      await admissions;
      expect(mockPage.mouse.move).toHaveBeenCalledTimes(1);
      releaseMove();
      await Promise.all([down.pending, ...moves.map((move) => move.pending)]);
      expect(mockPage.mouse.move).toHaveBeenCalledTimes(2);
      expect(mockPage.mouse.move).toHaveBeenLastCalledWith(30, 30);
      for (const move of moves) {
        expect(move.response.statusCode).toBe(200);
        expect(move.response.getJSON()).toMatchObject({ status: 'ok', applied_sequence: 4, coalesced_count: 2 });
      }
    } finally {
      releaseMove();
      await Promise.allSettled([down.pending, ...moves.map((move) => move.pending)]);
    }
  });

  it('rejects discrete input once the bounded page queue is full', async () => {
    let releaseMove!: () => void;
    let moveStarted!: () => void;
    let allAdmitted!: () => void;
    let admissionCount = 0;
    const gate = new Promise<void>((resolve) => { releaseMove = resolve; });
    const started = new Promise<void>((resolve) => { moveStarted = resolve; });
    const admissions = new Promise<void>((resolve) => { allAdmitted = resolve; });
    jest.mocked(sessionManager.updateActivity).mockImplementation(() => {
      admissionCount += 1;
      if (admissionCount === 66) allAdmitted();
    });
    jest.mocked(mockPage.mouse.move).mockImplementationOnce(async () => {
      moveStarted();
      await gate;
    });
    const send = (body: Record<string, unknown>): { response: ReturnType<typeof createMockHttpResponse>; pending: Promise<void> } => {
      const response = createMockHttpResponse();
      const pending = handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
        execution_id: 'owner', lease_id: 'lease', ...body,
      } }), response, 'test', sessionManager as SessionManager, config);
      return { response, pending };
    };
    const down = send({ type: 'pointer', action: 'down', x: 1, y: 1 });
    await started;
    const queued = Array.from({ length: 65 }, () => send({ type: 'wheel', delta_y: 1 }));

    try {
      await admissions;
      await new Promise<void>((resolve) => setImmediate(resolve));
      expect(queued.filter((item) => item.response.statusCode === 429)).toHaveLength(1);
      releaseMove();
      await Promise.all([down.pending, ...queued.map((item) => item.pending)]);
      expect(queued.filter((item) => item.response.statusCode === 200)).toHaveLength(64);
      expect(mockPage.mouse.wheel).toHaveBeenCalledTimes(64);
    } finally {
      releaseMove();
      await Promise.allSettled([down.pending, ...queued.map((item) => item.pending)]);
    }
  });

  it('holds pointer modifiers through down and releases them after up', async () => {
    const downResponse = createMockHttpResponse();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'down', button: 'left', modifiers: ['Shift'],
    } }), downResponse, 'test', sessionManager as SessionManager, config);

    expect(mockPage.keyboard.down).toHaveBeenCalledWith('Shift');
    expect(mockPage.mouse.down).toHaveBeenCalledWith({ button: 'left' });
    expect(mockPage.keyboard.up).not.toHaveBeenCalled();

    const moveResponse = createMockHttpResponse();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'move', x: 20, y: 30, modifiers: ['Shift'],
    } }), moveResponse, 'test', sessionManager as SessionManager, config);
    expect(mockPage.keyboard.up).not.toHaveBeenCalled();

    const releaseOrder: string[] = [];
    jest.mocked(mockPage.mouse.up).mockImplementation(() => { releaseOrder.push('pointer-up'); return Promise.resolve(); });
    jest.mocked(mockPage.keyboard.up).mockImplementation(() => { releaseOrder.push('modifier-up'); return Promise.resolve(); });
    const upResponse = createMockHttpResponse();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'up', button: 'left', modifiers: ['Shift'],
    } }), upResponse, 'test', sessionManager as SessionManager, config);

    expect(mockPage.mouse.up).toHaveBeenCalledWith({ button: 'left' });
    expect(mockPage.keyboard.up).toHaveBeenCalledWith('Shift');
    expect(releaseOrder).toEqual(['pointer-up', 'modifier-up']);
    expect(upResponse.statusCode).toBe(200);
  });

  it('releases only buttons held by the previous control receipt without moving the pointer', async () => {
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'down', button: 'right', modifiers: ['Shift'],
    } }), createMockHttpResponse(), 'test', sessionManager as SessionManager, config);
    jest.mocked(mockPage.mouse.move).mockClear();
    jest.mocked(mockPage.mouse.up).mockClear();

    const releaseResponse = createMockHttpResponse();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'release', button: 'right', modifiers: [],
    } }), releaseResponse, 'test', sessionManager as SessionManager, config);

    expect(mockPage.mouse.move).not.toHaveBeenCalled();
    expect(mockPage.mouse.up).toHaveBeenCalledTimes(1);
    expect(mockPage.mouse.up).toHaveBeenCalledWith({ button: 'right' });
    expect(mockPage.keyboard.up).toHaveBeenCalledWith('Shift');
    expect(releaseResponse.statusCode).toBe(200);

    jest.mocked(mockPage.mouse.up).mockClear();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'release', button: 'left', modifiers: [],
    } }), createMockHttpResponse(), 'test', sessionManager as SessionManager, config);
    expect(mockPage.mouse.up).not.toHaveBeenCalled();
  });

  it('releases pointer modifiers when pointer-up fails after a completed down', async () => {
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'down', button: 'left', modifiers: ['Shift'],
    } }), createMockHttpResponse(), 'test', sessionManager as SessionManager, config);
    jest.mocked(mockPage.mouse.up).mockRejectedValueOnce(new Error('synthetic pointer-up failure'));

    const res = createMockHttpResponse();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'up', button: 'left', modifiers: ['Shift'],
    } }), res, 'test', sessionManager as SessionManager, config);

    expect(mockPage.mouse.up).toHaveBeenCalledWith({ button: 'left' });
    expect(mockPage.keyboard.up).toHaveBeenCalledWith('Shift');
    expect(res.statusCode).not.toBe(200);
  });

  it('clears retained-page pointer ownership before reset gives the page to a new lease', async () => {
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'down', button: 'left', modifiers: ['Shift'],
    } }), createMockHttpResponse(), 'test', sessionManager as SessionManager, config);

    await resetPageInputState(mockPage);

    expect(mockPage.keyboard.up).toHaveBeenCalledWith('Shift');
  });

  it('releases pointer modifiers after a failed down action', async () => {
    jest.mocked(mockPage.mouse.down).mockRejectedValueOnce(new Error('synthetic pointer failure'));
    const res = createMockHttpResponse();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'down', button: 'left', modifiers: ['Control'],
    } }), res, 'test', sessionManager as SessionManager, config);

    expect(mockPage.keyboard.down).toHaveBeenCalledWith('Control');
    expect(mockPage.keyboard.up).toHaveBeenCalledWith('Control');
    expect(mockPage.mouse.up).toHaveBeenCalledWith({ button: 'left' });
    expect(res.statusCode).not.toBe(200);
  });

  it.each(['down', 'up'] as const)('releases a click ordinal once after uncertain %s', async (phase) => {
    jest.mocked(mockPage.mouse[phase]).mockRejectedValueOnce(new Error('synthetic transport failure'));
    const res = createMockHttpResponse();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'click', button: 'left', x: 20, y: 30,
      click_count: 2, modifiers: ['Shift'],
    } }), res, 'test', sessionManager as SessionManager, config);
    expect(res.statusCode).not.toBe(200);
    expect(mockPage.mouse.down).toHaveBeenCalledTimes(1);
    expect(mockPage.mouse.down).toHaveBeenCalledWith({ button: 'left', clickCount: 2 });
    expect(mockPage.mouse.up).toHaveBeenCalledTimes(1);
    expect(mockPage.mouse.click).not.toHaveBeenCalled();
    expect(mockPage.keyboard.up).toHaveBeenCalledWith('Shift');
    expect(isPointerButtonDown(mockPage, 'left')).toBe(false);
  });

  it('presses modifiers only for a modified pointer click', async () => {
    const res = createMockHttpResponse();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'click', button: 'right', x: 20, y: 30, modifiers: ['Alt', 'Meta'],
    } }), res, 'test', sessionManager as SessionManager, config);

    expect(mockPage.keyboard.down).toHaveBeenNthCalledWith(1, 'Alt');
    expect(mockPage.keyboard.down).toHaveBeenNthCalledWith(2, 'Meta');
    expect(mockPage.mouse.click).toHaveBeenCalledWith(20, 30, { button: 'right' });
    expect(mockPage.keyboard.up).toHaveBeenNthCalledWith(1, 'Meta');
    expect(mockPage.keyboard.up).toHaveBeenNthCalledWith(2, 'Alt');
    expect(res.statusCode).toBe(200);
  });

  it('attempts to release every modifier when one release fails', async () => {
    jest.mocked(mockPage.keyboard.up).mockRejectedValueOnce(new Error('synthetic modifier release failure'));
    const res = createMockHttpResponse();
    await handleRecordInput(createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'click', modifiers: ['Shift', 'Alt'],
    } }), res, 'test', sessionManager as SessionManager, config);

    expect(mockPage.keyboard.up).toHaveBeenCalledTimes(2);
    expect(mockPage.keyboard.up).toHaveBeenNthCalledWith(1, 'Alt');
    expect(mockPage.keyboard.up).toHaveBeenNthCalledWith(2, 'Shift');
    expect(res.statusCode).not.toBe(200);
  });

  it('returns 400 for invalid pointer action', async () => {
    const req = createMockHttpRequest({
      method: 'POST',
      url: '/session/test/record/input',
      body: { execution_id: 'owner', lease_id: 'lease', type: 'pointer', action: 'tap', x: 1, y: 2 },
    });
    const res = createMockHttpResponse();

    await handleRecordInput(req, res, 'test', sessionManager as SessionManager, config);

    expect(res.statusCode).toBe(400);
    expect(res.getJSON().error).toBe('INVALID_ACTION');
  });

  it('handles keyboard text input', async () => {
    const req = createMockHttpRequest({
      method: 'POST',
      url: '/session/test/record/input',
      body: { execution_id: 'owner', lease_id: 'lease', type: 'keyboard', text: 'hello' },
    });
    const res = createMockHttpResponse();

    await handleRecordInput(req, res, 'test', sessionManager as SessionManager, config);

    expect(mockPage.keyboard.type).toHaveBeenCalledWith('hello');
    expect(res.statusCode).toBe(200);
  });

  it('handles keyboard key input with modifiers', async () => {
    const req = createMockHttpRequest({
      method: 'POST',
      url: '/session/test/record/input',
      body: { execution_id: 'owner', lease_id: 'lease', type: 'keyboard', key: 'Enter', modifiers: ['Shift', 'Alt'] },
    });
    const res = createMockHttpResponse();

    await handleRecordInput(req, res, 'test', sessionManager as SessionManager, config);

    expect(mockPage.keyboard.press).toHaveBeenCalledWith('Shift+Alt+Enter');
    expect(res.statusCode).toBe(200);
  });

  it('returns 400 when keyboard input lacks key and text', async () => {
    const req = createMockHttpRequest({
      method: 'POST',
      url: '/session/test/record/input',
      body: { execution_id: 'owner', lease_id: 'lease', type: 'keyboard' },
    });
    const res = createMockHttpResponse();

    await handleRecordInput(req, res, 'test', sessionManager as SessionManager, config);

    expect(res.statusCode).toBe(400);
    expect(res.getJSON().error).toBe('MISSING_KEYBOARD_DATA');
  });

  it('handles wheel input', async () => {
    const req = createMockHttpRequest({
      method: 'POST',
      url: '/session/test/record/input',
      body: { execution_id: 'owner', lease_id: 'lease', type: 'wheel', delta_x: 5, delta_y: -3 },
    });
    const res = createMockHttpResponse();

    await handleRecordInput(req, res, 'test', sessionManager as SessionManager, config);

    expect(mockPage.mouse.wheel).toHaveBeenCalledWith(5, -3);
    expect(res.statusCode).toBe(200);
  });

  it('moves to the frame-relative wheel point before scrolling', async () => {
    const req = createMockHttpRequest({
      method: 'POST',
      url: '/session/test/record/input',
      body: { execution_id: 'owner', lease_id: 'lease', type: 'wheel', x: 120, y: 80, delta_y: 40 },
    });
    const res = createMockHttpResponse();
    await handleRecordInput(req, res, 'test', sessionManager as SessionManager, config);
    expect(mockPage.mouse.move).toHaveBeenCalledWith(120, 80);
    expect(mockPage.mouse.wheel).toHaveBeenCalledWith(0, 40);
    expect(jest.mocked(mockPage.mouse.move).mock.invocationCallOrder[0])
      .toBeLessThan(jest.mocked(mockPage.mouse.wheel).mock.invocationCallOrder[0]);
    expect(res.statusCode).toBe(200);
  });

  it('updates viewport and responds with current size', async () => {
    const req = createMockHttpRequest({
      method: 'POST',
      url: '/session/test/record/viewport',
      body: { execution_id: 'owner', lease_id: 'lease', expected_page_id: 'selected-page', width: 800.4, height: 600.6 },
    });
    const res = createMockHttpResponse();

    await handleRecordViewport(req, res, 'test', sessionManager as SessionManager, config);

    expect(mockPage.setViewportSize).toHaveBeenCalledWith({ width: 800, height: 601 });
    expect(res.statusCode).toBe(200);
    expect(res.getJSON()).toEqual({ session_id: 'test', driver_page_id: 'selected-page', width: 800, height: 600 });
  });

  it('makes released-page reset wait for an admitted viewport mutation [REQ:BAS-RH-J17]', async () => {
    let allowResize!: () => void;
    const resizeAllowed = new Promise<void>((resolve) => { allowResize = resolve; });
    let resizeStarted!: () => void;
    const started = new Promise<void>((resolve) => { resizeStarted = resolve; });
    jest.mocked(mockPage.setViewportSize).mockImplementationOnce(async () => {
      resizeStarted();
      await resizeAllowed;
    });

    const pendingResize = handleRecordViewport(createMockHttpRequest({
      method: 'POST',
      body: { execution_id: 'owner', lease_id: 'lease', expected_page_id: 'selected-page', width: 900, height: 700 },
    }), createMockHttpResponse(), 'test', sessionManager as SessionManager, config);
    await started;

    let resetFinished = false;
    const pendingReset = resetPageInputState(mockPage).then(() => { resetFinished = true; });
    await new Promise<void>((resolve) => setImmediate(resolve));
    expect(resetFinished).toBe(false);

    allowResize();
    await pendingResize;
    await pendingReset;
  });

  it('rejects invalid viewport sizes', async () => {
    const req = createMockHttpRequest({
      method: 'POST',
      url: '/session/test/record/viewport',
      body: { execution_id: 'owner', lease_id: 'lease', expected_page_id: 'selected-page', width: 0, height: -10 },
    });
    const res = createMockHttpResponse();

    await handleRecordViewport(req, res, 'test', sessionManager as SessionManager, config);

    expect(res.statusCode).toBe(400);
    expect(res.getJSON().error).toBe('INVALID_VIEWPORT');
  });
  describe('viewport admission [REQ:BAS-RH-J03]', () => {
    it.each(['missing lease', 'stale lease', 'closing', 'stale page', 'body handoff'])('rejects %s before changing the page', async kind => {
      const session = sessionManager.getSession('test');
      if (kind === 'closing') session.phase = 'closing';
      const body = {execution_id: kind === 'missing lease' ? undefined : 'owner', lease_id: kind === 'stale lease' ? 'old' : 'lease', expected_page_id: kind === 'stale page' ? 'old-page' : 'selected-page', width: 900, height: 700};
      const res = createMockHttpResponse();
      const pending = handleRecordViewport(createMockHttpRequest({method: 'POST', body}), res, 'test', sessionManager as SessionManager, config);
      if (kind === 'body handoff') session.leaseId = 'replacement';
      await pending;
      expect(res.statusCode).toBe(kind === 'missing lease' ? 400 : kind === 'stale page' ? 409 : 404);
      expect(mockPage.setViewportSize).not.toHaveBeenCalled();
      expect(updateFrameStreamViewport).not.toHaveBeenCalled();
    });
    it.each(['page', 'lease'])('does not acknowledge or refresh capture after a %s handoff', async kind => {
      const session = sessionManager.getSession('test');
      jest.mocked(mockPage.setViewportSize).mockImplementationOnce(() => {
        if (kind === 'page') session.page = createMockPage();else session.leaseId = 'replacement';
        return Promise.resolve();
      });
      const res = createMockHttpResponse();
      await handleRecordViewport(createMockHttpRequest({method: 'POST', body: {execution_id: 'owner', lease_id: 'lease', expected_page_id: 'selected-page', width: 900, height: 700}}), res, 'test', sessionManager as SessionManager, config);
      expect(res.statusCode).toBe(404);
      expect(updateFrameStreamViewport).not.toHaveBeenCalled();
    });
  });

});
