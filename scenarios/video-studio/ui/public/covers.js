;(() => {
  const index = (work) =>
    typeof work === 'number' ? work : works.indexOf(work)
  const key = (i) => 'cover:' + works[i].id
  function state(i) {
    return store[key(i)] || {}
  }
  function options(i, s) {
    const art=works[i].art
    const ids = art === 0 ? [0, 19] : art === 5 ? [5, 20, 21] : [art]
    const names =
      art === 0
        ? ['Descent', 'Parachute']
        : art === 5
          ? ['The hire', 'Road crew', 'One square']
          : ['Original']
    const still = works[i].cuts.find((c) => c.img)?.img
    const supplied=works[i].cuts.find(c=>c.kitCover)?.kitCover
    const items =
      art == null
        ? still
          ? [{ src: still + '.jpg', name: supplied === still.slice(0,-1) ? 'Production cover' : 'Video still' }]
          : []
        : ids.map((id, j) => ({ src: 'art' + id + '.jpg', name: names[j] }))
    if(supplied && supplied !== still?.slice(0,-1))items.push({src:supplied,name:'Production cover'})
    if (
      typeof s.image === 'string' &&
      s.image.startsWith('data:image/jpeg;base64,')
    )
      items.push({ src: s.image, name: 'Custom' })
    return items
  }
  window.cover = (work) => {
    const i = index(work)
    if (i < 0 || !works[i]) return ''
    const s = state(i),
      list = options(i, s)
    return (list[s.current] || list[0])?.src || ''
  }
  window.covers = function () {
    const i = index(w),
      s = state(i),
      list = options(i, s),
      active = s.current || 0
    const title = w.title.split(' · ')[0]
    function commit(next) {
      store[key(i)] = next
      save(key(i))
      if (index(w) === i && $('cvPanel')) covers()
      toast('Work cover updated')
    }
    $('pane').innerHTML = `<section class="stack" id="cvPanel">
 <div class="row"><strong>Work cover</strong><small class="push muted">All cuts · 16:9</small></div>
 <div class="cvPreview"><div><img alt="Active cover" src="${esc(cover(w))}"><span>${time(c.d)}</span></div>
 <strong>${esc(title)}</strong><small class="muted">Video Studio · Feed preview</small></div>
 <div class="row"><span class="eyebrow">Artwork</span><small class="push muted" id="cvSize"></small></div>
 <div class="cvGrid">${list.map(({ src, name }, j) => `<button aria-pressed="${active === j}" data-choice="${j}"><img alt="" src="${esc(src)}"><span>${name}${active === j ? icon('Check', 15) : ''}</span></button>`).join('')}
 <button id="cvUpload">${icon('ImagePlus', 22)}${s.image ? 'Replace custom' : 'Add image'}</button></div>
 <input id="cvFile" type="file" accept="image/jpeg,image/png,image/webp" hidden>
 <small class="muted">JPEG, PNG or WebP · Centered to 16:9. Your choice appears in Works for all cuts. Video frames stay unchanged.</small>
 <button id="cvDownload">${icon('Download')} Download cover</button></section>`
    const preview = $('cvPanel').querySelector('.cvPreview img')
    preview.onerror = () => {
      if (preview.isConnected) {
        preview.hidden = true
        $('cvSize').textContent = 'No preview available'
        $('cvDownload').disabled = true
      }
    }
    if (!list.length) preview.onerror()
    preview.onload = () => {
      if (preview.isConnected)
        $('cvSize').textContent =
          preview.naturalWidth + ' × ' + preview.naturalHeight
    }
    $('cvPanel')
      .querySelectorAll('[data-choice]')
      .forEach(
        (el) =>
          (el.onclick = () =>
            commit({ ...s, current: Number(el.dataset.choice) })),
      )
    $('cvDownload').onclick = async () => {
      try {
        const response = await fetch(cover(works[i]))
        if (!response.ok) throw Error()
        const a = document.createElement('a')
        const blob = await response.blob()
        if (!blob.type.startsWith('image/')) throw Error()
        a.href = URL.createObjectURL(blob)
        a.download = title + ' - cover.' + blob.type.split('/')[1]
        a.click()
        setTimeout(() => URL.revokeObjectURL(a.href), 30000)
      } catch {
        toast('Could not download the cover')
      }
    }
    $('cvUpload').onclick = () => $('cvFile').click()
    $('cvFile').onchange = async (e) => {
      const file = e.target.files[0]
      if (!file) return
      e.target.value = ''
      try {
        if (file.size > 32 * 1024 * 1024)
          return toast('Choose an image under 32 MB.')
        if (!/^image\/(jpeg|png|webp)$/.test(file.type)) throw Error()
        const img = await createImageBitmap(file)
        const canvas = document.createElement('canvas')
        canvas.width = 1280
        canvas.height = 720
        const scale = Math.max(1280 / img.width, 720 / img.height)
        const width = img.width * scale,
          height = img.height * scale
        canvas
          .getContext('2d')
          .drawImage(img, (1280 - width) / 2, (720 - height) / 2, width, height)
        img.close()
        commit({
          image: canvas.toDataURL('image/jpeg', 0.91),
          current: list.length - (s.image ? 1 : 0),
        })
      } catch {
        toast('Choose a valid JPEG, PNG or WebP image')
      }
    }
  }
})()
