import type { IncomingMessage, ServerResponse } from 'node:http';
import type { Config } from '../config';
import { parseJsonBody, sendError, sendJson } from '../middleware';
import { InvalidInstructionError, SessionNotFoundError } from '../utils';
import type { SessionManager } from '../session';
import { isOperational } from '../session/state-machine';
import { isProtectedSession } from '../session/protected-purpose';
import { requireSessionLease } from './session-lease';
import { isLoopbackRequest } from './session-close';
import { handleSessionStart } from './session-start';
import {
  executeProtectedFillOrClear,
  executeProtectedConfirm,
  executeProtectedSubmit,
  ProtectedFillError,
  ProtectedConfirmError,
  ProtectedSubmitError,
  type ProtectedField,
  type ProtectedFillResult,
  type ProtectedConfirmResult,
  type ProtectedSubmitResult,
} from '../credential-use';
import { enqueuePageMutation } from '../session/live-input';
import { readBrowserDocumentBinding } from './record-mode/recording-navigation';
import type { BrowserDocumentBinding } from './record-mode/recording-navigation';

type ProtectedFieldsRequest = {
  fields: ProtectedField[];
  expected_origin: string;
  expected_document_id: string;
};

type ProtectedSubmitRequestBody = {
  expected_origin: string;
  expected_document_id: string;
  submit_selector: string;
};

type ProtectedConfirmRequestBody = {
  expected_origin: string;
  success_selector: string;
};

function protectedOwner(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager
) {
  if (!isLoopbackRequest(req)) {
    sendJson(res, 404, { error: 'session not found' });
    return null;
  }
  const owner = requireSessionLease(req, res, sessionId, sessionManager);
  if (!owner) return null;
  if (
    !owner.session.protectedExpiresAt ||
    Date.now() >= owner.session.protectedExpiresAt ||
    !isProtectedSession(owner.session) ||
    owner.session.spec.browser_backend !== 'managed'
  ) {
    sendJson(res, 404, { error: 'session not found' });
    return null;
  }
  if (!isOperational(owner.session.phase)) {
    sendJson(res, 409, {
      error: { code: 'SESSION_BUSY', message: 'protected session is not ready' },
    });
    return null;
  }
  return owner;
}

function requireFields(body: Record<string, unknown>): ProtectedFieldsRequest {
  if (
    !Array.isArray(body.fields) ||
    typeof body.expected_origin !== 'string' ||
    typeof body.expected_document_id !== 'string'
  ) {
    throw new InvalidInstructionError('protected fields and document authorization are required');
  }
  return {
    fields: body.fields as ProtectedField[],
    expected_origin: body.expected_origin,
    expected_document_id: body.expected_document_id,
  };
}

function requireSubmit(body: Record<string, unknown>): ProtectedSubmitRequestBody {
  if (
    typeof body.expected_origin !== 'string' ||
    typeof body.expected_document_id !== 'string' ||
    typeof body.submit_selector !== 'string'
  ) {
    throw new InvalidInstructionError('protected submit authorization is required');
  }
  return {
    expected_origin: body.expected_origin,
    expected_document_id: body.expected_document_id,
    submit_selector: body.submit_selector,
  };
}

function requireConfirm(body: Record<string, unknown>): ProtectedConfirmRequestBody {
  if (typeof body.expected_origin !== 'string' || typeof body.success_selector !== 'string') {
    throw new InvalidInstructionError('protected confirmation authorization is required');
  }
  return { expected_origin: body.expected_origin, success_selector: body.success_selector };
}

export async function handleProtectedSessionStart(
  req: IncomingMessage,
  res: ServerResponse,
  sessionManager: SessionManager,
  config: Config
): Promise<void> {
  if (!isLoopbackRequest(req)) {
    sendJson(res, 404, { error: 'session not found' });
    return;
  }
  await handleSessionStart(req, res, sessionManager, config, undefined, 'protected-credential-use');
}

