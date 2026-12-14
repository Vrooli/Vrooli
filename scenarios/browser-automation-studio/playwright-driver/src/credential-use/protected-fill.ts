/**
 * Driver-owned protected form primitive.
 *
 * This is deliberately not a route and deliberately does not accept script
 * text. A trusted credential executor can use this seam later; this package
 * currently supplies only synthetic fixture values.
 */

import type { Page } from 'rebrowser-playwright';
import { createCDPSession, detachCDPSession } from '../session/cdp-session';
import {
  readBrowserDocumentBinding,
  type BrowserDocumentBinding,
} from '../routes/record-mode/recording-navigation';
import type { PlaywrightProvider } from '../playwright/types';
import { playwrightProvider } from '../playwright/provider';
import { randomUUID } from 'node:crypto';

const MAX_FIELDS = 4;
const MAX_NAME_LENGTH = 32;
const MAX_SELECTOR_LENGTH = 200;
const MAX_VALUE_LENGTH = 4096;
const PROTECTED_WORLD = 'bas-protected-credential-use';
const CONTEXT_MARKER_FUNCTION = `function (marker) {
  globalThis[marker.name] = marker.value;
  return { origin: window.location.origin, marker: globalThis[marker.name] === marker.value };
}`;

export type ProtectedField = {
  name: string;
  selector: string;
  value?: string;
};

export type ProtectedFillRequest = {
  mode: 'fill' | 'clear';
  fields: ProtectedField[];
  expected: Pick<BrowserDocumentBinding, 'document_id' | 'origin'>;
};

export type ProtectedFillResult = {
  status: 'ok';
  operation_class: 'protected_fill' | 'protected_clear';
  affected_count: number;
  fields: string[];
  origin: string;
  document_id: string;
};

export class ProtectedFillError extends Error {
  readonly code:
    | 'UNSUPPORTED_DRIVER'
    | 'INVALID_REQUEST'
    | 'STALE_DOCUMENT'
    | 'ORIGIN_MISMATCH'
    | 'OPAQUE_ORIGIN'
    | 'FRAME_NOT_TOP_LEVEL'
    | 'BROWSER_UNSUPPORTED'
    | 'EXECUTION_FAILED';

  constructor(code: ProtectedFillError['code']) {
    super('protected browser operation was refused');
    this.name = 'ProtectedFillError';
    this.code = code;
  }
}

export type ProtectedSubmitRequest = {
  submit_selector: string;
  expected: Pick<BrowserDocumentBinding, 'document_id' | 'origin'>;
};

export type ProtectedSubmitResult = {
  status: 'submitted';
  operation_class: 'protected_submit';
  origin: string;
  document_id: string;
};

export class ProtectedSubmitError extends Error {
  readonly code:
    | 'INVALID_REQUEST'
    | 'STALE_DOCUMENT'
    | 'ORIGIN_MISMATCH'
    | 'OPAQUE_ORIGIN'
    | 'FRAME_NOT_TOP_LEVEL'
    | 'UNSUPPORTED_DRIVER'
    | 'BROWSER_UNSUPPORTED'
    | 'EXECUTION_FAILED';
  readonly uncertain: boolean;

  constructor(code: ProtectedSubmitError['code'], uncertain = false) {
    super('protected submit was refused');
    this.name = 'ProtectedSubmitError';
    this.code = code;
    this.uncertain = uncertain;
  }
}

export type ProtectedConfirmRequest = {
  expected_origin: string;
  success_selector: string;
  pre_submit_document_id: string;
};

export type ProtectedConfirmResult = {
  status: 'observed';
  operation_class: 'protected_confirm';
  matched: boolean;
};

export class ProtectedConfirmError extends Error {
  readonly code:
    | 'INVALID_REQUEST'
    | 'STALE_DOCUMENT'
    | 'ORIGIN_MISMATCH'
    | 'OPAQUE_ORIGIN'
    | 'FRAME_NOT_TOP_LEVEL'
    | 'BROWSER_UNSUPPORTED'
    | 'UNSUPPORTED_DRIVER'
    | 'EXECUTION_FAILED';
  readonly uncertain: boolean;

