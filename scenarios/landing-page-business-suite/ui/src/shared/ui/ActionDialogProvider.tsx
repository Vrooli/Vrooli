import { createContext, useCallback, useContext, useRef, useState, type ReactNode } from 'react';
import { AlertDialog } from '@vrooli/react-component-library/AlertDialog/2';
import { Input } from './input';

type Request = { title: string; message: string; actionLabel: string; inputLabel?: string; danger: boolean; value?: string };
type DialogActions = { requestConfirmation: (request: { title: string; message: string; danger: boolean; confirmLabel?: string }) => Promise<boolean>; requestText: (title: string, label: string, value?: string) => Promise<string | null> };
const Context = createContext<DialogActions>({ requestConfirmation: async () => false, requestText: async () => null });

export const useActionDialogs = () => useContext(Context);

export function ActionDialogProvider({ children }: { children: ReactNode }) {
  const [request, setRequest] = useState<Request | null>(null);
  const resolve = useRef<((value: boolean | string | null) => void) | null>(null);
  const open = useCallback((next: Request) => new Promise<boolean | string | null>((done) => { resolve.current?.(null); resolve.current = done; setRequest(next); }), []);
  const requestConfirmation = useCallback(async ({ confirmLabel, ...next }: { title: string; message: string; danger: boolean; confirmLabel?: string }) => (await open({ ...next, actionLabel: confirmLabel ?? (next.danger ? 'Delete' : 'Continue') })) === true, [open]);
  const requestText = useCallback(async (title: string, label: string, value = '') => {
    const result = await open({ title, message: '', actionLabel: 'Save', inputLabel: label, value, danger: false });
    return typeof result === 'string' ? result : null;
  }, [open]);
  const close = (value: boolean | string | null) => { resolve.current?.(value); resolve.current = null; setRequest(null); };

  return <Context.Provider value={{ requestConfirmation, requestText }}>
    {children}
    <AlertDialog open={!!request} title={request?.title ?? ''} description={request?.message ?? ''} destructive={request?.danger} onCancel={() => close(null)} onConfirm={() => close(request?.value === undefined ? true : request.value)} confirmLabel={request?.actionLabel} cancelLabel="Cancel" closeLabel={request?.title}>
      {request?.value !== undefined && <label className="grid gap-2 text-sm">{request.inputLabel}<Input autoFocus value={request.value} onChange={(event) => setRequest((current) => current ? { ...current, value: event.target.value } : current)} /></label>}
    </AlertDialog>
  </Context.Provider>;
}
