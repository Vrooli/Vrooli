import { useCallback } from 'react';
import { useToastActions, type ToastTone } from '@vrooli/react-component-library/ToastManager/1';

type Notice = { type: ToastTone; message: string; title?: string; duration?: number };

export function useNotifications() {
  const actions = useToastActions();
  const addToast = useCallback(({ type, message, title, duration }: Notice) => actions.push({
    tone: type,
    title: title ?? message,
    message: title ? message : undefined,
    durationMs: duration,
  }), [actions]);
  const success = useCallback((message: string, title?: string) => addToast({ type: 'success', message, title }), [addToast]);
  const error = useCallback((message: string, title?: string) => addToast({ type: 'error', message, title, duration: 6000 }), [addToast]);
  const warning = useCallback((message: string, title?: string) => addToast({ type: 'warning', message, title }), [addToast]);
  const info = useCallback((message: string, title?: string) => addToast({ type: 'info', message, title }), [addToast]);

  return { addToast, removeToast: actions.dismiss, clearToasts: actions.clear, success, error, warning, info };
}
