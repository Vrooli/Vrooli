;(() => {
  const styles = {
    Story: {
      font: 'Inter',
      size: 6.8,
      color: '#ffea98',
      accent: '#ffffff',
      outline: 8,
      motion: 'Still',
    },
    Punch: {
      font: 'Inter',
      size: 7,
      color: '#ffffff',
      accent: '#ccfa70',
      outline: 13,
      motion: 'Words',
    },
    Cinema: {
      font: 'Georgia',
      size: 5.4,
      color: '#fff9eb',
      accent: '#ffb467',
      outline: 0,
      motion: 'Fade',
    },
    Signal: {
      font: 'monospace',
      size: 3.8,
      color: '#ffffff',
      accent: '#88dfff',
      outline: 0,
      motion: 'Still',
    },
  }
  window.captionRecipes = styles
  let sel = 0,
    last,
    boxes = [],
    images = new Map()
  const clock = () => $('vid')?.currentTime || 0
  function item(text, start, style = 'Story', extra = {}) {
    start = Math.max(0, Math.min(c.d - 0.2, start))
    return {
      text,
      start,
      end: Math.min(c.d, start + 4),
      style,
      ...styles[style],
      x: 0.5,
      y: 0.82,
      anchor: 'Frame',
      opacity: 100,
      ...extra,
    }
  }
  function list() {
    return (rec(c).layers ??=
      c.img === 'm5-clean' && window.chickenCaptions
        ? window.chickenCaptions.map((v) =>
            item(v.text, v.start, 'Story', { end: v.end, y: 0.17 }),
          )
        : [])
  }
  window.layerList = list
  window.layerManifest = () => ({
    version: 1,
    cut: c.id,
    avoidUI: !!rec(c).avoidUI,
    sourceDigestPrefix: c.sha,
    coordinateSpace: 'Normalized source or output frame. Time in seconds.',
    duration: c.d,
    layers: list(),
  })
  function asset(src) {
    if (!images.has(src)) {
      const im = new Image()
      im.onload = () => layersTick()
      im.src = src
      images.set(src, im)
    }
    return images.get(src)
  }
  window.prepareLayers = () =>
    Promise.all(
      list()
        .filter((l) => l.src && !l.hidden)
        .map((l) => asset(l.src).decode()),
    )
  function draw(g, t, W, H, hit, sample) {
    const r = sample ? {} : crop()
    ;(sample || list()).forEach((l, i) => {
      if (l.hidden || t < l.start || t >= l.end) return
      const src = l.anchor === 'Source'
      const safe = !sample && rec(c).avoidUI && !src && !l.src
      const x =
          W *
          (src
            ? (l.x - r.x) / r.w
            : safe
              ? Math.max(0.15, Math.min(0.8, l.x))
              : l.x),
        y =
          H *
          (src
            ? (l.y - r.y) / r.h
            : safe
              ? Math.min(0.72, Math.max(0.15, l.y))
              : l.y)
      const unit =
        (Math.min(W / (src ? r.w : 1), H / (src ? r.h : 1)) * l.size) / 100
      const age = t - l.start
      g.save()
      g.translate(x, y)
      g.globalAlpha =
        (l.opacity / 100) *
        (l.motion === 'Fade' ? Math.min(1, age * 5, (l.end - t) * 5) : 1)
      if (l.motion === 'Pop') {
        const s = 1 + 0.13 * Math.sin(Math.min(1, age * 4) * Math.PI)
        g.scale(s, s)
      }
      let width = unit,
        height = unit
      if (l.src) {
        const im = asset(l.src)
        if (im.naturalWidth) {
          height = (width * im.naturalHeight) / im.naturalWidth
          g.drawImage(im, -width / 2, -height / 2, width, height)
        }
      } else {
        g.font =
          (l.style === 'Cinema' ? 'italic 500 ' : '900 ') +
          unit +
          'px ' +
          l.font
        const measure = (s) => g.measureText(s).width
        const lines = []
        for (const line of l.text.split('\n')) {
          let a = ''
          for (const word of line.trim().split(/\s+/)) {
            if (
              a &&
              measure(a + ' ' + word) >
                (W * (safe ? 0.71 : 0.86)) / (src ? r.w : 1)
            ) {
              lines.push(a)
              a = ''
            }
            a += (a ? ' ' : '') + word
          }
          lines.push(a)
        }
        width = Math.max(...lines.map(measure))
        height = unit * 1.18 * lines.length
        const fit = Math.min(
          1,
          (W * (safe ? 0.74 : 0.9)) / (src ? r.w : 1) / (width || 1),
        )
        g.scale(fit, fit)
        g.lineJoin = 'round'
        g.lineWidth = (unit * l.outline) / 50
        g.strokeStyle = '#100e12'
        g.textBaseline = 'middle'
        if (l.style === 'Signal') {
          g.fillStyle = '#090f18ed'
          g.fillRect(
            -width / 2 - unit * 0.6,
            -height / 2 - unit * 0.35,
            width + unit * 1.2,
            height + unit * 0.7,
          )
          g.fillStyle = l.accent
          g.fillRect(
            -width / 2 - unit * 0.6,
            -height / 2 - unit * 0.35,
            unit * 0.15,
            height + unit * 0.7,
          )
        }
        let n = 0
        const active = Math.floor(
          (age / (l.end - l.start)) * l.text.trim().split(/\s+/).length,
        )
        lines.forEach((line, j) => {
          let left = -measure(line) / 2,
            top = (j - (lines.length - 1) / 2) * unit * 1.18 + unit * 0.05
          for (const word of line.split(' ')) {
            g.shadowColor = '#000b'
            g.shadowBlur = unit * 0.18
            g.shadowOffsetY = unit * 0.08
            if (l.outline) {
              g.strokeText(word, left, top)
              g.shadowColor = 'transparent'
            }
            g.fillStyle =
              l.motion === 'Words' && active === n ? l.accent : l.color
            g.fillText(word, left, top)
            left += measure(word + ' ')
            n++
          }
        })
        width *= fit
        height *= fit
      }
      g.restore()
      hit?.push({ x, y, width, height, i })
    })
  }
  window.paintLayers = (...args) => draw(...args)
  window.layersTick = function () {
    const el = $('layer')
    if (!el || (!$('lyRoot') && !$('dx-create'))) return
    let canvas = $('lyCanvas')
    if (!canvas) {
      canvas = document.createElement('canvas')
      canvas.id = 'lyCanvas'
      if (!$('lyRoot')) canvas.style.pointerEvents = 'none'
      el.append(canvas)
      drag(canvas)
    }
    const W = canvas.clientWidth,
      H = canvas.clientHeight
    if (!W || !H) return
    if (canvas.width !== 2 * W || canvas.height !== 2 * H) {
      canvas.width = W * 2
      canvas.height = H * 2
    }
    const g = canvas.getContext('2d')
    g.setTransform(2, 0, 0, 2, 0, 0)
    g.clearRect(0, 0, W, H)
    boxes = []
    draw(g, clock(), W, H, boxes)
    document.querySelectorAll('#lyRoot .lyTrack').forEach((b, i) =>
      b.classList.toggle(
        'live',
        boxes.some((a) => a.i === i),
      ),
    )
  }
  function drag(canvas) {
    let held
    canvas.onpointerdown = (e) => {
      if (!$('lyRoot')) return
      const b = boxes
        .slice()
        .reverse()
        .find(
          (b) =>
            Math.abs(b.x - e.offsetX) < b.width / 2 + 8 &&
            Math.abs(b.y - e.offsetY) < b.height / 2 + 8,
        )
      if (!b) return
      e.stopPropagation()
      canvas.setPointerCapture(e.pointerId)
      sel = b.i
      held = { dx: e.offsetX - b.x, dy: e.offsetY - b.y }
    }
    canvas.onpointermove = (e) => {
      if (!held) return
      const l = list()[sel],
        r = crop(),
        s = l.anchor === 'Source'
      l.x = Math.max(
        0,
        Math.min(
          1,
          ((e.offsetX - held.dx) / canvas.clientWidth) * (s ? r.w : 1) +
            (s ? r.x : 0),
        ),
      )
      l.y = Math.max(
        0,
        Math.min(
          1,
          ((e.offsetY - held.dy) / canvas.clientHeight) * (s ? r.h : 1) +
            (s ? r.y : 0),
        ),
      )
      layersTick()
    }
    canvas.onpointerup = canvas.onpointercancel = () => {
      if (held) {
        held = null
        commit()
      }
    }
  }
  function commit() {
    for (const src of images.keys())
      if (!list().some((l) => l.src === src)) images.delete(src)
    save()
    layers()
    refreshCues()
  }
  function focusLayer() {
    seek(list()[sel].start + 0.06)
    commit()
  }
  function add(l) {
    sel = list().push(l) - 1
    focusLayer()
  }
  const glyph = (name, title, action) =>
    '<button class="ghost" title="' +
    title +
    '" aria-label="' +
    title +
    '" data-act="' +
    action +
    '">' +
    icon(name, 15) +
    '</button>'
  window.layers = function () {
    if (last !== c) {
      last = c
      sel = 0
    }
    const ls = list()
    if (!$('lyRoot')) {
      const a = ls.findIndex((v) => clock() >= v.start && clock() < v.end)
      if (a >= 0) sel = a
    }
    sel = Math.max(0, Math.min(ls.length - 1, sel))
    const l = ls[sel]
    const field = (key, label, min, max, step = 1, scale = 1) =>
      `<label>${label}<input type="number" data-key="${key}" data-scale="${scale}" min="${min}" max="${max}" step="${step}" value="${+(l[key] * scale).toFixed(2)}"></label>`
    const pick = (key, opts) =>
      menu('ly' + key, opts, l[key], (v) => {
        if (key === 'anchor' && l.anchor !== v) {
          const r = crop(),
            s = v === 'Source'
          l.x = s
            ? r.x + l.x * r.w
            : Math.min(0.95, Math.max(0.05, (l.x - r.x) / r.w))
          l.y = s
            ? r.y + l.y * r.h
            : Math.min(0.95, Math.max(0.05, (l.y - r.y) / r.h))
        }
        l[key] = v
        commit()
      })
    const captions=catalogMedia(c.version,'editable-srt')
    const old = $('editor').scrollTop
    $('pane').innerHTML = `<div id="lyRoot" class="stack">
 <div class="row"><strong>Layers · ${ls.length}</strong><span class="push"></span>${glyph('Upload', 'Import JSON, SRT or WebVTT', 'import')}${glyph('Download', 'Save layers as JSON', 'download')}</div>
 ${captions && !ls.some(x=>!x.src)?'<button data-act="source">Load production captions</button>':''}
 <div class="row"><button data-act="text">${icon('Type')} Text</button><button data-act="image">${icon('ImagePlus')} Image</button><span class="push"></span>${menu(
   'lyCrop',
   ['Original', 'Vertical', 'Square', 'Wide', 'Feed'],
   window.cropName?.() || 'Original',
   (v) => {
     setCrop(v)
     layers()
   },
 )}</div>
 <label class="row muted"><input type=checkbox id=avoidUI ${rec(c).avoidUI ? 'checked' : ''}> Keep text clear of player controls</label>
 <input hidden type="file" id="lyFile">
 <div class="lyList">${ls.map((a, i) => `<div class="lyTrack ${i === sel ? 'chosen' : ''}"><button class="ghost" data-act="select${i}">${icon(a.src ? 'Image' : 'Captions', 16)}<span>${esc(a.text || 'Untitled')}</span><small>${time(a.start)}</small></button>${glyph(a.hidden ? 'EyeOff' : 'Eye', 'Toggle visibility', 'show' + i)}</div>`).join('') || '<p class="muted">Add a caption or logo at the playhead. Import a JSON file to reuse a complete set of layers.</p>'}</div>
 ${
   !l
     ? ''
     : `<div class="row"><span class="eyebrow">${l.src ? 'Image' : 'Text'} · ${sel + 1}</span><span class="push"></span>${l.src ? '' : glyph('Paintbrush', 'Apply style and placement to all text', 'match')}${glyph('ArrowUp', 'Move earlier in stack', 'up')}${glyph('ArrowDown', 'Move later in stack', 'down')}${glyph('Copy', 'Duplicate', 'duplicate')}${glyph('Trash2', 'Remove', 'delete')}</div>
 ${
   l.src
     ? '<button data-act="replace">Replace image</button>'
     : `<textarea id="lyText" aria-label="Layer text" maxlength="500" rows="2">${esc(l.text)}</textarea>
 <div class="lyStyles">${Object.keys(styles)
   .map(
     (s) =>
       `<button class="${s} ${l.style === s ? 'chosen' : ''}" data-act="${s}">${s === 'Punch' ? 'P<b>un</b>ch' : s}</button>`,
   )
   .join('')}</div>
 <div class="row">${pick('font', ['Inter', 'Arial', 'Georgia', 'monospace', 'Verdana'])}${pick('motion', ['Still', 'Words', 'Fade', 'Pop'])}${['color', 'accent'].map((k) => `<input title="${k}" type="color" data-key="${k}" value="${l[k]}">`).join('')}</div>`
 }
 <div class="lyGrid">${field('start', 'In · sec', 0, c.d - 0.1, 0.01)}${field('end', 'Out · sec', 0.1, c.d, 0.01)}${field('size', 'Size %', 1, 150, 0.1)}${field('opacity', 'Alpha %', 0, 100)}</div>
 <div class="row">${pick('anchor', ['Frame', 'Source'])}${['Top', 'Middle', 'Bottom'].map((s) => `<button data-act="${s}">${s}</button>`).join('')}</div>
 <div class="lyGrid">${field('x', 'X %', 0, 100, 0.1, 100)}${field('y', 'Y %', 0, 100, 0.1, 100)}${l.src ? '' : field('outline', 'Stroke %', 0, 30)}</div>
 <small class="muted">Drag in preview. ${l.anchor === 'Source' ? 'Locked to the footage. The crop may hide this layer.' : 'Stays in the same position inside each export frame.'}</small>`
 }
 </div>`
    $('editor').scrollTop = old
    const track = $('lyRoot').querySelector('.chosen')
    if (track)
      track.parentNode.scrollTop =
        track.offsetTop - track.parentNode.offsetTop - 45
    const root = $('lyRoot')
    $('avoidUI').onchange = (e) => {
      rec(c).avoidUI = e.target.checked
      save()
      layersTick()
    }
    root.onclick = (e) => {
      const a = e.target.closest('[data-act]')?.dataset.act
      if (!a) return
      if(a==='source'){
        const cut=c
        e.target.disabled=true
        fetch(captions).then(response=>{
          if(!response.ok) throw Error()
          return response.blob()
        }).then(blob=>{
          if(!ls.some(x=>!x.src))return load(new File([blob],'production.srt'),'import',null,cut)
        }).catch(()=>toast('Caption file unavailable')).finally(()=>e.target.disabled=false)
        return
      }
      if (a.startsWith('select')) {
        sel = +a.slice(6)
        return focusLayer()
      }
      if (a.startsWith('show')) {
        const v = ls[+a.slice(4)]
        v.hidden = !v.hidden
      } else if (a === 'text') return add(item('Your caption', clock()))
      else if (a === 'duplicate')
        return add({ ...l, y: l.y > 0.6 ? l.y - 0.1 : l.y + 0.1 })
      else if (a === 'delete') ls.splice(sel, 1)
      else if (a === 'up' || a === 'down') {
        const j = sel + (a === 'up' ? -1 : 1)
        if (ls[j]) {
          ls.splice(sel, 1)
          ls.splice(j, 0, l)
          sel = j
        }
      } else if (a === 'match') {
        for (const other of ls)
          if (!other.src)
            for (const k of [
              'style',
              'font',
              'motion',
              'color',
              'accent',
              'outline',
              'size',
              'opacity',
              'anchor',
              'x',
              'y',
            ])
              other[k] = l[k]
        toast('Matched all text layers')
      } else if (a in styles) Object.assign(l, styles[a], { style: a })
      else if (a === 'download') {
        const link = document.createElement('a')
        link.href = URL.createObjectURL(
          new Blob([JSON.stringify(layerManifest())], {
            type: 'application/json',
          }),
        )
        link.download = c.id + '.layers.json'
        link.click()
        setTimeout(() => URL.revokeObjectURL(link.href), 3000)
        return
      } else if (['image', 'replace', 'import'].includes(a)) {
        const input = $('lyFile')
        input.accept =
          a === 'import' ? '.json,.srt,.vtt' : 'image/jpeg,image/png,image/webp'
        input.onchange = () => load(input.files[0], a, l, c)
        input.click()
        return
      } else
        Object.assign(l, {
          x: 0.5,
          y: { Top: 0.16, Middle: 0.5, Bottom: 0.84 }[a],
          anchor: 'Frame',
        })
      commit()
    }
    root.oninput = (e) => {
      const b = e.target
      if (b.id === 'lyText') {
        l.text = b.value
        refreshCues()
        root.querySelectorAll('.lyTrack span')[sel].textContent = l.text
      } else if (b.type === 'color') l[b.dataset.key] = b.value
      else return
      save()
      layersTick()
    }
    root.onchange = (e) => {
      const b = e.target
      if (b.type !== 'number') return
      const k = b.dataset.key
      l[k] = Math.max(+b.min, Math.min(+b.max, +b.value)) / +b.dataset.scale
      l.start = Math.min(l.start, l.end - 0.1)
      l.end = Math.max(l.end, l.start + 0.1)
      if (k === 'start' || k === 'end') seek(l.start + 0.05)
      commit()
    }
    layersTick()
    requestAnimationFrame(layersTick)
  }
  async function load(file, action, l, cut) {
    if (!file) return
    try {
      if (file.size > 32 * 1024 * 1024)
        return toast('Choose a file under 32 MB.')
      if (action === 'import') {
        const raw = await file.text()
        const timestamp = (s) =>
          s
            .replace(',', '.')
            .split(':')
            .reduce((t, x) => 60 * t + Number(x), 0)
        const data = /\.(srt|vtt)$/i.test(file.name)
          ? {
              layers: raw
                .replace(/\r/g, '')
                .split(/\n{2,}/)
                .flatMap((block) => {
                  const a = block.split('\n'),
                    i = a.findIndex((s) => s.includes('-->'))
                  if (i < 0) return []
                  const [start, end] = a[i].trim().split(/\s*-->\s*/)
                  return [
                    {
                      text: a
                        .slice(i + 1)
                        .join('\n')
                        .replace(/<[^>]+>/g, ''),
                      start: timestamp(start),
                      end: timestamp(end.split(/\s/)[0]),
                    },
                  ]
                }),
            }
          : JSON.parse(raw)
        if (c !== cut || !$('lyRoot')) return
        const rows = data.layers.map((v) => {
          if (
            !Number.isFinite(v.start) ||
            !Number.isFinite(v.end) ||
            (v.src && typeof v.src !== 'string')
          )
            throw Error()
          if (
            typeof v.text !== 'string' ||
            v.text.length > 500 ||
            !(v.start >= 0 && v.start < c.d && v.end > v.start) ||
            (v.src && !/^data:image\/(webp|png|jpeg);base64,/.test(v.src))
          )
            throw Error()
          const base = item(
            v.text,
            v.start,
            typeof v.style === 'string' && Object.hasOwn(styles, v.style)
              ? v.style
              : 'Story',
          )
          for (const [key, [min, max]] of Object.entries({
            size: [1, 150],
            opacity: [0, 100],
            outline: [0, 30],
            x: [0, 1],
            y: [0, 1],
          })) {
            if (Number.isFinite(v[key]))
              base[key] = Math.max(min, Math.min(max, v[key]))
          }
          for (const k of ['color', 'accent'])
            if (/^#[\da-f]{6}$/i.test(v[k])) base[k] = v[k]
          if (
            ['Inter', 'Arial', 'Georgia', 'monospace', 'Verdana'].includes(
              v.font,
            )
          )
            base.font = v.font
          if (['Still', 'Words', 'Fade', 'Pop'].includes(v.motion))
            base.motion = v.motion
          base.anchor = v.anchor === 'Source' ? 'Source' : 'Frame'
          base.hidden = !!v.hidden
          if (v.src) base.src = v.src
          base.end = Math.min(c.d, v.end)
          return base
        })
        if (!rows.length) throw Error()
        for (const row of rows) if (row.src) await asset(row.src).decode()
        if (c !== cut || !$('lyRoot')) return
        if (typeof data.avoidUI === 'boolean') rec(c).avoidUI = data.avoidUI
        if (data.cut && data.cut !== c.id)
          toast('Imported from a different cut. Check timing before export.')
        sel = list().length
        for (const row of rows) list().push(row)
        focusLayer()
        return
      }
      if (!/^image\/(webp|jpeg|png)$/i.test(file.type))
        return toast('Choose a JPEG, PNG or WebP image.')
      const im = new Image(),
        url = URL.createObjectURL(file)
      im.src = url
      try {
        await im.decode()
      } finally {
        URL.revokeObjectURL(url)
      }
      if (c !== cut || !$('lyRoot')) return
      const canvas = document.createElement('canvas'),
        s = Math.min(1, 1024 / Math.max(im.naturalWidth, im.naturalHeight))
      canvas.width = Math.max(1, Math.round(im.naturalWidth * s))
      canvas.height = Math.max(1, Math.round(im.naturalHeight * s))
      canvas.getContext('2d').drawImage(im, 0, 0, canvas.width, canvas.height)
      const src = canvas.toDataURL('image/webp', 0.9)
      if (action === 'replace') {
        Object.assign(l, { src, text: file.name })
        commit()
      } else
        add(
          item(file.name, clock(), 'Story', {
            src,
            size: 30,
            y: 0.5,
            anchor: 'Source',
          }),
        )
    } catch {
      toast('Could not load this file. Check the format and timing.')
    }
  }
  window.addEventListener('resize', () => layersTick())
})()
