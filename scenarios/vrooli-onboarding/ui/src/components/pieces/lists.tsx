import { type ReactNode, useEffect } from "react";
import { useKept } from "../../hooks/useKept";
import { t } from "../../i18n";
import { DOZEN } from "../../lib/apps";
import { Words } from "./words";

/** Any number of things, a dozen at a time. */
export function Dozen<T>({ name, items, step = DOZEN, render, className = "rows" }: { name: string; items: T[]; step?: number; render: (item: T) => ReactNode; className?: string }) {
  const [most, setMost] = useKept(`dozen ${name}`, step);
  const left = items.length - most;
  return (
    <>
      <ul className={className}>{items.slice(0, most).map(render)}</ul>
      {left > 0 ? <button type="button" className="textbutton" onClick={() => { setMost(most + step); }}>{t("list.showMore", { n: Math.min(step, left), left })}</button> : null}
    </>
  );
}

/** Closed until asked for. What is inside is not made before that. */
export function Fold({ name, title, note, children, onToggle, reveal = false }: { name: string; title: string; note?: string; children: () => ReactNode; onToggle?: (open: boolean) => void; /** Something inside was asked for by its address or in the picture. */ reveal?: boolean }) {
  const [open, setOpen] = useKept(`fold ${name}`, reveal);
  useEffect(() => { if (reveal) setOpen(true); }, [reveal, setOpen]);
  return (
    <section className="fold" data-open={open || undefined}>
      <h2>
        <button type="button" className="row" aria-expanded={open} onClick={() => { setOpen(!open); onToggle?.(!open); }}>
          <Words name={title} note={note} />
          <i className="chevron" aria-hidden="true" />
        </button>
      </h2>
      {open ? <div className="rows">{children()}</div> : null}
    </section>
  );
}
