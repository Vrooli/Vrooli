import { createContext, type ReactNode, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import { t } from "../i18n";
import { addressOf, go } from "../lib/router";

/** Long enough to read, and long enough to change your mind. */
const READ_MS = 5_000;
const UNDO_MS = 12_000;

export interface Notice {
  text: string;
  undo?: () => void;
  /** A place here, or a whole address elsewhere. */
  link?: { label: string; path?: string; href?: string; /** It is one of our own pages, so this window goes there. */ ours?: boolean };
}

const NoticeContext = createContext<((notice: Notice) => void) | undefined>(undefined);

export function useNotice(): (notice: Notice) => void {
  const say = useContext(NoticeContext);
  if (!say) throw new Error("useNotice needs a NoticeProvider above it");
  return say;
}

/** One line at a time, read out by screen readers. It waits while a person points at it or stands on it. */
export function NoticeProvider({ children }: { children: ReactNode }) {
  const [notice, setNotice] = useState<Notice & { key: number }>();
  const [up, setUp] = useState(false);
  const [held, setHeld] = useState(false);
  const count = useRef(0);

  const say = useCallback((next: Notice) => {
    count.current += 1;
    setNotice({ ...next, key: count.current });
    setUp(true);
  }, []);

  useEffect(() => {
    if (!notice || !up || held) return;
    const timer = setTimeout(() => { setUp(false); }, notice.undo ? UNDO_MS : READ_MS);
    return () => { clearTimeout(timer); };
  }, [notice, up, held]);

  const { undo, link } = notice ?? {};
  const shown = useMemo(() => ({ onPointerEnter: () => { setHeld(true); }, onPointerLeave: () => { setHeld(false); }, onFocus: () => { setHeld(true); }, onBlur: () => { setHeld(false); } }), []);
  return (
    <NoticeContext.Provider value={say}>
      {children}
      <div className="notice" data-up={up || undefined} {...shown}>
        <span role="status">{up ? notice?.text : ""}</span>
        {up && undo ? <button type="button" onClick={() => { setUp(false); undo(); }}>{t("act.undo")}</button> : null}
        {up && link ? <NoticeLink {...link} onUse={() => { setUp(false); }} /> : null}
      </div>
    </NoticeContext.Provider>
  );
}

function NoticeLink({ label, path, href, ours, onUse }: NonNullable<Notice["link"]> & { onUse: () => void }) {
  if (ours) return <a href={href} onClick={onUse}>{label}</a>;
  if (path === undefined) return <a href={href} target="_blank" rel="noreferrer" onClick={onUse}>{label}</a>;
  return <a href={addressOf(path)} onClick={(event) => { event.preventDefault(); onUse(); go(path); }}>{label}</a>;
}