  constructor(code: ProtectedConfirmError['code'], uncertain = false) {
    super('protected confirmation was refused');
    this.name = 'ProtectedConfirmError';
    this.code = code;
    this.uncertain = uncertain;
  }
}

type BrowserResult = { ok?: boolean; code?: string; affected?: number; fields?: string[] };

// Fixed implementation code. Callers supply bounded data as CDP arguments,
// never executable JavaScript.
const PROTECTED_FORM_FUNCTION = `function (payload) {
  if (window.top !== window || window.frameElement !== null) return { ok: false, code: 'frame_not_top_level' };
  if (window.location.origin === 'null') return { ok: false, code: 'opaque_origin' };
  if (!payload || !Array.isArray(payload.fields)) return { ok: false, code: 'invalid_request' };
  if (window.location.origin !== payload.expectedOrigin) return { ok: false, code: 'origin_mismatch' };
  if (globalThis[payload.contextMarker] !== payload.contextToken) return { ok: false, code: 'context_mismatch' };
  var targets = [];
  var targetNames = [];
  // Resolve and validate every target before changing any target.
  for (var j = 0; j < payload.fields.length; j += 1) {
    var candidate = payload.fields[j];
    var resolved;
    try { resolved = document.querySelector(candidate.selector); } catch (_) { return { ok: false, code: 'invalid_request' }; }
    if (!resolved || targets.indexOf(resolved) !== -1 || targetNames.indexOf(candidate.name) !== -1) {
      return { ok: false, code: 'duplicate_or_missing_target' };
    }
    if (!(resolved instanceof HTMLInputElement) && !(resolved instanceof HTMLTextAreaElement)) {
      return { ok: false, code: 'unsupported_field' };
    }
    if (resolved.disabled || resolved.readOnly) return { ok: false, code: 'uneditable_field' };
    var resolvedPrototype = resolved instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
    var resolvedSetter = Object.getOwnPropertyDescriptor(resolvedPrototype, 'value');
    if (!resolvedSetter || typeof resolvedSetter.set !== 'function') return { ok: false, code: 'unsupported_field' };
    targets.push(resolved);
    targetNames.push(candidate.name);
  }
  var affected = 0;
  var names = [];
  for (var i = 0; i < payload.fields.length; i += 1) {
    var field = payload.fields[i];
    var element = targets[i];
    var nextValue = payload.mode === 'clear' ? '' : field.value;
    var prototype = element instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
    var setter = Object.getOwnPropertyDescriptor(prototype, 'value');
    if (!setter || typeof setter.set !== 'function') return { ok: false, code: 'unsupported_field' };
    setter.set.call(element, nextValue);
  }
  for (var k = 0; k < payload.fields.length; k += 1) {
    var changed = targets[k];
    changed.dispatchEvent(new Event('input', { bubbles: true, composed: true }));
    changed.dispatchEvent(new Event('change', { bubbles: true }));
    affected += 1;
    names.push(payload.fields[k].name);
  }
  return { ok: true, affected: affected, fields: names };
}`;

const PROTECTED_SUBMIT_FUNCTION = `function (payload) {
  if (window.top !== window || window.frameElement !== null) return { ok: false, code: 'frame_not_top_level' };
  if (window.location.origin === 'null') return { ok: false, code: 'opaque_origin' };
  if (!payload || typeof payload.submitSelector !== 'string') return { ok: false, code: 'invalid_request' };
  if (window.location.origin !== payload.expectedOrigin) return { ok: false, code: 'origin_mismatch' };
  if (globalThis[payload.contextMarker] !== payload.contextToken) return { ok: false, code: 'context_mismatch' };
  var controls;
  try { controls = document.querySelectorAll(payload.submitSelector); } catch (_) { return { ok: false, code: 'invalid_request' }; }
  if (controls.length !== 1) return { ok: false, code: 'invalid_request' };
  var control = controls[0];
  var isButton = control instanceof HTMLButtonElement && (control.type === '' || control.type.toLowerCase() === 'submit');
  var isInput = control instanceof HTMLInputElement && (control.type.toLowerCase() === 'submit' || control.type.toLowerCase() === 'image');
  if (!isButton && !isInput) return { ok: false, code: 'invalid_request' };
  var form = control.form;
  if (!form || form.ownerDocument !== document) return { ok: false, code: 'invalid_request' };
  if (form.method.toLowerCase() !== 'post') return { ok: false, code: 'invalid_request' };
  if (form.target && form.target.toLowerCase() !== '_self') return { ok: false, code: 'invalid_request' };
  var action;
  try { action = new URL(form.getAttribute('action') || window.location.href, window.location.href); } catch (_) { return { ok: false, code: 'invalid_request' }; }
  if (action.origin !== window.location.origin || action.origin !== payload.expectedOrigin) return { ok: false, code: 'origin_mismatch' };
  try {
    form.requestSubmit(control);
  } catch (_) {
    return { ok: false, code: 'submit_dispatch_failed', uncertain: true };
  }
  return { ok: true };
}`;

