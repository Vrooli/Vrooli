import { useEffect, useRef } from "react";
import { NavigationType, useNavigationType } from "react-router-dom";

import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

let pagesShown = 0;

/**
 * The page's one heading. It names the browser tab, and after going to another
 * page it takes the focus, so a screen reader says where the person is now.
 */
export function PageTitle({ children, className }: { children: string; className?: string }) {
  const { t } = useTranslation();
  const heading = useRef<HTMLHeadingElement>(null);
  const back = useNavigationType() === NavigationType.Pop;
  const cameBack = useRef(back);
  const app = t(strings.app.title);
  useEffect(() => { document.title = `${children} · ${app}`; }, [children, app]);
  useEffect(() => {
    const first = pagesShown === 0;
    pagesShown += 1;
    if (first || document.querySelector("[role=dialog]")) return;
    // Going back keeps the place the person had scrolled to.
    if (!cameBack.current) window.scrollTo(0, 0);
    heading.current?.focus({ preventScroll: true });
  }, []);
  return <h1 ref={heading} tabIndex={-1} className={className}>{children}</h1>;
}