/** Initial trusted navigation. It is the only protected route that accepts a URL. */
export async function handleProtectedNavigate(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager,
  config: Config
): Promise<void> {
  const owner = protectedOwner(req, res, sessionId, sessionManager);
  if (!owner) return;
  try {
    const body = await parseJsonBody(req, config, { sensitive: true });
    const url = typeof body.url === 'string' ? body.url.trim() : '';
    if (!url) throw new InvalidInstructionError('protected navigation url is required');
    const target = new URL(url);
    if (
      (target.protocol !== 'http:' && target.protocol !== 'https:') ||
      target.username ||
      target.password
    ) {
      throw new InvalidInstructionError('protected navigation url is not allowed');
    }
    let binding: BrowserDocumentBinding | undefined;
    await enqueuePageMutation(owner.session.page, async () => {
      if (owner.session.protectedDocumentBinding)
        throw new InvalidInstructionError('protected navigation is already complete');
      await owner.session.page.goto(target.toString(), {
        waitUntil: 'load',
        timeout: config.execution.navigationTimeoutMs,
      });
      binding = await readBrowserDocumentBinding(owner.session.page);
      if (!binding || binding.origin !== target.origin) throw new SessionNotFoundError(sessionId);
      owner.session.protectedDocumentBinding = binding;
    });
    if (!binding) throw new SessionNotFoundError(sessionId);
    sendJson(res, 200, {
      session_id: sessionId,
      origin: binding.origin,
      document_id: binding.document_id,
    });
  } catch (error) {
    sendError(res, error as Error, `/protected/session/${sessionId}/navigate`);
  }
}

export async function handleProtectedObservation(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager
): Promise<void> {
  const owner = protectedOwner(req, res, sessionId, sessionManager);
  if (!owner) return;
  let binding: BrowserDocumentBinding | undefined;
  await enqueuePageMutation(owner.session.page, async () => {
    binding = await readBrowserDocumentBinding(owner.session.page);
  });
  if (
    !binding ||
    !owner.session.protectedDocumentBinding ||
    binding.document_id !== owner.session.protectedDocumentBinding.document_id
  ) {
    sendJson(res, 409, {
      error: { code: 'STALE_DOCUMENT', message: 'protected document binding is stale' },
    });
    return;
  }
  sendJson(res, 200, {
    session_id: sessionId,
    origin: binding.origin,
    document_id: binding.document_id,
  });
}

async function handleProtectedFields(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager,
  config: Config,
  mode: 'fill' | 'clear'
): Promise<void> {
  const owner = protectedOwner(req, res, sessionId, sessionManager);
  if (!owner) return;
  const binding: BrowserDocumentBinding | undefined = owner.session.protectedDocumentBinding;
  if (!binding) {
    sendJson(res, 409, {
      error: { code: 'STALE_DOCUMENT', message: 'protected document is not observed' },
    });
    return;
  }
  try {
    const body = await parseJsonBody(req, config, { sensitive: true });
    const request = requireFields(body);
    if (
      request.expected_origin !== binding.origin ||
      request.expected_document_id !== binding.document_id
    ) {
      sendJson(res, 409, {
        error: { code: 'STALE_DOCUMENT', message: 'protected document authorization is stale' },
      });
      return;
    }
    let result: ProtectedFillResult | undefined;
    await enqueuePageMutation(owner.session.page, async () => {
      const current = owner.session.protectedDocumentBinding;
      if (
        !current ||
        current.origin !== request.expected_origin ||
        current.document_id !== request.expected_document_id
      ) {
        throw new SessionNotFoundError(sessionId);
      }
      result = await executeProtectedFillOrClear(owner.session.page, {
        mode,
        fields: request.fields,
        expected: current,
      });
    });
    if (!result) throw new SessionNotFoundError(sessionId);
    sendJson(res, 200, result);
  } catch (error) {
    if (error instanceof ProtectedFillError) {
      sendJson(res, 409, {
        error: { code: error.code, message: 'protected browser operation was refused' },
      });
      return;
    }
    sendError(res, error as Error, `/protected/session/${sessionId}/${mode}`);
  }
}