const PROTECTED_CONFIRM_FUNCTION = `function (payload) {
  if (window.top !== window || window.frameElement !== null) return { ok: false, code: 'frame_not_top_level' };
  if (window.location.origin === 'null') return { ok: false, code: 'opaque_origin' };
  if (!payload || typeof payload.successId !== 'string') return { ok: false, code: 'invalid_request' };
  if (window.location.origin !== payload.expectedOrigin) return { ok: false, code: 'origin_mismatch' };
  if (globalThis[payload.contextMarker] !== payload.contextToken) return { ok: false, code: 'context_mismatch' };
  var marker = document.getElementById(payload.successId);
  return { ok: true, matched: marker !== null };
}`;

function sanitizedRequest(request: ProtectedFillRequest): {
  mode: 'fill' | 'clear';
  fields: ProtectedField[];
} {
  if (
    !request ||
    (request.mode !== 'fill' && request.mode !== 'clear') ||
    !Array.isArray(request.fields)
  )
    throw new ProtectedFillError('INVALID_REQUEST');
  if (request.fields.length === 0 || request.fields.length > MAX_FIELDS)
    throw new ProtectedFillError('INVALID_REQUEST');
  const fields = request.fields.map((field) => {
    if (
      !field ||
      typeof field.name !== 'string' ||
      field.name.length === 0 ||
      field.name.length > MAX_NAME_LENGTH ||
      typeof field.selector !== 'string' ||
      field.selector.length === 0 ||
      field.selector.length > MAX_SELECTOR_LENGTH
    )
      throw new ProtectedFillError('INVALID_REQUEST');
    if (
      request.mode === 'fill' &&
      (typeof field.value !== 'string' || field.value.length > MAX_VALUE_LENGTH)
    )
      throw new ProtectedFillError('INVALID_REQUEST');
    return {
      name: field.name,
      selector: field.selector,
      ...(request.mode === 'fill' ? { value: field.value } : {}),
    };
  });
  return { mode: request.mode, fields };
}

function assertExpected(
  expected: ProtectedFillRequest['expected'],
  actual: BrowserDocumentBinding
): void {
  if (!expected || expected.document_id !== actual.document_id)
    throw new ProtectedFillError('STALE_DOCUMENT');
  if (!expected.origin || expected.origin === 'null') throw new ProtectedFillError('OPAQUE_ORIGIN');
  if (expected.origin !== actual.origin) throw new ProtectedFillError('ORIGIN_MISMATCH');
  if (actual.origin === 'null') throw new ProtectedFillError('OPAQUE_ORIGIN');
}

