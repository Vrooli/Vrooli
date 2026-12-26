import { useEffect, useId, useRef } from 'react';
import type { ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { ArrowLeft, X } from 'lucide-react';

interface DrawerShellProps {
  open: boolean;
  onClose: () => void;
  title: string;
  eyebrow?: string;
  onBack?: () => void;
  backLabel?: string;
  children: ReactNode;
}

export function DrawerShell({ open, onClose, title, eyebrow, onBack, backLabel = 'Back', children }: DrawerShellProps) {
  const headingId = useId();
  const panelRef = useRef<HTMLDivElement | null>(null);
  const closeRef = useRef<HTMLButtonElement | null>(null);
  const restoreRef = useRef<Element | null>(null);

  useEffect(() => {
    if (!open) return;
    restoreRef.current = document.activeElement;
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    const focusTimer = window.setTimeout(() => {
      const target = panelRef.current?.querySelector<HTMLElement>('[data-autofocus="true"]') ?? closeRef.current;
      target?.focus({ preventScroll: true });
    }, 0);
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault();
        onClose();
        return;
      }
      if (event.key !== 'Tab') return;
      const focusable = panelRef.current?.querySelectorAll<HTMLElement>(
        'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), summary, [tabindex]:not([tabindex="-1"])',
      );
      if (!focusable || focusable.length === 0) return;
      const first = focusable[0];
      const last = focusable[focusable.length - 1];
      if (!first || !last) return;
      if (event.shiftKey && document.activeElement === first) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && document.activeElement === last) {
        event.preventDefault();
        first.focus();
      }
    };
    document.addEventListener('keydown', handleKeyDown);
    return () => {
      window.clearTimeout(focusTimer);
      document.body.style.overflow = previousOverflow;
      document.removeEventListener('keydown', handleKeyDown);
      const previous = restoreRef.current;
      if (previous instanceof HTMLElement && document.contains(previous)) previous.focus({ preventScroll: true });
    };
  }, [open, onClose]);

  if (!open) return null;
  return createPortal(
    <div className="cu-overlay" data-compute-ui="drawer" onMouseDown={event => { if (event.target === event.currentTarget) onClose(); }}>
      <div ref={panelRef} className="cu-drawer" role="dialog" aria-modal="true" aria-labelledby={headingId} data-testid="compute-machines-drawer">
        <header className="cu-drawer__header">
          <div className="cu-drawer__heading">
            {onBack && (
              <button type="button" className="cu-back" onClick={onBack}>
                <ArrowLeft size={15} aria-hidden="true" />{backLabel}
              </button>
            )}
            {eyebrow && <span className="cu-eyebrow">{eyebrow}</span>}
            <h2 id={headingId}>{title}</h2>
          </div>
          <button ref={closeRef} type="button" className="cu-close" aria-label="Close machines" onClick={onClose}>
            <X size={19} aria-hidden="true" />
          </button>
        </header>
        <div className="cu-drawer__body">{children}</div>
      </div>
    </div>,
    document.body,
  );
}
