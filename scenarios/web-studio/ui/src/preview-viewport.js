/// <reference types="vite/client" />
/**
 * Shows a preview at a chosen screen size and scales the picture to the space available, so a phone
 * can show the desktop page. The document always gets the true width and height; only its image is scaled.
 * The child half of the touch protocol is the one Web Console's file viewer uses.
 */
import pinchRuntime from '../../../../packages/file-viewer/src/preview/htmlPreviewPinchRuntime.js?raw';

export const SCREENS = [
  { id: 'fit', label: 'This screen', width: 0, height: 0 },
  { id: 'phone', label: 'Phone', width: 390, height: 844 },
  { id: 'tablet', label: 'Tablet', width: 820, height: 1180 },
  { id: 'laptop', label: 'Laptop', width: 1280, height: 800 },
  { id: 'desktop', label: 'Desktop', width: 1440, height: 900 },
  { id: 'wide', label: 'Large desktop', width: 1920, height: 1080 },
];
export const ZOOM_STEPS = [0.1, 0.25, 0.33, 0.5, 0.67, 0.75, 1, 1.25, 1.5, 2, 3];
const MAX_ZOOM = 4;

export const screenById = id => SCREENS.find(screen => screen.id === id) || SCREENS[0];

/** Keep the authored viewport intact. Width fitting can leave a vertical scroll range.
 * Tall is independent and explicitly extends the document itself on a deep panel. */
export function measureViewport({ screen, zoom, tall, stageWidth, stageHeight, compact = false }) {
  if (!screen.width) {
    const scale = typeof zoom === 'number' ? zoom : 1;
    return { width: stageWidth, height: stageHeight, scale, fit: 1 };
  }
  const byWidth = Math.min(1, stageWidth / screen.width);
  const byPanel = Math.min(byWidth, stageHeight / screen.height);
  const preferWidth = tall || (compact && screen.width >= 1024);
  const widthFit = zoom === 'width' || (zoom !== 'panel' && preferWidth);
  const fit = widthFit ? byWidth : byPanel;
  const scale = typeof zoom === 'number' ? zoom : fit;
  return { width: screen.width, height: tall ? Math.max(screen.height, Math.round(stageHeight / byWidth)) : screen.height, scale, fit, byPanel, widthFit, preferWidth };
}

export function nextZoom(scale, direction) {
  return direction > 0
    ? ZOOM_STEPS.find(step => step > scale + 0.005)
    : [...ZOOM_STEPS].reverse().find(step => step < scale - 0.005);
}

/** Script a preview document needs so its touches can zoom and pan the picture. */
export const previewTouchScript = () => `<script type="module" data-ws-touch>${pinchRuntime}\ninstallHtmlPreviewPinch(window, true);</script>`;

/** Toolbar markup, shared by the review canvas and the full-window preview. */
export function viewportControlsHtml({ screen, zoom, tall }, disabled = false, options = '') {
  const off = disabled ? 'disabled' : '';
  return `<div class="viewport-controls" role="group" aria-label="Preview size">
    <label class="vp-select"><span class="vp-name" aria-hidden="true">${screenById(screen).label}</span><select data-viewport="screen" aria-label="Screen size" ${off}>
      ${SCREENS.map(s => `<option value="${s.id}" ${s.id === screen ? 'selected' : ''}>${s.label}${s.width ? ` · ${s.width} × ${s.height}` : ''}</option>`).join('')}
    </select></label>
    ${options ? '<div class="review-options" id="previewOptions" aria-label="Preview options">' : ''}
    <button type="button" class="vp-btn vp-tall" data-viewport="tall" aria-pressed="${Boolean(tall)}" title="Use the full height of this panel" ${off}>Tall<span class="compact-only">&nbsp;viewport</span></button>
    ${options ? `${options}</div>` : ''}
    <span class="vp-zoom">
      <button type="button" class="vp-btn" data-viewport="out" aria-label="Zoom out" ${off}>−</button>
      <button type="button" class="vp-btn vp-level" data-viewport="fit" aria-label="Fit to panel" title="Fit to panel" ${off}>${typeof zoom === 'number' ? `${Math.round(zoom * 100)}%` : 'Fit'}</button>
      <button type="button" class="vp-btn" data-viewport="in" aria-label="Zoom in" ${off}>+</button>
    </span></div>`;
}