/** Execute one bounded protected fill or clear against the observed document. */
export async function executeProtectedFillOrClear(
  page: Page,
  request: ProtectedFillRequest,
  provider: PlaywrightProvider = playwrightProvider
): Promise<ProtectedFillResult> {
  if (provider.name !== 'rebrowser-playwright' || provider.capabilities.evaluateIsolated !== true)
    throw new ProtectedFillError('UNSUPPORTED_DRIVER');
  const input = sanitizedRequest(request);
  const before = await readBrowserDocumentBinding(page);
  if (!before) throw new ProtectedFillError('BROWSER_UNSUPPORTED');
  assertExpected(request.expected, before);

  const cdp = await createCDPSession(page);
  try {
    const contextMarker = `__basProtectedContext_${randomUUID().replace(/-/g, '')}`;
    const contextToken = randomUUID();
    const created = (await cdp.send('Page.createIsolatedWorld', {
      frameId: before.frame_id,
      worldName: `${PROTECTED_WORLD}-${randomUUID()}`,
      grantUniveralAccess: false,
    })) as { executionContextId?: unknown };
    if (typeof created.executionContextId !== 'number')
      throw new ProtectedFillError('BROWSER_UNSUPPORTED');
    const contextId = created.executionContextId;

    const rebound = await readBrowserDocumentBinding(page);
    if (!rebound) throw new ProtectedFillError('STALE_DOCUMENT');
    assertExpected(request.expected, rebound);
    if (rebound.frame_id !== before.frame_id) throw new ProtectedFillError('STALE_DOCUMENT');

    const marked = (await cdp.send('Runtime.callFunctionOn', {
      executionContextId: contextId,
      functionDeclaration: CONTEXT_MARKER_FUNCTION,
      arguments: [{ value: { name: contextMarker, value: contextToken } }],
      returnByValue: true,
    })) as { result?: { value?: { origin?: unknown; marker?: unknown } } };
    if (
      marked.result?.value?.marker !== true ||
      marked.result.value.origin !== request.expected.origin
    )
      throw new ProtectedFillError('STALE_DOCUMENT');

    const evaluated = (await cdp.send('Runtime.callFunctionOn', {
      executionContextId: contextId,
      functionDeclaration: PROTECTED_FORM_FUNCTION,
      arguments: [
        {
          value: {
            ...input,
            expectedOrigin: request.expected.origin,
            contextMarker,
            contextToken,
          },
        },
      ],
      returnByValue: true,
      awaitPromise: false,
    })) as { result?: { value?: unknown } };
    const result = evaluated.result?.value as BrowserResult | undefined;
    if (
      !result ||
      result.ok !== true ||
      typeof result.affected !== 'number' ||
      !Array.isArray(result.fields)
    ) {
      const code = result?.code;
      if (code === 'frame_not_top_level') throw new ProtectedFillError('FRAME_NOT_TOP_LEVEL');
      if (code === 'opaque_origin') throw new ProtectedFillError('OPAQUE_ORIGIN');
      if (code === 'origin_mismatch') throw new ProtectedFillError('ORIGIN_MISMATCH');
      if (code === 'context_mismatch') throw new ProtectedFillError('STALE_DOCUMENT');
      throw new ProtectedFillError(
        code === 'invalid_request' ? 'INVALID_REQUEST' : 'EXECUTION_FAILED'
      );
    }
    const after = await readBrowserDocumentBinding(page);
    if (!after) throw new ProtectedFillError('STALE_DOCUMENT');
    assertExpected(request.expected, after);
    return {
      status: 'ok',
      operation_class: input.mode === 'fill' ? 'protected_fill' : 'protected_clear',
      affected_count: result.affected,
      fields: result.fields.filter((field): field is string => typeof field === 'string'),
      origin: after.origin,
      document_id: after.document_id,
    };
  } catch (error) {
    if (error instanceof ProtectedFillError) throw error;
    throw new ProtectedFillError('STALE_DOCUMENT');
  } finally {
    await detachCDPSession(cdp);
  }
}

function assertSubmitRequest(request: ProtectedSubmitRequest): void {
  if (
    !request ||
    !request.expected ||
    typeof request.submit_selector !== 'string' ||
    request.submit_selector.length === 0 ||
    request.submit_selector.length > MAX_SELECTOR_LENGTH
  ) {
    throw new ProtectedSubmitError('INVALID_REQUEST');
  }
}

