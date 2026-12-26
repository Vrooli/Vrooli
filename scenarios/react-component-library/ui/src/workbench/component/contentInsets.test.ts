import { afterEach, describe, expect, it } from "vitest";

import { contentInsets } from "./contentInsets";

/** A host of 800px with children at the given screen rects; jsdom has no layout, so the rects are the layout. */
function page(
  children: Array<{ top: number; bottom: number; position?: string; width?: number }>,
  options: { scrollHeight?: number; scrollTop?: number } = {},
) {
  const host = document.createElement("div");
  const root = document.createElement("div");
  host.appendChild(root);
  document.body.appendChild(host);
  host.getBoundingClientRect = () => ({ top: 0, bottom: 800 }) as DOMRect;
  Object.defineProperty(host, "scrollHeight", { value: options.scrollHeight ?? 800 });
  host.scrollTop = options.scrollTop ?? 0;
  for (const child of children) {
    const element = document.createElement("div");
    element.style.position = child.position ?? "static";
    element.getBoundingClientRect = () =>
      ({
        top: child.top,
        bottom: child.bottom,
        width: child.width ?? 100,
        height: child.bottom - child.top,
      }) as DOMRect;
    root.appendChild(element);
  }
  return { host, root };
}

describe("contentInsets", () => {
  afterEach(() => {
    document.body.replaceChildren();
  });

  const identity = (value: number) => value;

  it("measures from where content paints, not from the padding the frame applies", () => {
    // The last block ends 10px above the end of the page: less than a 22px safe bottom.
    const { host, root } = page([{ top: 54, bottom: 790 }]);
    expect(contentInsets(host, root, identity, 800)).toEqual({ top: 54, bottom: 10 });
  });

  it("reads a page that clears both edges as clearing them", () => {
    const { host, root } = page([{ top: 60, bottom: 760 }]);
    expect(contentInsets(host, root, identity, 800)).toEqual({ top: 60, bottom: 40 });
  });

  it("measures a pinned bar against the visible bottom, where the home indicator is", () => {
    const { host, root } = page(
      [
        { top: 60, bottom: 500 },
        { top: 740, bottom: 800, position: "fixed" },
      ],
      { scrollHeight: 1600 },
    );
    expect(contentInsets(host, root, identity, 800)).toEqual({ top: 60, bottom: 0 });
  });

  it("measures scrolled content against the end of the page, not the viewport", () => {
    const { host, root } = page([{ top: -840, bottom: -20 }], {
      scrollHeight: 1000,
      scrollTop: 900,
    });
    expect(contentInsets(host, root, identity, 800)).toEqual({ top: 60, bottom: 120 });
  });

  it("brings a scaled preview back to page pixels", () => {
    const { host, root } = page([{ top: 27, bottom: 395 }], { scrollHeight: 800 });
    expect(contentInsets(host, root, (value) => value * 2, 800)).toEqual({ top: 54, bottom: 10 });
  });

  it("ignores what does not paint, and reports nothing when nothing does", () => {
    const { host, root } = page([
      { top: 0, bottom: 0 },
      { top: 10, bottom: 50, width: 0 },
    ]);
    expect(contentInsets(host, root, identity, 800)).toBeNull();
  });
});
