import { useCallback } from 'react';
import { useToastActions } from '@vrooli/react-component-library/ToastManager/1';
import type { ErrorDetail } from '../../types/api';
import { isApiError } from '../api/apiFetch';
import { SignInFirst } from '../signIn/SignInFirst';

export function useApiErrorNotification() {
  const actions = useToastActions();
  return useCallback((err: unknown, retryFn?: () => void) => {
    // The sign-in is already open over the page, and says why.
    if (err instanceof SignInFirst) return '';
    if (!isApiError(err)) {
      return actions.push({ tone: 'error', title: err instanceof Error ? err.message : 'An unknown error occurred' });
    }

    const detail: ErrorDetail | undefined = err.detail;
    let message = err.error || 'An error occurred';
    const recovery = detail?.recovery;
    if (recovery === 'authenticate') message += '. Please sign in and try again';
    else if (recovery === 'wait' && !detail?.retry_after_seconds) message += '. Try again shortly';
    else if (recovery === 'fix_input') message += detail?.field ? `. Please correct the "${detail.field}" field` : '. Please check your input';
    else if (recovery === 'check_config') message += '. Check your configuration settings';
    else if (recovery === 'contact_admin') message += '. Contact your administrator';
    else if (recovery === 'none') message += '. If this persists, contact support';
    if (detail?.request_id) message += ` (ref: ${detail.request_id.slice(-8)})`;

    let id = '';
    const retry = detail?.retryable && (recovery === 'wait' || recovery === undefined) ? retryFn : undefined;
    id = actions.push({
      tone: 'error',
      title: message,
      dedupeKey: err.error + (detail?.code ?? ''),
      durationMs: detail?.retry_after_seconds ? detail.retry_after_seconds * 1000 + 2000 : 0,
      action: retry ? { label: 'Retry', onSelect: () => { try { retry(); } finally { actions.dismiss(id); } } } : undefined,
    });
    return id;
  }, [actions]);
}