/** Execute one fixed, same-origin POST form submit in the observed top-level document. */
export async function executeProtectedSubmit(
  page: Page,
  request: ProtectedSubmitRequest,
  provider: PlaywrightProvider = playwrightProvider
): Promise<ProtectedSubmitResult> {
  if (provider.name !== 'rebrowser-playwright' || provider.capabilities.evaluateIsolated !== true) {
    throw new ProtectedSubmitError('UNSUPPORTED_DRIVER');
  }
  assertSubmitRequest(request);
  const before = await readBrowserDocumentBinding(page);
  if (!before) throw new ProtectedSubmitError('BROWSER_UNSUPPORTED');
  assertExpected(request.expected, before);

  const cdp = await createCDPSession(page);
  let dispatchAttempted = false;
  try {
    const contextMarker = `__basProtectedSubmitContext_${randomUUID().replace(/-/g, '')}`;
    const contextToken = randomUUID();
    const created = (await cdp.send('Page.createIsolatedWorld', {
      frameId: before.frame_id,
      worldName: `${PROTECTED_WORLD}-submit-${randomUUID()}`,
      grantUniveralAccess: false,
    })) as { executionContextId?: unknown };
    if (typeof created.executionContextId !== 'number')
      throw new ProtectedSubmitError('BROWSER_UNSUPPORTED');
    const contextId = created.executionContextId;
    const rebound = await readBrowserDocumentBinding(page);
    if (!rebound) throw new ProtectedSubmitError('STALE_DOCUMENT');
    assertExpected(request.expected, rebound);
    if (rebound.frame_id !== before.frame_id) throw new ProtectedSubmitError('STALE_DOCUMENT');
    const marked = (await cdp.send('Runtime.callFunctionOn', {
      executionContextId: contextId,
      functionDeclaration: CONTEXT_MARKER_FUNCTION,
      arguments: [{ value: { name: contextMarker, value: contextToken } }],
      returnByValue: true,
    })) as { result?: { value?: { origin?: unknown; marker?: unknown } } };
    if (
      marked.result?.value?.marker !== true ||
      marked.result.value.origin !== request.expected.origin
    ) {
      throw new ProtectedSubmitError('STALE_DOCUMENT');
    }

    dispatchAttempted = true;
    const evaluated = (await cdp.send('Runtime.callFunctionOn', {
      executionContextId: contextId,
      functionDeclaration: PROTECTED_SUBMIT_FUNCTION,
      arguments: [
        {
          value: {
            submitSelector: request.submit_selector,
            expectedOrigin: request.expected.origin,
            contextMarker,
            contextToken,
          },
        },
      ],
      returnByValue: true,
      awaitPromise: false,
    })) as {
      result?: { value?: { ok?: boolean; code?: string; uncertain?: boolean } };
      exceptionDetails?: unknown;
    };
    const result = evaluated.result?.value;
    if (!result || typeof result.ok !== 'boolean') {
      throw new ProtectedSubmitError('EXECUTION_FAILED', true);
    }
    if (!result?.ok) {
      if (result?.code === 'frame_not_top_level')
        throw new ProtectedSubmitError('FRAME_NOT_TOP_LEVEL');
      if (result?.code === 'opaque_origin') throw new ProtectedSubmitError('OPAQUE_ORIGIN');
      if (result?.code === 'origin_mismatch') throw new ProtectedSubmitError('ORIGIN_MISMATCH');
      if (result?.code === 'context_mismatch') throw new ProtectedSubmitError('STALE_DOCUMENT');
      throw new ProtectedSubmitError('EXECUTION_FAILED', result?.uncertain === true);
    }
    return {
      status: 'submitted',
      operation_class: 'protected_submit',
      origin: request.expected.origin,
      document_id: request.expected.document_id,
    };
  } catch (error) {
    if (error instanceof ProtectedSubmitError) throw error;
    throw new ProtectedSubmitError('EXECUTION_FAILED', dispatchAttempted);
  } finally {
    await detachCDPSession(cdp);
  }
}

