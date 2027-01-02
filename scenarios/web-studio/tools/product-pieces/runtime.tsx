import { Component, createElement, type ComponentType, type ReactNode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { flushSync } from "react-dom";
import { scopeSelectors } from "./scope-css.mjs";

type Props = Record<string, unknown>;
declare const __pieceBase: string;

/** A piece that fails must not take the page with it. The host keeps its own fallback content. */
class Guard extends Component<{ children: ReactNode; onFail: (e: unknown) => void }> {
  state = { failed: false };
  static getDerivedStateFromError() { return { failed: true }; }
  componentDidCatch(error: unknown) { this.props.onFail(error); }
  render() { return this.state.failed ? null : this.props.children; }
}

/** Library sheets speak to a page. Inside a piece the page is `.piece-page`. */
function copySheet(style: HTMLStyleElement) {
  const copy = document.createElement("style");
  copy.dataset.rclSheet = style.dataset.rclSheet;
  copy.textContent = scopeSelectors(style.textContent ?? "");
  return copy;
}

export function register(name: string, pieces: Record<string, ComponentType<Props>>) {
  const all = ((globalThis as Record<string, unknown>).Pieces ??= {}) as Record<string, unknown>;
  const fonts = document.createElement("link");
  fonts.rel = "stylesheet";
  fonts.href = `${__pieceBase}${name}.fonts.css`;
  document.head.append(fonts);

  all[name] = {
    names: Object.keys(pieces),
    /**
     * Mount one piece in `host`. `page` sets what the product normally keeps on <html>:
     * `{ class: "dark", "data-world": "orbit" }`.
     */
    mount(host: HTMLElement, piece: string, initial: Props = {}, attributes: Record<string, string> = {}) {
      const Piece = pieces[piece];
      if (!Piece) throw new Error(`${name} has no piece named ${piece}`);
      const shadow = host.shadowRoot ?? host.attachShadow({ mode: "open" });
      const sheet = document.createElement("link");
      sheet.rel = "stylesheet";
      sheet.href = `${__pieceBase}${name}.css`;
      const base = document.createElement("style");
      base.textContent = ":host{display:block;container:piece/inline-size}.piece-page{background:none!important;min-height:0!important;height:auto!important;margin:0!important;position:static!important;overflow:visible!important;width:auto!important}";
      const page = document.createElement("div");
      const dress = (next: Record<string, string>) => { for (const [key, value] of Object.entries(next)) page.setAttribute(key, key === "class" ? `piece-page ${value}` : value); };
      page.className = "piece-page";
      dress(attributes);
      page.style.visibility = "hidden";
      shadow.replaceChildren(sheet, base, page);
      // Shared library components add their sheets to the document head. Bring them in, before the product's own.
      const carry = () => {
        for (const style of document.head.querySelectorAll<HTMLStyleElement>("style[data-rcl-sheet]")) {
          if (!shadow.querySelector(`style[data-rcl-sheet="${style.dataset.rclSheet ?? ""}"]`)) shadow.insertBefore(copySheet(style), sheet);
        }
      };
      const heads = new MutationObserver(carry);
      heads.observe(document.head, { childList: true });
      const root: Root = createRoot(page);
      let props = initial;
      const draw = () => root.render(createElement(Guard, { onFail: e => { host.dataset.pieceFailed = String(e).slice(0, 200); console.error(e); } }, createElement(Piece, { ...props, host })));
      flushSync(draw);
      carry();
      const ready = new Promise<void>(done => {
        sheet.onload = sheet.onerror = () => { page.style.visibility = ""; host.dataset.pieceReady = piece; done(); };
      });
      return {
        ready,
        update(next: Props) { props = { ...props, ...next }; draw(); },
        dress,
        unmount() { heads.disconnect(); root.unmount(); shadow.replaceChildren(); },
      };
    },
  };
}
