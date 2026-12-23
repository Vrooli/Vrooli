import { attachViewport, previewTouchScript, screenById, syncViewportControls, viewportControlsHtml } from './preview-viewport.js';

const params = new URLSearchParams(location.search);
const path = params.get('path') || '';
const byId = id => document.getElementById(id);
const frame = byId('frame'), panel = byId('state'), controls = byId('controls');
const message = (title, detail) => { byId('stateTitle').textContent = title; byId('stateDetail').textContent = detail; };

byId('pathLabel').textContent = path || 'No entry path';
if (!path) {
  message('No preview path', 'Open a preview from a version in Web Studio.');
} else {
  document.title = `${params.get('title') || 'Preview'} · Web Studio`;
  const state = { screen: screenById(params.get('screen')).id, zoom: 'fit', tall: params.get('tall') === '1' };
  controls.innerHTML = viewportControlsHtml(state);
  const viewport = attachViewport({ frame, box: byId('box'), stage: byId('stage'), state, onChange: view => syncViewportControls(controls, view) });
  const change = (name, value) => {
    if (!viewport.control(name, value)) return;
    // A reload or a shared link opens at the same size.
    const next = new URL(location.href);
    next.searchParams.set('screen', state.screen);
    if (state.tall) next.searchParams.set('tall', '1'); else next.searchParams.delete('tall');
    history.replaceState(null, '', next);
  };
  controls.addEventListener('click', event => { const button = event.target.closest('button[data-viewport]'); if (button) change(button.dataset.viewport); });
  controls.addEventListener('change', event => change('screen', event.target.value));
  fetch(path, { cache: 'no-store' }).then(response => {
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
    return response.text();
  }).then(html => {
    frame.addEventListener('load', () => { panel.hidden = true; }, { once: true });
    frame.srcdoc = window.WebStudioPreview.documentHtml(previewTouchScript() + html, path);
  }).catch(error => message('Preview could not be loaded', error?.message || String(error)));
}
