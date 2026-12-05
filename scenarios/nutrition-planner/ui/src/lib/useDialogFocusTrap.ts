import { useEffect, useRef } from "react";

const focusableSelector = "button, a[href], input, select, textarea, summary, [tabindex]";

function isTabbable(element: HTMLElement) {
  if (element.tabIndex < 0 || element.matches(":disabled") || element.closest("[hidden], [inert], [aria-hidden='true']")) return false;
  const closedDisclosure = element.closest("details:not([open])");
  if (closedDisclosure && element !== closedDisclosure.querySelector(":scope > summary")) return false;
  return typeof element.checkVisibility !== "function" || element.checkVisibility({ visibilityProperty: true });
}

export function useDialogFocusTrap(
  open: boolean,
  onClose: () => void,
  dialogSelector = "[role=\"dialog\"]",
) {
  const close = useRef(onClose);
  useEffect(() => { close.current = onClose; }, [onClose]);

  useEffect(() => {
    if (!open) return;
    const dialog = document.querySelector<HTMLElement>(dialogSelector);
    if (!dialog) return;
    const previous = document.activeElement;
    const previousTabIndex = dialog.getAttribute("tabindex");
    if (previousTabIndex === null) dialog.tabIndex = -1;
    const focusable = () => {
      const elements = Array.from(dialog.querySelectorAll<HTMLElement>(focusableSelector)).filter(isTabbable);
      // Action bars can render their visual primary action after secondary actions.
      // Keep keyboard order aligned with the primary-first action contract.
      const actions = elements.filter((element) => element.closest("[data-rcl-overlay-action-bar]"));
      const orderedActions = actions.slice().sort((a, b) =>
        Number(b.getAttribute("data-primary") === "true") - Number(a.getAttribute("data-primary") === "true"),
      );
      let actionIndex = 0;
      return elements.map((element) =>
        element.closest("[data-rcl-overlay-action-bar]") ? orderedActions[actionIndex++] : element,
      );
    };
    const preferred = dialog.querySelector<HTMLElement>("[data-dialog-initial-focus]");
    (preferred && isTabbable(preferred) ? preferred : focusable()[0] ?? dialog).focus();

    const restoreContainment = () => {
      if (dialog.isConnected && !dialog.contains(document.activeElement)) (focusable()[0] ?? dialog).focus();
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented || !dialog.isConnected) return;
      if (event.key === "Escape") {
        event.preventDefault();
        close.current();
        return;
      }
      if (event.key !== "Tab") return;
      const elements = focusable();
      const first = elements[0];
      const last = elements.at(-1);
      const active = document.activeElement;
      const activeIndex = elements.indexOf(active as HTMLElement);
      if (!elements.length || activeIndex < 0) {
        event.preventDefault();
        (event.shiftKey ? last ?? dialog : first ?? dialog).focus();
        return;
      }
      const nextIndex = activeIndex + (event.shiftKey ? -1 : 1);
      event.preventDefault();
      elements[(nextIndex + elements.length) % elements.length]?.focus();
    };

    document.addEventListener("keydown", onKeyDown);
    document.addEventListener("focusin", restoreContainment);
    // A pending action can remove or disable the focused control without a focusin event.
    const observer = new MutationObserver(restoreContainment);
    observer.observe(dialog, {
      subtree: true,
      childList: true,
      attributes: true,
      attributeFilter: ["disabled", "hidden", "inert", "class", "style"],
    });
    return () => {
      observer.disconnect();
      document.removeEventListener("keydown", onKeyDown);
      document.removeEventListener("focusin", restoreContainment);
      if (previousTabIndex === null) dialog.removeAttribute("tabindex");
      if ((previous instanceof HTMLElement || previous instanceof SVGElement) && previous.isConnected) previous.focus();
    };
  }, [dialogSelector, open]);
}
