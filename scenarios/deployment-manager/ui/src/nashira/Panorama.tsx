import { useLayoutEffect, useRef } from "react";
import { layout, panorama } from "./illustration";
import type { summarize } from "./storefront";

export function Panorama({
  items,
  phone,
  visit,
}: {
  items: ReturnType<typeof summarize>[];
  phone: boolean;
  visit: (id: string, app: string) => void;
}) {
  const places = layout(items.map((i) => i.shop));
  const width = places.reduce((w, p) => w + p.building.w + 24, 70);
  const scroll = useRef<HTMLDivElement>(null);
  const inner = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const box = scroll.current,
      canvas = inner.current;
    if (!box || !canvas) return;
    const size = () => {
      const scale = Math.max(
        0.5,
        Math.min(
          Math.max(box.clientWidth / width, phone ? 0.82 : 0.7),
          (box.clientHeight - 62) / 454,
        ),
      );
      canvas.style.width = `${width * scale}px`;
      box.style.setProperty("--wk", `${42 * scale}px`);
    };
    size();
    const observer = new ResizeObserver(size);
    observer.observe(box);
    return () => observer.disconnect();
  }, [width, phone]);
  return (
    <div className="st-scroll" ref={scroll}>
      <div className="st-in" ref={inner}>
        <div
          dangerouslySetInnerHTML={{
            __html: panorama(
              places,
              items.map((i) => i.front),
              width,
            ),
          }}
        />
        {places.map(({ left, building }, i) => {
          const item = items[i];
          return (
            item && (
              <button
                key={item.shop.id}
                className="spot"
                data-testid="shop-door"
                aria-label={
                  item.shop.name +
                  " " +
                  item.label +
                  (item.untried ? " · No shopper walk" : "")
                }
                style={{
                  left: `${((left - 6) / width) * 100}%`,
                  width: `${((building.w + 12) / width) * 100}%`,
                }}
                onClick={() => visit(item.shop.id, item.app)}
              >
                <b>{item.shop.name}</b>
                <em className={"chip " + (item.untried ? "bad" : item.tone)}>
                  {item.untried ? "No walk" : item.label}
                </em>
              </button>
            )
          );
        })}
      </div>
    </div>
  );
}
