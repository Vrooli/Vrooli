import { Rive, RuntimeLoader } from '@rive-app/canvas'
import wasmUrl from '@rive-app/canvas/rive.wasm?url'
import portraitUrl from './agent.riv?url'

// Only the two pinned build inputs are admitted. Small assets may be inlined by Vite.
async function checkedBytes(url: string, size: number, sha256: string) {
  const response = await fetch(url, {
    mode: 'same-origin', redirect: 'error', signal: AbortSignal.timeout(12000),
  })
  if (!response.ok || !response.body) throw new Error('Portrait resource unavailable')
  const reader = response.body.getReader()
  const bytes = new Uint8Array(size)
  let offset = 0
  try {
    for (;;) {
      const { done, value } = await reader.read()
      if (done) break
      if (value.length > size - offset) throw new Error('Oversized portrait resource')
      bytes.set(value, offset)
      offset += value.length
    }
  } finally {
    await reader.cancel().catch(() => undefined)
  }
  if (offset !== size) throw new Error('Incomplete portrait resource')
  const digest = await crypto.subtle.digest('SHA-256', bytes)
  if (btoa(String.fromCharCode(...new Uint8Array(digest))) !== sha256) throw new Error('Unknown portrait revision')
  return bytes.buffer
}

async function prepare() {
  const [wasm, portrait] = await Promise.all([
    checkedBytes(wasmUrl, 2356144, 'QnVJzMAqFw7mIq7Ht2TpDdivCJ+JE7VqBZ4blPMalcg='),
    checkedBytes(portraitUrl, 1366, 'muwH6pteeDSMzK67FA142n+hAupahURgokzk30VhoyQ='),
  ])
  RuntimeLoader.setWasmUrl(wasmUrl)
  RuntimeLoader.setWasmFallbackUrl(null)
  RuntimeLoader.setWasmThreadsUrl(null)
  RuntimeLoader.setScriptFetch(false)
  RuntimeLoader.setWasmBinary(wasm)
  await RuntimeLoader.awaitInstance()
  return portrait
}

let resources: Promise<ArrayBuffer> | undefined
export function loadPortrait() {
  resources ??= prepare().catch((error: unknown) => {
    resources = undefined
    throw error
  })
  return resources
}

// Compatibility boundary for the pinned v7 study export. Replace this one
// lookup when its editable master exports a bound view model.
function bindActivity(player: Rive) {
  // eslint-disable-next-line @typescript-eslint/no-deprecated -- agent.riv contains only Motion.active
  const input = player.stateMachineInputs('Motion')?.find(item => item.name === 'active')
  if (!input || typeof input.value !== 'boolean') return undefined
  return (active: boolean) => { input.value = active; return input.value }
}

export function mountPortrait(canvas: HTMLCanvasElement, art: ArrayBuffer, working: boolean) {
  let active = working
  let bind: ReturnType<typeof bindActivity>
  let disposed = false
  let frame = 0
  let painted = false
  let attempts = 0
  const observer = new ResizeObserver(resize)
  const player = new Rive({
    canvas, buffer: art.slice(0), artboard: 'agent', stateMachine: 'Motion', autoplay: false,
    enableRiveAssetCDN: false, shouldDisableRiveListeners: true, shouldDisableGamepad: true,
    onLoadError: dispose,
    onLoad: () => {
      if (disposed) return
      bind = bindActivity(player)
      if (!bind) {
        dispose()
        return
      }
      apply()
      resize()
      observer.observe(canvas)
      window.addEventListener('resize', resize)
      player.play('Motion')
    },
    onAdvance: () => {
      if (!bind || disposed || painted || frame) return
      frame = requestAnimationFrame(() => {
        frame = 0
        if (disposed || !canvas.width || !canvas.height) return
        // Keep the SVG until the centre of the robot actually has ink.
        const pixel = canvas.getContext('2d')?.getImageData(canvas.width / 2, canvas.height / 2, 1, 1)
        if (!pixel?.data[3]) {
          if (++attempts >= 30) dispose()
          return
        }
        painted = true
        canvas.dataset.playing = 'true'
      })
    },
  })
  function resize() {
    if (disposed || !bind) return
    const ratio = Math.min(2, window.devicePixelRatio || 1)
    const bounds = canvas.getBoundingClientRect()
    if (canvas.width === Math.floor(bounds.width * ratio) && canvas.height === Math.floor(bounds.height * ratio)) return
    // The runtime clears the drawing buffer synchronously on resize. Restore
    // the poster until the new surface passes the same first-frame check.
    painted = false
    attempts = 0
    delete canvas.dataset.playing
    player.resizeDrawingSurfaceToCanvas(ratio)
  }
  function dispose() {
    if (disposed) return
    disposed = true
    observer.disconnect()
    window.removeEventListener('resize', resize)
    cancelAnimationFrame(frame)
    player.cleanup()
    delete canvas.dataset.playing
    delete canvas.dataset.active
  }
  function apply() {
    if (!bind || disposed) return
    canvas.dataset.active = String(bind(active))
  }
  return {
    dispose,
    update(value: boolean) {
      if (active === value || disposed) return
      active = value
      apply()
    },
  }
}