export function handleProtectedFill(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager,
  config: Config
): Promise<void> {
  return handleProtectedFields(req, res, sessionId, sessionManager, config, 'fill');
}

export function handleProtectedClear(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager,
  config: Config
): Promise<void> {
  return handleProtectedFields(req, res, sessionId, sessionManager, config, 'clear');
}

export async function handleProtectedSubmit(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager,
  config: Config
): Promise<void> {
  const owner = protectedOwner(req, res, sessionId, sessionManager);
  if (!owner) return;
  const existing = owner.session.protectedSubmission;
  if (existing?.in_flight || existing?.consumed) {
    sendJson(res, 409, {
      status: 'consumed',
      operation_class: 'protected_submit',
      message: 'protected submit has already been consumed',
    });
    return;
  }
  const binding = owner.session.protectedDocumentBinding;
  if (!binding) {
    sendJson(res, 409, { status: 'refused', operation_class: 'protected_submit' });
    return;
  }
  try {
    const body = await parseJsonBody(req, config, { sensitive: true });
    const request = requireSubmit(body);
    if (
      request.expected_origin !== binding.origin ||
      request.expected_document_id !== binding.document_id
    ) {
      sendJson(res, 409, { status: 'refused', operation_class: 'protected_submit' });
      return;
    }
    let result: ProtectedSubmitResult | undefined;
    let submitError: ProtectedSubmitError | undefined;
    await enqueuePageMutation(owner.session.page, async () => {
      const current = owner.session.protectedDocumentBinding;
      if (
        !current ||
        current.origin !== request.expected_origin ||
        current.document_id !== request.expected_document_id
      ) {
        throw new ProtectedSubmitError('STALE_DOCUMENT');
      }
      const state = owner.session.protectedSubmission;
      if (state?.in_flight || state?.consumed) {
        throw new ProtectedSubmitError('EXECUTION_FAILED');
      }
      const preSubmitDocumentId = current.document_id;
      owner.session.protectedSubmission = {
        in_flight: true,
        consumed: true,
        pre_submit_document_id: preSubmitDocumentId,
        pre_submit_origin: current.origin,
      };
      try {
        result = await executeProtectedSubmit(owner.session.page, {
          submit_selector: request.submit_selector,
          expected: current,
        });
        owner.session.protectedSubmission = {
          in_flight: false,
          consumed: true,
          outcome: 'submitted',
          pre_submit_document_id: preSubmitDocumentId,
          pre_submit_origin: current.origin,
        };
      } catch (error) {
        if (error instanceof ProtectedSubmitError) submitError = error;
        else submitError = new ProtectedSubmitError('EXECUTION_FAILED', true);
        owner.session.protectedSubmission = {
          in_flight: false,
          consumed: true,
          outcome: submitError.uncertain ? 'uncertain' : 'refused',
          pre_submit_document_id: preSubmitDocumentId,
          pre_submit_origin: current.origin,
        };
      }
    });
    if (submitError) {
      sendJson(res, submitError.uncertain ? 202 : 409, {
        status: submitError.uncertain ? 'uncertain' : 'refused',
        operation_class: 'protected_submit',
      });
      return;
    }
    if (!result) {
      sendJson(res, 409, { status: 'refused', operation_class: 'protected_submit' });
      return;
    }
    sendJson(res, 200, result);
  } catch (error) {
    if (error instanceof ProtectedSubmitError) {
      sendJson(res, error.uncertain ? 202 : 409, {
        status: error.uncertain ? 'uncertain' : 'refused',
        operation_class: 'protected_submit',
      });
      return;
    }
    sendError(res, error as Error, `/protected/session/${sessionId}/submit`);
  }
}

