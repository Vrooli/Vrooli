(async () => {
  const ASSETS = window.__RIVE_ASSETS__ || null;
  const RV = window.rive;
  if (!RV || !ASSETS) return;

  try { RV.Rive.suppressDeprecationWarnings = ['state-machines-param', 'state-machine-inputs']; } catch (_) {}

  const reduced = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  let paused = Boolean(reduced);
  const entries = [];

  const b64ToBuf = (b64) => {
    const bin = atob(b64);
    const bytes = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
    return bytes.buffer;
  };

  try {
    RV.RuntimeLoader.setWasmUrl('');
    RV.RuntimeLoader.setWasmFallbackUrl(null);
    RV.RuntimeLoader.setWasmThreadsUrl(null);
    RV.RuntimeLoader.setScriptFetch(false);
    RV.RuntimeLoader.setWasmBinary(b64ToBuf(ASSETS.wasm));
    await RV.RuntimeLoader.awaitInstance();
  } catch (error) {
    console.warn('[rive] runtime unavailable; static fallback kept', error);
    document.documentElement.classList.add('rive-blocked');
    return;
  }

  const buffers = {};
  Object.keys(ASSETS.riv || {}).forEach(name => { buffers[name] = b64ToBuf(ASSETS.riv[name]); });

  const isShown = (canvas) => {
    if (!canvas.isConnected) return false;
    if (canvas.closest('[hidden]')) return false;
    const rect = canvas.getBoundingClientRect();
    return rect.width > 0 && rect.height > 0;
  };

  const resizeOne = (entry) => {
    if (!entry.player || !entry.ready || !isShown(entry.canvas)) return;
    try { entry.player.resizeDrawingSurfaceToCanvas(Math.min(2, window.devicePixelRatio || 1)); } catch (_) {}
  };

  const syncPlayback = () => {
    entries.forEach(entry => {
      if (!entry.player || !entry.ready) return;
      const shouldPause = paused || reduced || !entry.inView || !isShown(entry.canvas);
      try {
        if (shouldPause) entry.player.pause && entry.player.pause();
        else entry.player.play('Motion');
      } catch (_) {}
    });
  };

  const observe = (entry) => {
    if ('IntersectionObserver' in window) {
      const io = new IntersectionObserver(items => {
        const last = items[items.length - 1];
        entry.inView = Boolean(last && last.isIntersecting);
        syncPlayback();
      }, { rootMargin: '120px' });
      io.observe(entry.canvas);
    } else {
      entry.inView = true;
    }
    if ('ResizeObserver' in window) {
      const ro = new ResizeObserver(() => {
        resizeOne(entry);
        syncPlayback();
      });
      ro.observe(entry.canvas);
    }
  };

  const mount = (canvas) => {
    const name = canvas.dataset.rive || 'signal';
    if (!buffers[name]) return;
    const entry = { name, canvas, player: null, ready: false, input: null, inView: true, retried: false };
    entries.push(entry);
    const create = (withArtboard) => {
      try {
        const options = {
          canvas,
          buffer: buffers[name].slice(0),
          autoplay: false,
          stateMachine: 'Motion',
          fit: RV.Fit.Contain,
          alignment: RV.Alignment.Center,
          enableRiveAssetCDN: false,
          shouldDisableRiveListeners: true,
          shouldDisableGamepad: true,
          onLoad: () => {
            entry.ready = true;
            const wrap = canvas.closest('.rive-wrap');
            if (wrap) wrap.dataset.playing = 'true';
            try {
              const inputs = entry.player.stateMachineInputs('Motion');
              entry.input = inputs && inputs.find(input => input.name === 'active');
              if (entry.input) entry.input.value = canvas.dataset.active !== 'false';
            } catch (_) {}
            resizeOne(entry);
            observe(entry);
            syncPlayback();
          },
          onLoadError: () => {
            if (!entry.retried) {
              entry.retried = true;
              try { entry.player && entry.player.cleanup && entry.player.cleanup(); } catch (_) {}
              create(false);
            } else {
              const wrap = canvas.closest('.rive-wrap');
              if (wrap) wrap.dataset.playing = 'false';
            }
          }
        };
        if (withArtboard) options.artboard = name;
        entry.player = new RV.Rive(options);
      } catch (_) {
        const wrap = canvas.closest('.rive-wrap');
        if (wrap) wrap.dataset.playing = 'false';
      }
    };
    create(true);
  };

  const mountAll = (root = document) => {
    root.querySelectorAll('canvas.rive-canvas[data-rive]').forEach(canvas => {
      if (canvas.dataset.riveMounted) return;
      canvas.dataset.riveMounted = '1';
      mount(canvas);
    });
  };
  window.mountRive = mountAll;

  let refreshQueued = false;
  window.__riveRefresh = () => {
    if (refreshQueued) return;
    refreshQueued = true;
    requestAnimationFrame(() => {
      refreshQueued = false;
      entries.forEach(entry => {
        if (!entry.player || !entry.ready) return;
        resizeOne(entry);
      });
      syncPlayback();
    });
  };
  window.__riveSetPaused = (off) => { paused = Boolean(off) || reduced; syncPlayback(); };
  window.__riveSetOne = (canvas, active) => {
    const entry = entries.find(e => e.canvas === canvas);
    if (entry && entry.input) {
      try { entry.input.value = Boolean(active); } catch (_) {}
    }
    if (canvas) canvas.dataset.active = Boolean(active) ? 'true' : 'false';
    syncPlayback();
  };
  window.__riveReady = true;

  window.addEventListener('resize', window.__riveRefresh);
  document.addEventListener('visibilitychange', syncPlayback);
  mountAll(document);
  window.__riveRefresh();
  window.__riveSetPaused(paused);
})();