/** Confirm only a selector-bound success marker on the current same-origin top-level page. */
export async function executeProtectedConfirm(
  page: Page,
  request: ProtectedConfirmRequest,
  provider: PlaywrightProvider = playwrightProvider
): Promise<ProtectedConfirmResult> {
  if (provider.name !== 'rebrowser-playwright' || provider.capabilities.evaluateIsolated !== true) {
    throw new ProtectedConfirmError('UNSUPPORTED_DRIVER');
  }
  if (
    !request ||
    request.expected_origin === 'null' ||
    typeof request.expected_origin !== 'string' ||
    typeof request.success_selector !== 'string' ||
    !/^#[A-Za-z][A-Za-z0-9_-]{0,63}$/.test(request.success_selector) ||
    typeof request.pre_submit_document_id !== 'string' ||
    request.pre_submit_document_id.length === 0
  ) {
    throw new ProtectedConfirmError('INVALID_REQUEST');
  }
  const before = await readBrowserDocumentBinding(page);
  if (!before) throw new ProtectedConfirmError('BROWSER_UNSUPPORTED');
  if (before.origin === 'null') throw new ProtectedConfirmError('OPAQUE_ORIGIN');
  if (before.origin !== request.expected_origin) throw new ProtectedConfirmError('ORIGIN_MISMATCH');
  if (before.document_id === request.pre_submit_document_id)
    throw new ProtectedConfirmError('STALE_DOCUMENT');

  const cdp = await createCDPSession(page);
  let evaluationAttempted = false;
  try {
    const contextMarker = `__basProtectedConfirmContext_${randomUUID().replace(/-/g, '')}`;
    const contextToken = randomUUID();
    const created = (await cdp.send('Page.createIsolatedWorld', {
      frameId: before.frame_id,
      worldName: `${PROTECTED_WORLD}-confirm-${randomUUID()}`,
      grantUniveralAccess: false,
    })) as { executionContextId?: unknown };
    if (typeof created.executionContextId !== 'number')
      throw new ProtectedConfirmError('BROWSER_UNSUPPORTED');
    const contextId = created.executionContextId;
    const rebound = await readBrowserDocumentBinding(page);
    if (
      !rebound ||
      rebound.frame_id !== before.frame_id ||
      rebound.document_id === request.pre_submit_document_id
    )
      throw new ProtectedConfirmError('STALE_DOCUMENT');
    if (rebound.origin !== request.expected_origin)
      throw new ProtectedConfirmError('ORIGIN_MISMATCH');
    const marked = (await cdp.send('Runtime.callFunctionOn', {
      executionContextId: contextId,
      functionDeclaration: CONTEXT_MARKER_FUNCTION,
      arguments: [{ value: { name: contextMarker, value: contextToken } }],
      returnByValue: true,
    })) as { result?: { value?: { origin?: unknown; marker?: unknown } } };
    if (
      marked.result?.value?.marker !== true ||
      marked.result.value.origin !== request.expected_origin
    ) {
      throw new ProtectedConfirmError('STALE_DOCUMENT');
    }

    evaluationAttempted = true;
    const evaluated = (await cdp.send('Runtime.callFunctionOn', {
      executionContextId: contextId,
      functionDeclaration: PROTECTED_CONFIRM_FUNCTION,
      arguments: [
        {
          value: {
            expectedOrigin: request.expected_origin,
            successId: request.success_selector.slice(1),
            contextMarker,
            contextToken,
          },
        },
      ],
      returnByValue: true,
      awaitPromise: false,
    })) as {
      result?: { value?: { ok?: boolean; matched?: boolean; code?: string } };
      exceptionDetails?: unknown;
    };
    const result = evaluated.result?.value;
    if (!result || typeof result.ok !== 'boolean')
      throw new ProtectedConfirmError('EXECUTION_FAILED', true);
    if (!result.ok) {
      if (result.code === 'frame_not_top_level')
        throw new ProtectedConfirmError('FRAME_NOT_TOP_LEVEL');
      if (result.code === 'opaque_origin') throw new ProtectedConfirmError('OPAQUE_ORIGIN');
      if (result.code === 'origin_mismatch') throw new ProtectedConfirmError('ORIGIN_MISMATCH');
      if (result.code === 'context_mismatch') throw new ProtectedConfirmError('STALE_DOCUMENT');
      throw new ProtectedConfirmError('INVALID_REQUEST');
    }
    const after = await readBrowserDocumentBinding(page);
    if (!after || after.frame_id !== before.frame_id || after.document_id !== before.document_id)
      throw new ProtectedConfirmError('STALE_DOCUMENT', true);
    if (after.origin !== request.expected_origin)
      throw new ProtectedConfirmError('ORIGIN_MISMATCH', true);
    return {
      status: 'observed',
      operation_class: 'protected_confirm',
      matched: result.matched === true,
    };
  } catch (error) {
    if (error instanceof ProtectedConfirmError) throw error;
    throw new ProtectedConfirmError('EXECUTION_FAILED', evaluationAttempted);
  } finally {
    await detachCDPSession(cdp);
  }
}
