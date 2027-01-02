export interface BrowserHistory {
  entries: { id: string; title: string; url: string }[];
  currentIndex: number;
}

// Touch browsers differ on whether a stationary hold fires contextmenu.
export function startHistoryPress(event: PointerEvent) {
  if (event.pointerType !== "touch") return;
  const anchor = (event.target as Element).closest("button");
  if (!anchor || anchor.disabled) return;
  const controller = new AbortController();
  const options = { signal: controller.signal };
  const timer = setTimeout(() => {
    anchor.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true }));
  }, 500);
  const cancel = () => {
    clearTimeout(timer);
    controller.abort();
  };
  anchor.addEventListener("pointermove", next => {
    if (Math.hypot(next.clientX - event.clientX, next.clientY - event.clientY) > 10) cancel();
  }, options);
  anchor.addEventListener("pointerup", cancel, options);
  anchor.addEventListener("pointercancel", cancel, options);
  anchor.addEventListener("contextmenu", () => {
    cancel();
    // Suppress a second native menu or the synthesized tap on release.
    const block = (next: Event) => {
      next.preventDefault();
      next.stopPropagation();
    };
    const reset = () => {
      anchor.removeEventListener("click", block);
      anchor.removeEventListener("contextmenu", block);
      anchor.removeEventListener("pointerdown", reset);
      anchor.removeEventListener("keydown", reset);
    };
    anchor.addEventListener("click", block);
    anchor.addEventListener("contextmenu", block);
    anchor.addEventListener("pointerdown", reset);
    anchor.addEventListener("keydown", reset);
  }, options);
}

export function openBrowserHistory(
  anchor: HTMLElement,
  operation: "go-back" | "go-forward",
  load: () => Promise<BrowserHistory>,
  select: (id: string) => void,
  labels: { loading: string; error: string | ((cause: unknown) => string); empty: string },
): () => void {
  const doc = anchor.ownerDocument;
  const win = doc.defaultView!;
  const menu = doc.createElement("div");
  const rect = anchor.getBoundingClientRect();
  const above = rect.bottom + 220 > win.innerHeight && rect.top > win.innerHeight - rect.bottom;
  const edge = above ? win.innerHeight - rect.top : rect.bottom;
  menu.style.cssText = `
    position:fixed; z-index:2147483647; box-sizing:border-box; overflow:auto;
    left:clamp(6px, ${rect.left}px, 100vw - 326px); ${above ? "bottom" : "top"}:${edge + 4}px;
    width:min(320px, 100vw - 12px); max-height:min(360px, 100vh - ${edge + 10}px);
    color-scheme:${win.getComputedStyle(anchor).colorScheme || "light dark"};
    background:Canvas; color:CanvasText; padding:6px; border-radius:12px;
    border:1px solid color-mix(in srgb, currentColor 18%, transparent);
    box-shadow:0 6px 24px #0003; font:14px/1.4 system-ui,sans-serif;`;
  menu.tabIndex = -1;
  menu.setAttribute("role", "menu");
  menu.setAttribute("aria-label", anchor.getAttribute("aria-label") ?? "");
  const status = doc.createElement("div");
  status.setAttribute("role", "status");
  status.style.padding = "8px";
  status.textContent = labels.loading;
  menu.append(status);
  doc.body.append(menu);
  anchor.setAttribute("aria-expanded", "true");
  const controller = new AbortController();
  const options = { signal: controller.signal };
  function close() {
    if (controller.signal.aborted) return;
    controller.abort();
    menu.remove();
    anchor.setAttribute("aria-expanded", "false");
  }
  function outside(event: Event) {
    if (!menu.contains(event.target as Node)) close();
  }
  doc.addEventListener("pointerdown", outside, { ...options, capture: true });
  doc.addEventListener("focusin", outside, options);
  win.addEventListener("resize", close, options);
  menu.onkeydown = event => {
    const items = Array.from(menu.querySelectorAll("button"));
    const index = items.findIndex(item => item === doc.activeElement);
    switch (event.key) {
      case "Escape": close(); anchor.focus(); break;
      case "Home": items[0]?.focus(); break;
      case "End": items[items.length - 1]?.focus(); break;
      case "ArrowDown": items[(index + 1) % items.length]?.focus(); break;
      case "ArrowUp": items[(index + items.length - 1) % items.length]?.focus(); break;
      case "Tab": close(); anchor.focus(); return;
      default: return;
    }
    event.stopPropagation();
    event.preventDefault();
  };
  menu.focus();
  void load().then(({ entries, currentIndex }) => {
    if (controller.signal.aborted) return;
    const pages = operation === "go-back" ? entries.slice(0, currentIndex).reverse() : entries.slice(currentIndex + 1);
    if (!pages.length) {
      status.textContent = labels.empty;
      return;
    }
    for (const page of pages) {
      const button = doc.createElement("button");
      button.type = "button";
      button.tabIndex = -1;
      button.setAttribute("role", "menuitem");
      button.style.cssText = `display:block;width:100%;padding:8px 10px;text-align:start;border:none;
        border-radius:7px;background:transparent;color:inherit;font:inherit;cursor:pointer;
        white-space:nowrap;overflow:hidden;text-overflow:ellipsis;`;
      button.dir = "auto";
      button.textContent = page.title?.trim() || page.url;
      button.title = page.url;
      button.onmouseenter = () => { button.style.background = "color-mix(in srgb,currentColor 10%,transparent)"; };
      button.onmouseleave = () => { button.style.background = "transparent"; };
      button.onclick = () => {
        close();
        anchor.focus();
        select(page.id);
      };
      menu.append(button);
    }
    status.remove();
    menu.querySelector("button")?.focus();
  }).catch(cause => {
    status.textContent = typeof labels.error === "function" ? labels.error(cause) : labels.error;
  });
  return close;
}
