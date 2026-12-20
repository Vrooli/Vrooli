/* Shared sandboxed HTML preview document builder (mirrors Web Console file-viewer). */
(function () {
  'use strict';
  function escAttr(value) {
    return String(value).replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
  }
  function documentHtml(html, path) {
    const url = new URL(path, window.location.href);
    const origin = url.origin;
    const policy = `default-src 'none'; script-src 'unsafe-inline' 'wasm-unsafe-eval' ${origin}; style-src 'unsafe-inline' ${origin}; img-src ${origin} data: blob:; font-src ${origin} data:; media-src ${origin} data: blob:; base-uri ${origin}; connect-src 'none'; form-action 'none'; frame-src ${origin}; object-src 'none'`;
    return `<!doctype html><meta http-equiv="Content-Security-Policy" content="${escAttr(policy)}"><base href="${escAttr(url.href)}"><meta name="referrer" content="no-referrer">${html}`;
  }
  window.WebStudioPreview = { documentHtml };
})();
