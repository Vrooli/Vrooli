import { ArrowLeft, X } from 'lucide-react';
import { createContext, useContext, useEffect, useRef } from 'react';
import type { ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { useCompute } from './context.js';
import { IconButton, Spinner } from './primitives.js';

const TitleId = createContext('');

const FOCUSABLE = 'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), summary, [tabindex]:not([tabindex="-1"])';

interface PanelShellProps {
  titleId: string;
  /** False while another panel is open over this one. */
  top: boolean;
  onClose: () => void;
  children: ReactNode;
}

/** The side panel itself: focus moves in, stays in, and goes back to where it was. */
export function PanelShell({ titleId, top, onClose, children }: PanelShellProps) {
  const shell = useRef<HTMLElement | null>(null);
  const close = useRef(onClose);
  useEffect(() => { close.current = onClose; });

  useEffect(() => {
    const before = document.activeElement;
    return () => {
      if (before instanceof HTMLElement && document.contains(before)) before.focus({ preventScroll: true });
    };
  }, []);

  useEffect(() => {
    if (!top) return;
    const panel = shell.current;
    if (panel && !panel.contains(document.activeElement)) {
      (panel.querySelector<HTMLElement>('[data-autofocus]') ?? panel).focus({ preventScroll: true });
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !event.defaultPrevented) {
        event.preventDefault();
        close.current();
        return;
      }
      if (event.key !== 'Tab' || !panel) return;
      const stops = [...panel.querySelectorAll<HTMLElement>(FOCUSABLE)].filter(stop => stop.closest('details:not([open]) > :not(summary)') === null);
      const first = stops[0];
      const last = stops.at(-1);
      if (!first || !last) return;
      const at = document.activeElement;
      const outside = !panel.contains(at) || at === panel;
      if (event.shiftKey && (outside || at === first)) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && (at === last || !panel.contains(at))) {
        event.preventDefault();
        first.focus();
      }
    };
    document.addEventListener('keydown', onKeyDown);
    return () => { document.removeEventListener('keydown', onKeyDown); };
  }, [top]);

  return createPortal(
    <div className="vc vc-layer" hidden={!top}>
      <div className="vc-scrim" onClick={onClose} aria-hidden="true" />
      <section ref={shell} className="vc-dr" role="dialog" aria-modal="true" aria-labelledby={titleId} tabIndex={-1}>
        <TitleId.Provider value={titleId}>{children}</TitleId.Provider>
      </section>
    </div>,
    document.body,
  );
}

interface PanelProps {
  title: string;
  onBack?: () => void;
  footer?: ReactNode;
  /** Buttons side by side instead of stacked. */
  footerRow?: boolean;
  children: ReactNode;
}

/** The parts every panel has. */
export function Panel({ title, onBack, footer, footerRow, children }: PanelProps) {
  const { w, close } = useCompute();
  const titleId = useContext(TitleId);
  const header = useRef<HTMLDivElement>(null);
  const scroll = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const panel = header.current?.closest<HTMLElement>('[role=dialog]');
    if (!panel || panel.closest('[hidden]')) return;
    const at = document.activeElement;
    // The button that was pressed may be gone after a step. The focus stays in the panel then.
    if (at === null || at === document.body) panel.focus({ preventScroll: true });
  });
  // What was asked for can arrive after the panel did, and then its first field takes over.
  useEffect(() => {
    const panel = header.current?.closest<HTMLElement>('[role=dialog]');
    if (panel && document.activeElement === panel) panel.querySelector<HTMLElement>('[data-autofocus]')?.focus({ preventScroll: true });
  }, []);
  // A part that scrolls with nothing in it to focus could not be read with the keyboard.
  useEffect(() => {
    const part = scroll.current;
    if (!part) return;
    const settle = () => {
      if (part.scrollHeight > part.clientHeight && !part.querySelector(FOCUSABLE)) part.tabIndex = 0;
      else part.removeAttribute('tabindex');
    };
    settle();
    if (typeof ResizeObserver === 'undefined') return;
    const sizes = new ResizeObserver(settle);
    sizes.observe(part);
    return () => { sizes.disconnect(); };
  });
  return (
    <>
      <div className="vc-head" ref={header}>
        {onBack && <IconButton icon={ArrowLeft} label={w.common.back} onClick={onBack} />}
        <h2 id={titleId}>{title}</h2>
        <IconButton icon={X} label={w.common.close} onClick={close} />
      </div>
      <div className="vc-scroll" ref={scroll}>{children}</div>
      {footer && <footer className={footerRow ? 'vc-two' : undefined}>{footer}</footer>}
    </>
  );
}

export function PanelLoading({ title }: { title: string }) {
  const { w } = useCompute();
  return <Panel title={title}><Spinner>{w.common.loading}</Spinner></Panel>;
}
