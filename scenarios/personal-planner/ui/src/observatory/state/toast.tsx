import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { Icon } from "../ui/Icon";

/** Every action that changes the plan confirms itself here, with Undo when it can be undone. */
type ToastSpec = { id: number; content: ReactNode; undo?: () => void; ms: number };
type ShowToast = (content: ReactNode, opts?: { undo?: () => void; ms?: number }) => void;

const ToastContext = createContext<ShowToast | null>(null);
const DEFAULT_MS = 5200;
const EXIT_MS = 300;

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toast, setToast] = useState<ToastSpec | null>(null);
  const [leaving, setLeaving] = useState(false);
  const seq = useRef(0);
  const show = useCallback<ShowToast>((content, opts = {}) => {
    seq.current += 1;
    setLeaving(false);
    setToast({ id: seq.current, content, undo: opts.undo, ms: opts.ms ?? DEFAULT_MS });
  }, []);
  const close = useCallback(() => setLeaving(true), []);

  useEffect(() => {
    if (!toast) return;
    const timer = window.setTimeout(close, toast.ms);
    return () => window.clearTimeout(timer);
  }, [toast, close]);
  useEffect(() => {
    if (!leaving) return;
    const timer = window.setTimeout(() => { setToast(null); setLeaving(false); }, EXIT_MS);
    return () => window.clearTimeout(timer);
  }, [leaving]);

  return (
    <ToastContext.Provider value={show}>
      {children}
      <ToastView toast={toast} leaving={leaving} onClose={close} />
    </ToastContext.Provider>
  );
}

function ToastView({ toast, leaving, onClose }: { toast: ToastSpec | null; leaving: boolean; onClose: () => void }) {
  const { t } = useTranslation();
  if (!toast) return <div id="toast" />;
  return (
    <div id="toast">
      <div key={toast.id} className={`glass strong toast${leaving ? " out" : ""}`} role="status">
        <svg className="tring" viewBox="0 0 24 24" aria-hidden="true">
          <circle className="tt" cx="12" cy="12" r="10" />
          <circle className="tv" cx="12" cy="12" r="10" style={{ ["--dur" as string]: `${toast.ms}ms` }} />
        </svg>
        <div style={{ flex: 1, minWidth: 0 }}>{toast.content}</div>
        {toast.undo ? (
          <button type="button" className="btn sm" onClick={() => { const undo = toast.undo; onClose(); undo?.(); }}>
            <Icon name="undo" size={13} />{t(strings.observatory.common.undo)}
          </button>
        ) : null}
        <button type="button" className="iconbtn sm bare" aria-label={t(strings.observatory.common.dismiss)} onClick={onClose}><Icon name="x" /></button>
      </div>
    </div>
  );
}

export function useToast(): ShowToast {
  const value = useContext(ToastContext);
  if (!value) throw new Error("useToast must be used inside ToastProvider");
  return value;
}