const number = value => typeof value === 'number' && Number.isFinite(value) && Math.abs(value) < 1e8;

/**
 * Lay `frame` out inside `box`, which scrolls inside `stage`. `overlay` covers the page and scales with it.
 * `state` holds { screen, zoom, tall } and is written when a gesture changes the zoom.
 */
export function attachViewport({ frame, box, stage, overlay, state, onChange = _view => {} }) {
  let last = null, touch = null, pan = null;
  const compact = matchMedia('(max-width: 1024px)');
  const post = message => frame.contentWindow?.postMessage({ type: 'fv-html-inspection', ...message }, '*');
  const space = () => {
    const style = getComputedStyle(stage);
    return { stageWidth: stage.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight), stageHeight: stage.clientHeight - parseFloat(style.paddingTop) - parseFloat(style.paddingBottom) };
  };
  const canPan = () => Boolean(last && (last.width * last.scale > last.stageWidth + 1 || last.height * last.scale > last.stageHeight + 1));
  function apply(anchor) {
    const room = space();
    if (room.stageWidth < 2 || room.stageHeight < 2) return;
    const next = { ...measureViewport({ screen: screenById(state.screen), zoom: state.zoom, tall: state.tall, compact: compact.matches, ...room }), ...room };
    const before = box.getBoundingClientRect();
    box.style.width = `${next.width * next.scale}px`;
    box.style.height = `${next.height * next.scale}px`;
    for (const layer of [frame, overlay]) {
      if (!layer) continue;
      layer.style.width = `${next.width}px`;
      layer.style.height = `${next.height}px`;
      layer.style.transformOrigin = '0 0';
      layer.style.transform = next.scale === 1 ? 'none' : `scale(${next.scale})`;
    }
    if (anchor && last) {
      // Keep the point under the fingers where it was.
      const after = box.getBoundingClientRect();
      stage.scrollLeft += after.left + anchor.localX * next.scale - (before.left + anchor.localX * last.scale) - (anchor.dx || 0);
      stage.scrollTop += after.top + anchor.localY * next.scale - (before.top + anchor.localY * last.scale) - (anchor.dy || 0);
    }
    last = next;
    stage.dataset.scaled = String(next.scale !== 1);
    post({ pan: canPan() });
    onChange({ ...next, screen: state.screen, zoom: state.zoom, tall: state.tall });
  }
  function gestureZoom(value) {
    const min = last.byPanel ?? last.fit;
    if (value <= min * 1.01) return last.preferWidth ? 'panel' : 'fit';
    return Math.min(MAX_ZOOM, value);
  }
  function onMessage(event) {
    let data = event.data;
    if (event.source !== frame.contentWindow || !data || data.type !== 'fv-html-gesture' || !last) return;
    if (data.kind === 'ready') return post({ pan: canPan() });
    if (data.kind === 'end' || data.kind === 'cancel') { touch = pan = null; return; }
    if (data.kind === 'wheel' && number(data.delta) && number(data.localX) && number(data.localY)) {
      state.zoom = gestureZoom(last.scale * Math.exp(-Math.max(-500, Math.min(500, data.delta)) * .01));
      return apply({ localX: data.localX, localY: data.localY });
    }
    if (!number(data.x) || !number(data.y)) return;
    // Opaque frames can mask or translate screen touches. Convert the frame points
    // to the host viewport before subtracting, as the frame itself moves under the fingers.
    if (data.client) {
      const bounds = frame.getBoundingClientRect();
      data = { ...data, x: bounds.left + data.x * last.scale, y: bounds.top + data.y * last.scale,
        distance: number(data.distance) ? data.distance * last.scale : undefined };
    }
    if (data.kind === 'pinch-start' && number(data.localX) && number(data.localY) && number(data.distance) && data.distance > 0) {
      touch = { distance: data.distance, scale: last.scale, x: data.x, y: data.y, localX: data.localX, localY: data.localY };
      pan = null;
    } else if (data.kind === 'pinch-move' && touch && number(data.distance) && data.distance > 0) {
      state.zoom = gestureZoom(touch.scale * data.distance / touch.distance);
      apply({ localX: touch.localX, localY: touch.localY, dx: data.x - touch.x, dy: data.y - touch.y });
      touch.x = data.x; touch.y = data.y;
    } else if (data.kind === 'pan-start') {
      pan = { x: data.x, y: data.y };
    } else if (data.kind === 'pan-move' && pan) {
      const left = stage.scrollLeft, top = stage.scrollTop, dx = pan.x - data.x, dy = pan.y - data.y;
      stage.scrollLeft += dx; stage.scrollTop += dy;
      // Past the edge of the picture, the same drag scrolls the page itself.
      post({ scrollX: (dx - (stage.scrollLeft - left)) / last.scale, scrollY: (dy - (stage.scrollTop - top)) / last.scale });
      pan = { x: data.x, y: data.y };
    }
  }
  const observer = new ResizeObserver(() => { const room = space(); if (!last || Math.abs(room.stageWidth - last.stageWidth) > 1 || Math.abs(room.stageHeight - last.stageHeight) > 1) apply(); });
  observer.observe(stage);
  window.addEventListener('message', onMessage);
  apply();
  return {
    apply,
    /** Handle a click or change on the shared controls. Returns true when it did something. */
    control(name, value) {
      let anchor;
      if (name === 'screen') { state.screen = screenById(value).id; state.zoom = 'fit'; }
      else if (name === 'tall') state.tall = !state.tall;
      else if (name === 'fit' || name === 'width' || name === 'panel') state.zoom = name;
      else if (name === 'in' || name === 'out') {
        const step = nextZoom(last ? last.scale : 1, name === 'in' ? 1 : -1);
        if (step === undefined) return false;
        // Zoom buttons keep the middle of the visible area in view, just as pinch keeps its midpoint.
        if (last) {
          const bounds = stage.getBoundingClientRect(), origin = box.getBoundingClientRect();
          anchor = { localX: (bounds.left + bounds.width / 2 - origin.left) / last.scale,
            localY: (bounds.top + bounds.height / 2 - origin.top) / last.scale };
        }
        state.zoom = step;
      } else return false;
      apply(anchor);
      return true;
    },
    dispose() { observer.disconnect(); window.removeEventListener('message', onMessage); },
  };
}

/** Refresh control labels after a change made by a gesture. */
export function syncViewportControls(root, view) {
  const level = root.querySelector('[data-viewport="fit"]');
  if (level) {
    level.textContent = view.zoom === 'fit' && view.scale === 1 ? 'Fit' : `${Math.round(view.scale * 100)}%`;
    const label = view.preferWidth ? 'Fit to width' : 'Fit to panel';
    level.title = label;
    level.setAttribute('aria-label', label);
  }
  const name = root.querySelector('.vp-name');
  if (name) name.textContent = screenById(view.screen).label;
  for (const button of root.querySelectorAll('[data-viewport="width"], [data-viewport="panel"]')) {
    button.hidden = view.screen === 'fit';
    button.setAttribute('aria-pressed', String(typeof view.zoom !== 'number' && (button.dataset.viewport === 'width') === view.widthFit));
  }
  const tall = root.querySelector('[data-viewport="tall"]');
  if (tall) { tall.setAttribute('aria-pressed', String(Boolean(view.tall))); tall.hidden = view.screen === 'fit'; }
  const select = root.querySelector('[data-viewport="screen"]');
  if (select && select.value !== view.screen) select.value = view.screen;
}
