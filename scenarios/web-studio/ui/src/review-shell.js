// The author document owns all state and listeners. Each rail frame gets a private
// channel to that document. Studio never parses or mounts proposal HTML in its DOM.
window.WebStudioShell = (() => {
  function source() {
    const channels = new Map();
    const region = name => Array.from(document.querySelectorAll('[data-ws-region]'))
      .find(el => el.dataset.wsRegion.trim().toLowerCase() === name);
    // Keep annotation coordinates stable even while Feedback replaces the controls.
    document.documentElement.setAttribute('data-ws-docked', '');
    let pending = false;
    function schedule() {
      if (pending || !channels.size) return;
      pending = true;
      // Mobile hides the preview while the rail is open. Hidden frames suspend rAF.
      setTimeout(() => {
        pending = false;
        const styles = Array.from(document.querySelectorAll('style,link[rel="stylesheet"]'), el => el.outerHTML).join('');
        for (const [name, client] of channels) {
          const el = region(name);
          const html = el?.outerHTML || '';
          const fields = Array.from(el?.querySelectorAll('input,select,textarea') || [],
            f => [f.type === 'password' || f.type === 'file' ? '' : f.value, f.checked]);
          const snapshot = JSON.stringify([styles, html, fields]);
          if (client.last !== snapshot) {
            client.last = snapshot;
            client.port.postMessage({ styles, html, fields });
          }
        }
      });
    }
    new MutationObserver(schedule).observe(document, { subtree:true, childList:true, attributes:true, characterData:true });
    for (const type of ['input','change']) document.addEventListener(type, schedule, true);
    addEventListener('message', event => {
      if (event.source !== parent || event.data?.type !== 'ws:connect') return;
      const name = event.data.name;
      const port = event.ports[0];
      if (!port) {
        channels.forEach(client => client.port.close());
        channels.clear();
        return;
      }
      channels.get(name)?.port.close();
      channels.set(name, {port});
      port.onmessage = ({data}) => {
        let el = region(name);
        for (const i of data.path) el = el?.children[i];
        if (!el) return;
        if (data.type === 'click') {
          if (el.click) el.click();
          else el.dispatchEvent(new MouseEvent('click', { bubbles:true, cancelable:true }));
        }
        else if (data.type === 'input' || data.type === 'change') {
          if (el.type === 'checkbox' || el.type === 'radio') el.checked = data.checked;
          else if (el.type !== 'file') el.value = data.value;
          el.dispatchEvent(new Event(data.type, { bubbles:true }));
        }
        schedule();
      };
      schedule();
    });
  }

  function mirror() {
    document.documentElement.setAttribute('data-ws-mirror', '');
    const root = document.querySelector('#region');
    const styles = document.querySelector('#styles');
    let port;
    addEventListener('message', event => {
      if (event.source !== parent || event.data?.type !== 'ws:connect') return;
      port?.close();
      port = event.ports[0];
      let lastHTML, lastStyles;
      port.onmessage = ({data}) => {
        if (lastStyles !== data.styles) styles.innerHTML = lastStyles = data.styles;
        if (lastHTML !== data.html) {
          const active = document.activeElement;
          const focus = Array.from(root.querySelectorAll('*')).indexOf(active);
          root.innerHTML = lastHTML = data.html;
          if (!lastHTML) root.innerHTML = '<p>This layer is unavailable in the current view.</p>';
          parent.postMessage({type:'ws:height',height:root.offsetHeight}, '*');
          if (focus >= 0) root.querySelectorAll('*')[focus]?.focus?.({preventScroll:true});
        }
        root.querySelectorAll('input,select,textarea').forEach((el,i) => {
          const field = data.fields[i];
          if (!field || el.type === 'file' || el.type === 'password') return;
          if (el.value !== field[0]) el.value = field[0];
          el.checked = field[1];
        });
      };
    });
    // Some touch browsers deliver the tap to the sandbox without synthesizing
    // a click. Handle short button taps once and leave scrolling to the browser.
    let tap;
    root.addEventListener('touchstart', e => {
      tap = e.touches.length === 1 && e.target.closest('button') ? e.touches[0] : null;
    }, { passive:true });
    root.addEventListener('touchmove', e => {
      if (tap && Math.hypot(e.touches[0].clientX - tap.clientX, e.touches[0].clientY - tap.clientY) > 8) tap = null;
    }, { passive:true });
    root.addEventListener('touchcancel', () => { tap = null; });
    root.addEventListener('touchend', e => {
      const start = tap;
      tap = null;
      if (!start || !e.cancelable || start.identifier !== e.changedTouches[0].identifier) return;
      e.preventDefault();
      e.target.closest('button')?.click();
    }, { passive:false });
    for (const type of ['click','input','change']) root.addEventListener(type, event => {
      event.stopImmediatePropagation();
      if (type === 'click') {
        if (event.target.closest('input,select,textarea') ||
            (event.target.closest('label') && !event.target.closest('button'))) return;
        event.preventDefault();
      }
      const path = [];
      const target = event.target;
      for (let el = target; el !== root.firstElementChild; el = el.parentElement) {
        if (!el || el === root) return;
        path.unshift(Array.from(el.parentElement.children).indexOf(el));
      }
      port?.postMessage({type, path, value:target.value, checked:target.checked});
    }, true);
    new ResizeObserver(() => {
      if (root.firstElementChild) parent.postMessage({type:'ws:height', height:root.offsetHeight}, '*');
    }).observe(root);
  }

  const frames = () => Array.from(document.querySelectorAll('.version-ws iframe.shell-frame'));
  // Wait for both loads. A second connection during first interaction can drop a click.
  const ready = new WeakSet();
  function connect(frame) {
    const preview = document.querySelector('#previewFrame');
    if (!ready.has(preview) || !ready.has(frame) || !frame.isConnected) return;
    const channel = new MessageChannel();
    const message = {type:'ws:connect', name:frame.dataset.shellRegion};
    frame.contentWindow.postMessage(message, '*', [channel.port1]);
    preview.contentWindow.postMessage(message, '*', [channel.port2]);
  }
  function mount(path, css) {
    const list = frames();
    if (!list.length) document.querySelector('#previewFrame')?.contentWindow.postMessage({type:'ws:connect'}, '*');
    for (const frame of list) {
      if (frame.dataset.mirrorCss === css) continue;
      frame.dataset.mirrorCss = css;
      frame.classList.remove('measured');
      ready.delete(frame);
      frame.onload = () => {
        ready.add(frame);
        connect(frame);
      };
      frame.srcdoc = WebStudioPreview.documentHtml(
        `<div id="styles" hidden></div><style>${css}html[data-ws-mirror] body{display:block;height:auto;overflow:auto}#region{display:flow-root}</style><div id="region" role="group">Waiting for the live preview…</div><script>(${mirror})();</script>`, path);
    }
  }
  addEventListener('message', event => {
    if (event.data?.type !== 'ws:height' || !Number.isFinite(event.data.height)) return;
    const frame = frames().find(f => f.contentWindow === event.source);
    if (!frame || event.data.height <= 0) return;
    frame.style.height = Math.min(720, Math.max(48, event.data.height)) + 'px';
    // Let the sandbox reach its measured bounds before exposing controls.
    // Otherwise the first tap below the initial iframe height hits the frame itself.
    requestAnimationFrame(() => requestAnimationFrame(() => {
      if (frame.isConnected) frame.classList.add('measured');
    }));
  });
  return { inject: html => `${html}<script>(${source})();</script>`, mount, reconnect(preview) {
    ready.add(preview);
    frames().forEach(connect);
  } };
})();
