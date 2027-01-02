/** The layer over the canvas: the names, and the flat drawing when there is one. It never takes the pointer. */
import { FLOOR_HEIGHT } from './layout.js';
import { clearBottom } from './scene/camera.js';
import type { Tag } from './scene/tags.js';
import type { Inset } from './types.js';

/** How far under its point a `down` name is drawn. */
const DROP = 6;
/** Between rows of names: room for the slight tilt of the floor they stand on. */
const ROW_GAP = 7;

const STYLE = `
.vhw-layer{position:absolute;overflow:hidden;pointer-events:none;contain:strict}
.vhw-flat,.vhw-names{position:absolute;inset:0;width:100%;height:100%}
.vhw-tag{position:absolute;left:0;top:0;white-space:nowrap;line-height:1.25;font-family:inherit;font-weight:600;font-size:15px;color:#241D40;background:#fff;border-radius:12px;padding:7px 13px 8px;box-shadow:0 8px 26px #0b063455;transform:translate(-50%,-100%) translateY(-9px)}
.vhw-tag::after{content:'';position:absolute;left:50%;bottom:-6px;width:14px;height:14px;margin-left:-7px;background:inherit;border-radius:2px;transform:rotate(45deg)}
.vhw-tag.vhw-asleep{background:#ffffffd0}
.vhw-tag.vhw-note{text-align:center}
.vhw-tag.vhw-note span{display:block;font-weight:400;font-size:13px}
.vhw-tag.vhw-cap,.vhw-tag.vhw-down{color:#fff;box-shadow:none;transform:translate(-50%,0);max-width:150px;overflow:hidden;text-overflow:ellipsis}
.vhw-tag.vhw-cap{background:#17132Fdd;padding:2px 9px 3px;font-size:14px;border-radius:8px}
.vhw-tag.vhw-down{background:none;padding:4px;font-size:14px;transform:translate(-50%,${DROP}px)}
.vhw-tag.vhw-cap::after,.vhw-tag.vhw-down::after{display:none}
.vhw-narrow .vhw-tag{font-size:13.5px;padding:5px 10px 6px}
.vhw-narrow .vhw-tag.vhw-cap{font-size:12px;padding:1px 6px 2px;max-width:92px}
.vhw-narrow .vhw-tag.vhw-down{font-size:11px;padding:1px}
.vhw-narrow .vhw-tag.vhw-note span{display:none}
.vhw-flat .bob{animation:vhw-bob 2.8s ease-in-out infinite}
.vhw-flat .tap{animation:vhw-bob .32s ease-in-out infinite}
.vhw-flat .wave{animation:vhw-wave 1.1s ease-in-out infinite;transform-box:fill-box;transform-origin:0 100%}
.vhw-flat .code *{animation:vhw-code 2.4s infinite;transform-box:fill-box;transform-origin:0 0}
.vhw-flat .wavebar *{animation:vhw-bar .9s ease-in-out infinite alternate;transform-box:fill-box;transform-origin:center}
.vhw-flat .steam{animation:vhw-steam 2.4s ease-in-out infinite}
.vhw-flat .fire{animation:vhw-fire 1.7s ease-in-out infinite}
.vhw-flat .spin{animation:vhw-turn 6s linear infinite;transform-box:fill-box;transform-origin:center}
.vhw-flat .pulse{animation:vhw-pulse 2.4s ease-in-out infinite}
.vhw-flat.vhw-still *{animation:none!important}
.vhw-flat.vhw-paused *{animation-play-state:paused!important}
@keyframes vhw-bob{50%{transform:translateY(-1.5px)}}
@keyframes vhw-wave{50%{transform:rotate(16deg)}}
@keyframes vhw-code{0%{transform:scaleX(0)}30%,100%{transform:none}}
@keyframes vhw-bar{from{transform:scaleY(.35)}}
@keyframes vhw-steam{0%{opacity:0;transform:translateY(3px)}50%{opacity:.8}100%{opacity:0;transform:translateY(-7px)}}
@keyframes vhw-fire{50%{fill:#FF8A4C}}
@keyframes vhw-turn{to{transform:rotate(360deg)}}
@keyframes vhw-pulse{50%{opacity:.45}}
`;

export interface Overlay {
  layer: HTMLElement;
  /** Lie exactly over the canvas. */
  fit(): void;
  /** Hang the names where `project` says their things are. */
  names(tags: readonly Tag[], project: (x: number, y: number, z: number) => [number, number], panel: Inset): void;
  dispose(): void;
}

