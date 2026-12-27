;(() => {
  const formats = {
    MP4: 'video/mp4;codecs=avc1,opus',
    WebM: 'video/webm;codecs=vp8,opus',
  }
  const options = Object.keys(formats).filter((k) =>
    window.MediaRecorder?.isTypeSupported(formats[k]),
  )
  let format = options[0],
    sound = true,
    overlay = true
  function download(file, name) {
    const a = document.createElement('a')
    a.download = name
    a.href = typeof file === 'string' ? file : URL.createObjectURL(file)
    a.click()
    if (typeof file !== 'string')
      setTimeout(() => URL.revokeObjectURL(a.href), 60000)
  }
  const even = (n) => Math.max(2, Math.round(n / 2) * 2)
  const stamp = (s) =>
    String(Math.floor(Math.round(s * 1000) / 3600000)).padStart(2, '0') +
    new Date(Math.round(1000 * s)).toISOString().slice(13, 23)
  window.delivery = function () {
    const pane = $('pane'),
      vid = $('vid'),
      framing = cropName(),
      box = crop()
    const ready = c.file && vid?.videoWidth && isFinite(vid.duration)
    const width = even(vid?.videoWidth * box.w),
      height = even(vid?.videoHeight * box.h)
    const excerpt = ready && vid.duration < c.d - 0.5
    const layers = window.layerList?.() || []
    const captions = layers
      .filter((l) => !l.hidden && !l.src && l.text)
      .sort((a, b) => a.start - b.start)
    const filename = c.id + (excerpt ? '-excerpt' : '')
    const asset = (id, image, label, note) =>
      `<button class="dx-file" id="${id}">${image}<span>${label}<small>${note}</small></span>${icon('Download', 16)}</button>`
    const toggle = (id, label, on) =>
      `<button role="switch" aria-checked="${on}" id="${id}">${label}<i></i></button>`
    pane.innerHTML = `<div class="dx stack">
 ${
   ready
     ? `<div class="eyebrow">Frame</div>
 <div class="dx-shapes">${['Original', 'Vertical', 'Square', 'Wide', 'Feed'].map((name, i) => `<button aria-pressed="${framing === name}" data-frame="${name}"><i style="aspect-ratio:${[vid.videoWidth / vid.videoHeight, 9 / 16, 1, 16 / 9, 4 / 5][i]}"></i>${name}</button>`).join('')}</div>
 <div class="dx-settings">
 <div class="row">Format<span class="push"></span>${options.map((k) => `<button data-format="${k}" aria-pressed="${k === format}">${k}</button>`).join('')}</div>
 ${toggle('dx-overlay', 'Visible layers', overlay)}
 ${toggle('dx-sound', 'Source audio', sound)}
 </div>
 <div class="row"><strong>${width} × ${height}</strong><span class="push muted">${time(vid.duration)} · ${excerpt ? 'Excerpt' : 'Review copy'}</span></div>
 ${
   format
     ? `<button class="primary" id="dx-create">${icon('Download')} Export ${excerpt ? 'excerpt' : 'video'} · ${format}</button>
 <small>${excerpt ? 'Only the first ' + time(vid.duration) + ' of ' + time(c.d) + ' is available here. ' : ''}Review resolution · Opus audio. Keep this tab visible while the video plays through. Drawings are excluded.</small>`
     : '<small>This browser cannot record video. Try Chrome or download the review file below.</small>'
 }`
     : `<small>${c.file && !vid?.error ? 'Reading video…' : 'Video unavailable for this cut. You can still save the separate files.'}</small>`
 }
 <div class="eyebrow">Separate files</div><div class="dx-files">
 ${ready ? asset('dx-proxy', icon('Film'), 'Unedited ' + (excerpt ? 'excerpt' : 'review copy'), `MP4 · ${vid.videoWidth} × ${vid.videoHeight}`) : ''}
 ${window.cover?.(w) ? asset('dx-cover', '<img alt="" src="' + esc(cover(w)) + '">', 'Work cover', 'Still image') : ''}
 ${asset('dx-json', icon('Layers'), 'Editable layers', 'JSON · ' + layers.length + ' total')}
 ${captions.length ? asset('dx-vtt', icon('Captions'), 'Visible text', 'WebVTT · Timing and text only') : ''}
 </div></div>`
    if (vid && !ready && c.file && !vid?.error) {
      const root = pane.firstElementChild
      const refresh = () => {
        if (root.isConnected) delivery()
      }
      vid.addEventListener('loadedmetadata', refresh, { once: true })
      vid.addEventListener('error', refresh, { once: true })
    }
    function redraw() {
      delivery()
    }
    pane.querySelectorAll('[data-frame]').forEach(
      (b) =>
        (b.onclick = () => {
          setCrop(b.dataset.frame)
          redraw()
        }),
    )
    pane.querySelectorAll('[data-format]').forEach(
      (b) =>
        (b.onclick = () => {
          format = b.dataset.format
          redraw()
        }),
    )
    const bind = (id, fn) => $(id)?.addEventListener('click', fn)
    bind('dx-sound', () => {
      sound = !sound
      redraw()
    })
    bind('dx-overlay', () => {
      overlay = !overlay
      redraw()
    })
    bind('dx-proxy', () => download(c.file, filename + '-review.mp4'))
    bind('dx-cover', async () => {
      try {
        const title = w.title
        const r = await fetch(cover(w))
        if (!r.ok) throw Error()
        const file = await r.blob()
        if (!file.type.startsWith('image/')) throw Error()
        download(file, title + '-cover.' + (file.type.split('/')[1] || 'jpg'))
      } catch {
        toast('Could not download this cover.')
      }
    })
    bind('dx-json', () =>
      download(
        new Blob([JSON.stringify(layerManifest(), null, 2)], {
          type: 'application/json',
        }),
        c.id + '-layers.json',
      ),
    )
    bind('dx-vtt', () =>
      download(
        new Blob(
          [
            'WEBVTT\n\n' +
              captions
                .map(
                  (l) =>
                    stamp(l.start) +
                    ' --> ' +
                    stamp(l.end) +
                    '\n' +
                    String(l.text)
                      .replaceAll('&', '&amp;')
                      .replaceAll('<', '&lt;')
                      .replaceAll('>', '&gt;')
                      .replace(/\n+/g, '\n'),
                )
                .join('\n\n') +
              '\n',
          ],
          { type: 'text/vtt' },
        ),
        c.id + '.vtt',
      ),
    )
    bind('dx-create', () => {
      vid.pause()
      record(
        width,
        height,
        box,
        filename + '-' + framing.toLowerCase() + '.' + format.toLowerCase(),
      )
    })
    window.layersTick?.()
    if ($('lyCanvas')) {
      $('lyCanvas').hidden = !overlay
      if (overlay) layersTick()
    }
  }
  window.deliveryTick = () => window.layersTick?.()

  async function record(width, height, box, name) {
    const modal = document.createElement('dialog')
    modal.className = 'dx-render stack'
    modal.innerHTML =
      '<strong>Preparing video…</strong><canvas></canvas><progress max="1" value="0"></progress><small>Review resolution · Opus audio. Keep this tab visible until the export finishes.</small><button>Cancel</button>'
    document.body.append(modal)
    modal.showModal()
    const canvas = modal.querySelector('canvas'),
      progress = modal.querySelector('progress'),
      status = modal.querySelector('strong')
    canvas.width = width
    canvas.height = height
    const ctx = canvas.getContext('2d'),
      video = document.createElement('video')
    let audio, stream, recorder, frame, timeout
    const chunks = []
    try {
      await new Promise((resolve, reject) => {
        const fail = (message) => reject(new Error(message))
        modal.oncancel = modal.querySelector('button').onclick = () =>
          fail('Canceled')
        const check = () => {
          if (document.hidden)
            fail('Export stopped. Keep the tab visible and try again.')
        }
        document.addEventListener('visibilitychange', check)
        modal.addEventListener(
          'close',
          () => document.removeEventListener('visibilitychange', check),
          { once: true },
        )
        video.onerror = () => fail('The review file could not be opened.')
        video.playsInline = true
        video.src = c.file
        stream = canvas.captureStream(30)
        if (sound) {
          audio = new AudioContext()
          const out = audio.createMediaStreamDestination()
          audio.createMediaElementSource(video).connect(out)
          stream.addTrack(out.stream.getAudioTracks()[0])
        } else video.muted = true
        const render = () => {
          try {
            const t = video.currentTime,
              vw = video.videoWidth,
              vh = video.videoHeight
            ctx.drawImage(
              video,
              box.x * vw,
              box.y * vh,
              box.w * vw,
              box.h * vh,
              0,
              0,
              width,
              height,
            )
            if (overlay) paintLayers(ctx, t, width, height)
            progress.value = t / video.duration
            status.textContent =
              'Exporting · ' + Math.floor(progress.value * 100) + '%'
            frame = requestAnimationFrame(render)
          } catch (e) {
            reject(e)
          }
        }
        timeout = setTimeout(() => fail('Video loading timed out.'), 20000)
        Promise.all([
          audio?.resume(),
          overlay && window.prepareLayers?.(),
          document.fonts.ready,
          new Promise((done) => (video.onloadeddata = done)),
        ])
          .then(async () => {
            if (!modal.open) return
            clearTimeout(timeout)
            timeout = setTimeout(
              () => fail('Playback stalled. Try exporting again.'),
              video.duration * 1500 + 15000,
            )
            recorder = new MediaRecorder(stream, {
              mimeType: formats[format],
              videoBitsPerSecond: 5000000,
            })
            recorder.ondataavailable = (e) => {
              if (e.data.size) chunks.push(e.data)
            }
            recorder.onerror = () =>
              fail('Encoding failed. Try another format.')
            recorder.onstop = () =>
              video.ended && chunks.length
                ? resolve()
                : fail('Recording ended early.')
            video.onended = () => {
              if (recorder.state !== 'inactive') recorder.stop()
            }
            recorder.start(1000)
            render()
            await video.play()
          })
          .catch(reject)
      })
      cancelAnimationFrame(frame)
      clearTimeout(timeout)
      const file = new Blob(chunks, { type: formats[format].split(';')[0] })
      const url = URL.createObjectURL(file)
      modal.innerHTML =
        '<strong>Export ready</strong><video controls playsinline></video><small></small><button class="primary">Download ' +
        format +
        '</button><button>Done</button>'
      modal.querySelector('video').src = url
      modal.querySelector('small').textContent =
        (file.size / 1e6).toFixed(1) + ' MB · ' + width + ' × ' + height
      modal.querySelector('.primary').onclick = () => download(url, name)
      await new Promise((done) => {
        modal.oncancel = modal.lastElementChild.onclick = done
      })
      setTimeout(() => URL.revokeObjectURL(url), 60000)
    } catch (e) {
      toast(e.message === 'Canceled' ? 'Export canceled' : e.message)
    } finally {
      clearTimeout(timeout)
      cancelAnimationFrame(frame)
      if (recorder && recorder.state !== 'inactive') recorder.stop()
      stream?.getTracks().forEach((t) => t.stop())
      video.pause()
      video.removeAttribute('src')
      video.load()
      audio?.close()
      modal.close()
      modal.remove()
    }
  }
})()
