import { motionActivity } from './motionActivity';
import { Rive, RuntimeLoader, type StateMachineInput, StateMachineInputType } from '@rive-app/canvas';
import wasm from '@rive-app/canvas/rive.wasm?url';
import signal from './signal.riv?url';

// Only this reviewed, self-contained vector export may enter the player.
// Keep network and script capabilities disabled even if the runtime defaults change.
async function verified(url: string, length: number, digest: string) {
  const response = await fetch(url, { mode: 'same-origin', redirect: 'error', signal: AbortSignal.timeout(12000) });
  if (!response.ok || !response.body) throw new Error('Missing motion asset');
  const reader = response.body.getReader();
  const bytes = new Uint8Array(length);
  let offset = 0;
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      if (value.byteLength > length - offset) throw new Error('Oversized motion asset');
      bytes.set(value, offset);
      offset += value.byteLength;
    }
  } finally {
    await reader.cancel().catch(() => undefined);
  }
  if (offset !== length) throw new Error('Incomplete motion asset');
  const hash = new Uint8Array(await crypto.subtle.digest('SHA-256', bytes));
  if (Array.from(hash, b => b.toString(16).padStart(2, '0')).join('') !== digest) throw new Error('Unknown motion revision');
  return bytes.buffer;
}

async function prepare() {
  const [binary, art] = await Promise.all([
    verified(wasm, 2356144, '427549ccc02a170ee622aec7b764e90dd8af089f8913b56a059e1b94f31a95c8'),
    verified(signal, 8790, '7e7c913b2910822595591b1798036b63377607da2602d5242f770452260cfa07'),
  ]);
  RuntimeLoader.setWasmUrl(wasm);
  RuntimeLoader.setWasmFallbackUrl(null);
  RuntimeLoader.setWasmThreadsUrl(null);
  RuntimeLoader.setScriptFetch(false);
  RuntimeLoader.setWasmBinary(binary);
  await RuntimeLoader.awaitInstance();
  return art;
}

let resources: Promise<ArrayBuffer> | undefined;
export function loadSignal() {
  resources ??= prepare().catch((error: unknown) => {
    resources = undefined;
    throw error;
  });
  return resources;
}

// The archived export predates data binding. Keep its one legacy input private.
export function mountSignal(canvas: HTMLCanvasElement, art: ArrayBuffer, initial: boolean) {
  let active = initial;
  let disposed = false;
  let ready = false;
  let activity: ReturnType<typeof motionActivity> | undefined;
  let input: StateMachineInput | undefined;
  const resize = () => {
    if (!ready || disposed) return;
    activity?.wake();
    player.resizeDrawingSurfaceToCanvas(Math.min(window.devicePixelRatio || 1, 2));
  };
  const observer = new ResizeObserver(resize);
  const dispose = () => {
    if (disposed) return;
    disposed = true;
    observer.disconnect();
    window.removeEventListener('resize', resize);
    activity?.dispose();
    player.cleanup();
    delete canvas.dataset.playing;
  };
  const player = new Rive({
    canvas, buffer: art.slice(0), artboard: 'signal', stateMachine: 'Motion', autoplay: false,
    enableRiveAssetCDN: false, shouldDisableRiveListeners: true, shouldDisableGamepad: true,
    onLoadError: dispose,
    onLoad: () => {
      if (disposed) return;
      input = player.stateMachineInputs('Motion')?.find(item => item.name === 'active' && item.type === StateMachineInputType.Boolean);
      if (!input) { dispose(); return; }
      input.value = active;
      ready = true;
      resize();
      observer.observe(canvas);
      window.addEventListener('resize', resize);
      player.play('Motion');
      activity = motionActivity(() => { player.startRendering(); }, () => { player.stopRendering(); });
    },
    onAdvance: () => {
      if (ready && !disposed && !canvas.dataset.playing) canvas.dataset.playing = 'true';
    },
  });
  return {
    dispose,
    update(next: boolean) {
      if (disposed || next === active) return;
      active = next;
      activity?.wake();
      if (input) input.value = active;
    },
  };
}