export async function handleProtectedConfirm(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager,
  config: Config
): Promise<void> {
  const owner = protectedOwner(req, res, sessionId, sessionManager);
  if (!owner) return;
  const submission = owner.session.protectedSubmission;
  if (submission?.in_flight) {
    sendJson(res, 202, { status: 'uncertain', operation_class: 'protected_confirm' });
    return;
  }
  if (
    !submission?.consumed ||
    (submission.outcome !== 'submitted' && submission.outcome !== 'uncertain') ||
    !submission.pre_submit_document_id ||
    !submission.pre_submit_origin
  ) {
    sendJson(res, 409, { status: 'refused', operation_class: 'protected_confirm' });
    return;
  }
  const binding = owner.session.protectedDocumentBinding;
  if (!binding) {
    sendJson(res, 409, { status: 'refused', operation_class: 'protected_confirm' });
    return;
  }
  try {
    const body = await parseJsonBody(req, config, { sensitive: true });
    const request = requireConfirm(body);
    if (
      request.expected_origin !== submission.pre_submit_origin ||
      request.expected_origin !== binding.origin
    ) {
      sendJson(res, 409, { status: 'refused', operation_class: 'protected_confirm' });
      return;
    }
    let result: ProtectedConfirmResult | undefined;
    await enqueuePageMutation(owner.session.page, async () => {
      const current = owner.session.protectedDocumentBinding;
      if (!current || current.origin !== request.expected_origin) {
        throw new ProtectedConfirmError('ORIGIN_MISMATCH');
      }
      const before = await readBrowserDocumentBinding(owner.session.page);
      result = await executeProtectedConfirm(owner.session.page, {
        ...request,
        pre_submit_document_id: submission.pre_submit_document_id!,
      });
      if (result.matched && before && before.origin === request.expected_origin) {
        owner.session.protectedConfirmedDocument = before;
      }
    });
    if (!result) {
      sendJson(res, 202, { status: 'uncertain', operation_class: 'protected_confirm' });
      return;
    }
    sendJson(res, 200, result);
  } catch (error) {
    if (error instanceof ProtectedConfirmError) {
      sendJson(res, error.uncertain ? 202 : 409, {
        status: error.uncertain ? 'uncertain' : 'refused',
        operation_class: 'protected_confirm',
      });
      return;
    }
    sendError(res, error as Error, `/protected/session/${sessionId}/confirm`);
  }
}

// This read has a fixed method, owner-approved same-origin path and result shape. Neither
// callers nor redirects can choose a destination or retrieve individual rows.
export async function handleProtectedCountRecords(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager,
  config: Config
): Promise<void> {
  const owner = protectedOwner(req, res, sessionId, sessionManager);
  if (!owner) return;
  const session = owner.session;
  try {
    const { path } = await parseJsonBody(req, config, { sensitive: true });
    if (typeof path !== 'string' || path.length > 160 || !/^(\/[a-z0-9_-]+)+$/.test(path))
      throw new Error('invalid path');
    let count: number | undefined;
    await enqueuePageMutation(session.page, async () => {
      const confirmed = session.protectedConfirmedDocument;
      const current = await readBrowserDocumentBinding(session.page);
      if (
        !confirmed ||
        !current ||
        current.origin !== confirmed.origin ||
        current.document_id !== confirmed.document_id ||
        current.frame_id !== confirmed.frame_id
      ) {
        throw new Error('stale session');
      }
      const response = await session.context.request.get(current.origin + path, {
        maxRedirects: 0,
        timeout: 5000,
        headers: { Accept: 'application/json' },
      });
      try {
        if (
          response.status() !== 200 ||
          !/^application\/json(?:;|$)/i.test(response.headers()['content-type'] ?? '')
        )
          throw new Error('unavailable');
        const data: unknown = await response.json();
        if (!Array.isArray(data) || data.length > 10000) throw new Error('unexpected data');
        const after = await readBrowserDocumentBinding(session.page);
        if (
          !after ||
          after.origin !== current.origin ||
          after.document_id !== current.document_id ||
          after.frame_id !== current.frame_id ||
          Date.now() >= (session.protectedExpiresAt ?? 0)
        )
          throw new Error('stale session');
        count = data.length;
      } finally {
        await response.dispose();
      }
    });
    if (count === undefined) throw new Error('unavailable');
    sendJson(res, 200, { operation_class: 'protected_record_count', record_count: count });
  } catch {
    sendJson(res, 409, { operation_class: 'protected_record_count', status: 'unavailable' });
  }
}
