/* Shared sandboxed HTML preview document builder (mirrors Web Console file-viewer). */
(function () {
  'use strict';
  function escAttr(value) {
    return String(value).replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
  }
  // The first marked planner shells repeated the page navigation and title.
  // Apply this only to their review toolbar so approved source stays intact.
  const reviewLayout = `<style>
    [data-ws-region="topbar"] {
      flex-wrap: nowrap !important; white-space: nowrap; overflow-x: auto;
      max-width: 100%; min-width: 0; scrollbar-width: thin; box-sizing: border-box;
    }
    [data-ws-region="topbar"] > * { flex-shrink: 0; }
    #pchrome[data-ws-region="topbar"] > :is(.pc-id,.ptitle,.pc-tabs,.seg:has(> [data-go]),.sp) { display:none !important; }
    #pchrome[data-ws-region="topbar"] :is(.pc-ctl,.pc-seg,.seg,.pc-f) {
      flex: none !important; flex-wrap: nowrap !important; max-width: none !important;
    }
    #pchrome[data-ws-region="topbar"] button { white-space:nowrap; }
  </style>`;
  // In an offset or scaled sandbox the synthesized mouse click can be missing
  // or a whole toolbar above the touch. Keep the actual short tap, once.
  // Runs inside the isolated document, including the mirrored review rails.
  function bindTaps() {
    let tap;
    const control = node => node?.closest?.('button, summary');
    document.addEventListener('touchstart', event => {
      const target = control(event.target);
      tap = target && event.touches.length === 1
        ? { target, start: event.touches[0], time: event.timeStamp } : null;
    }, { passive: true });
    const moved = (start, end) => !end || start.identifier !== end.identifier ||
      Math.hypot(end.clientX - start.clientX, end.clientY - start.clientY) > 8;
    document.addEventListener('touchmove', event => {
      if (tap && (event.touches.length !== 1 || moved(tap.start, event.touches[0]))) tap = null;
    }, { passive: true });
    document.addEventListener('touchcancel', () => { tap = null; }, { passive: true });
    document.addEventListener('touchend', event => {
      const current = tap;
      tap = null;
      if (!current || event.defaultPrevented || !event.cancelable || event.touches.length ||
          event.timeStamp - current.time > 600) return;
      const end = event.changedTouches[0];
      if (moved(current.start, end) ||
          control(document.elementFromPoint(end.clientX, end.clientY)) !== current.target) return;
      event.preventDefault();
      current.target.click();
    }, { passive: false });
  }
  function documentHtml(html, path) {
    const url = new URL(path, window.location.href);
    const origin = url.origin;
    const policy = `default-src 'none'; script-src 'unsafe-inline' 'wasm-unsafe-eval' ${origin}; style-src 'unsafe-inline' ${origin}; img-src ${origin} data: blob:; font-src ${origin} data:; media-src ${origin} data: blob:; base-uri ${origin}; connect-src 'none'; form-action 'none'; frame-src ${origin}; object-src 'none'`;
    return `<!doctype html><meta http-equiv="Content-Security-Policy" content="${escAttr(policy)}"><base href="${escAttr(url.href)}"><meta name="referrer" content="no-referrer">${reviewLayout}${html}<script>(${bindTaps})();</script>`;
  }
  window.WebStudioPreview = { documentHtml };
})();
