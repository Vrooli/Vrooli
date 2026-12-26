import { lazy, Suspense, useEffect, useRef } from "react";
import { NavLink, useLocation } from "react-router-dom";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { NoochIcon } from "../nooch/icons";
import { NAV_ITEMS } from "./navItems";

const PrepWindow = lazy(async () => ({ default: (await import("./PrepWindow")).PrepWindow }));
const QuickCapture = lazy(async () => ({ default: (await import("./QuickCapture")).QuickCapture }));

export type Tool = "capture" | "more" | "movement" | "prep";
const moreItems = NAV_ITEMS.filter(({key}) => !["today", "week", "groceries"].includes(key));

export function ShellTools({tool, minutes, close}: {tool?: Tool; minutes?: number; close: () => void}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const { t } = useTranslation();
  const { key } = useLocation();
  const openedOn = useRef(key);
  useEffect(() => {
    if (!tool) {
      openedOn.current = key;
      if (dialog.current?.open) dialog.current.close();
      return;
    }
    if (openedOn.current !== key) { close(); return; }
    const element = dialog.current;
    if (!element) return;
    if (!element.open) {
      element.showModal();
      element.querySelector("input")?.focus();
    }
  }, [tool, key, close]);
  const labels = {movement: strings.layout.movement.title, capture: strings.layout.captureHint, more: strings.layout.goTo, prep: strings.layout.prepWindow};
  return <dialog ref={dialog} className={`shell-dialog ${tool ?? "more"}`} aria-label={t(labels[tool ?? "more"])}
    onCancel={close} onPointerDown={event => { if (event.target === dialog.current) close(); }}>
    <div className="shell-dialog-body">
      <button className="ib dismiss" aria-label={t(strings.layout.close)} onClick={close}><NoochIcon name="x" /></button>
      <Suspense fallback={<p role="status" className="pad">{t(strings.layout.loadingPage)}</p>}>
      {tool === "capture" || tool === "movement" ? <QuickCapture movement={tool === "movement"} onClose={close} /> : tool === "prep" ? <PrepWindow initialMinutes={minutes} /> : <>
        <h2>{t(strings.layout.goTo)}</h2>
        {moreItems.map(item => <NavLink key={item.key} to={item.path} onClick={close}
          data-testid={selectors.layout.navTab({key:item.key})}>{item.icon}{t(item.labelKey)}</NavLink>)}
      </>}
      </Suspense>
    </div>
  </dialog>;
}