/** Names take the page's own font. `refit` is called when a font arrives, to hang them again. */
export function createOverlay(canvas: HTMLCanvasElement, refit: () => void): Overlay {
  const doc = canvas.ownerDocument;
  const layer = doc.createElement('div');
  layer.className = 'vhw-layer';
  const style = doc.createElement('style');
  style.textContent = STYLE;
  const names = doc.createElement('div');
  names.className = 'vhw-names';
  layer.append(style, names);
  canvas.after(layer);
  const shown = new Map<string, { el: HTMLElement; size?: [number, number] }>();
  // A name measured before its font arrived has the wrong size.
  const fonts = doc.fonts as FontFaceSet | undefined;
  let gone = false;
  const measureAgain = () => {
    if (gone) return;
    for (const item of shown.values()) item.size = undefined;
    refit();
  };
  fonts?.addEventListener('loadingdone', measureAgain);
  void fonts?.ready.then(measureAgain);
  return {
    layer,
    fit() {
      layer.style.left = `${canvas.offsetLeft}px`;
      layer.style.top = `${canvas.offsetTop}px`;
      layer.style.width = `${canvas.clientWidth}px`;
      layer.style.height = `${canvas.clientHeight}px`;
      layer.classList.toggle('vhw-narrow', canvas.clientWidth < 700);
    },
    names(tags, project, panel) {
      const keep = new Set(tags.map((t) => t.key));
      for (const [key, item] of shown) {
        if (keep.has(key)) continue;
        item.el.remove();
        shown.delete(key);
      }
      const width = canvas.clientWidth;
      const height = canvas.clientHeight;
      const narrow = width < 700;
      const left = narrow ? 0 : panel.left > 0 ? panel.left + 8 : 0;
      const bottom = clearBottom(width, height, panel);
      const done: [number, number, number, number][] = [];
      for (const tag of tags) {
        let item = shown.get(tag.key);
        if (!item) {
          item = { el: doc.createElement('div') };
          shown.set(tag.key, item);
          names.append(item.el);
        }
        const el = item.el;
        const look = `vhw-tag vhw-${tag.look}`;
        if (el.className !== look || el.textContent !== tag.text + (tag.line ?? '')) {
          el.className = look;
          el.textContent = tag.text;
          if (tag.line) el.appendChild(doc.createElement('span')).textContent = tag.line;
          if (tag.look === 'note') el.setAttribute('aria-hidden', 'true');
          item.size = undefined;
        }
        el.style.visibility = '';
        const [px, at] = project(tag.x, tag.y, tag.z);
        const size = item.size ?? [el.offsetWidth, el.offsetHeight];
        if (fonts?.status !== 'loading') item.size = size;
        const [w, t] = size;
        const py = at + (tag.row ?? 0) * (t + ROW_GAP);
        const x = Math.max(left + w / 2 + 4, Math.min(width - w / 2 - 6, px));
        let y = py;
        if (tag.look === 'cap') {
          // Under its room, or not at all when the room is out of view.
          if (px < left + 50 || px > width - 50 || py < 84 || py > bottom - 26) el.style.visibility = 'hidden';
        } else {
          // Move up or down until no name covers another; a name that cannot find room stays hidden.
          const low = tag.look === 'down';
          const top = (v: number) => (low ? v + DROP : v - t - 10);
          const free = (v: number) => !done.some((q) => Math.abs(q[0] - x) < (q[2] + w) / 2 + 4 && top(v) < q[1] + q[3] + 3 && top(v) + t > q[1] - 3);
          const floor = t + (narrow ? 62 : 78);
          y = low ? Math.min(y, bottom - t - DROP) : Math.max(y, floor);
          const first = y;
          for (let i = 1; !free(y) && i < 9; i++) {
            const step = (((i + 1) >> 1) * (t + 5) * (i % 2 ? -1 : 1) * (low ? -1 : 1)) / 2;
            const next = first + step;
            if (free(next) && (low ? next + DROP + t <= bottom : next <= bottom && next >= floor)) {
              y = next;
              break;
            }
          }
          // A note points at one place: when that is behind the card or off the picture, say nothing.
          const lost = tag.look === 'note' && (px < left || px > width + 40 || at > bottom);
          if (!lost && free(y) && Math.abs(y - py) < Math.max(t * 1.4, FLOOR_HEIGHT / 2)) done.push([x, top(y), w, t]);
          else el.style.visibility = 'hidden';
        }
        el.style.left = `${x}px`;
        el.style.top = `${y}px`;
      }
    },
    dispose() {
      gone = true;
      fonts?.removeEventListener('loadingdone', measureAgain);
      layer.remove();
      shown.clear();
    },
  };
}
