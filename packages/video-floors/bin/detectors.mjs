// Pure detectors for the video rule registry. Each detector reads a payload and
// returns { verdict: "pass"|"warn"|"fail"|"na", message, measurements }.

const pass = (message, measurements = {}) => ({ verdict: "pass", message, measurements });
const warn = (message, measurements = {}) => ({ verdict: "warn", message, measurements });
const fail = (message, measurements = {}) => ({ verdict: "fail", message, measurements });
const na = (message, measurements = {}) => ({ verdict: "na", message, measurements });

function section(payload, key) {
  return payload && typeof payload === "object" ? payload[key] : undefined;
}

function rate(value) {
  if (typeof value === "number") return value;
  if (typeof value !== "string") return NaN;
  if (value.includes("/")) {
    const [a, b] = value.split("/");
    const n = Number(a);
    const d = Number(b);
    return d ? n / d : NaN;
  }
  return Number(value);
}

function familyClass(familyId, caption, familiesById) {
  return caption?.family_class || (familyId && familiesById?.get?.(familyId)?.class) || "sentence";
}

export const DETECTORS = {
  legalCharsetCheck(payload, threshold) {
    const film = section(payload, "film") || {};
    const paths = Array.isArray(film.paths) ? film.paths : [];
    if (!paths.length) return na("No paths supplied to check.");
    const pattern = new RegExp(threshold.pathPattern || "^[A-Za-z0-9._/-]+$");
    const maxLen = threshold.maxPathLength || 256;
    const violations = [];
    for (const path of paths) {
      if (typeof path !== "string" || !pattern.test(path)) violations.push({ path, reason: "illegal characters" });
      else if (path.length > maxLen) violations.push({ path, reason: `longer than ${maxLen}` });
    }
    return violations.length
      ? fail(`${violations.length} path(s) violate the legal archive charset or length limit.`, { violations })
      : pass(`${paths.length} path(s) use the legal archive charset.`, { checked: paths.length });
  },

  requiredAssetClassesCheck(payload, threshold) {
    const film = section(payload, "film") || {};
    const required = threshold.requiredTopLevel || [];
    const present = new Set(Array.isArray(film.top_level) ? film.top_level : []);
    if (!present.size && Array.isArray(film.paths)) {
      for (const path of film.paths) present.add(String(path).split("/")[0]);
    }
    if (!present.size) return na("No top-level folders supplied.");
    const missing = required.filter((entry) => !present.has(entry));
    return missing.length
      ? fail(`Reference tree is missing: ${missing.join(", ")}.`, { missing })
      : pass("Reference tree has every required top-level folder.", { checked: required.length });
  },

  requiredStemsCheck(payload, threshold) {
    const film = section(payload, "film") || {};
    if (!Array.isArray(film.stems)) return na("No stem list supplied.");
    const stems = film.stems;
    const present = new Set(stems.map((entry) => (typeof entry === "string" ? entry : entry?.role)).filter(Boolean));
    const required = threshold.requiredRoles || [];
    if (!required.length) return na("No required stem roles configured.");
    const missing = required.filter((role) => !present.has(role));
    return missing.length
      ? fail(`Missing required stem role(s): ${missing.join(", ")}.`, { missing, present: [...present] })
      : pass("All required stem roles are present.", { roles: [...present] });
  },

  stemSumCheck(payload, threshold) {
    const film = section(payload, "film") || {};
    if (typeof film.residual_dbfs !== "number") return na("No residual measurement supplied.");
    const max = threshold.maxResidualDbfs ?? -60;
    return film.residual_dbfs <= max
      ? pass(`Stems sum to mix within ${film.residual_dbfs.toFixed(1)} dBFS residual.`, { residual_dbfs: film.residual_dbfs })
      : fail(`Stems leave a ${film.residual_dbfs.toFixed(1)} dBFS residual (max ${max} dBFS).`, { residual_dbfs: film.residual_dbfs, max_residual_dbfs: max });
  },

  pictureGateCheck(payload, threshold) {
    const probe = section(payload, "film")?.probe || section(payload, "probe");
    if (!probe) return na("No ffprobe record supplied.");
    const violations = [];
    const r = rate(probe.r_frame_rate);
    const avg = rate(probe.avg_frame_rate);
    if (Number.isFinite(r) && Number.isFinite(avg) && Math.abs(r - avg) > 0.001) violations.push("variable frame rate");
    const allowed = threshold.allowedFrameRates || [23.976, 24, 25, 29.97, 30, 50, 59.94, 60];
    if (!allowed.some((entry) => Math.abs(entry - r) < 0.01)) violations.push(`frame rate ${probe.r_frame_rate} is not on the whitelist`);
    const div = threshold.dimensionsDivisibleBy || 4;
    if (!Number.isFinite(probe.width) || probe.width % div) violations.push(`width ${probe.width} is not divisible by ${div}`);
    if (!Number.isFinite(probe.height) || probe.height % div) violations.push(`height ${probe.height} is not divisible by ${div}`);
    if (probe.field_order && !["progressive", "unknown"].includes(String(probe.field_order).toLowerCase())) violations.push("interlaced picture");
    if (threshold.requireAudio === true) {
      const streams = Array.isArray(probe.streams) ? probe.streams : [];
      if (!streams.some((stream) => stream.codec_type === "audio")) violations.push("no audio stream");
    }
    return violations.length
      ? fail(`Picture gate failed: ${violations.join("; ")}.`, { violations })
      : pass("Picture probe passes constant-frame-rate and geometry gates.", { width: probe.width, height: probe.height, fps: r });
  },

  durationMatchCheck(payload, threshold) {
    const film = section(payload, "film") || {};
    if (typeof film.picture_duration_seconds !== "number" || typeof film.audio_duration_seconds !== "number") return na("No picture/audio durations supplied.");
    const delta = Math.abs(film.picture_duration_seconds - film.audio_duration_seconds);
    const max = threshold.maxDeltaSeconds ?? 0.05;
    return delta <= max
      ? pass(`Picture and audio differ by ${delta.toFixed(3)} s (max ${max} s).`, { delta_seconds: delta })
      : fail(`Picture and audio differ by ${delta.toFixed(3)} s (max ${max} s).`, { delta_seconds: delta, max_delta_seconds: max });
  },

  captionLineLimitCheck(payload, threshold) {
    const text = section(payload, "text") || {};
    const captions = Array.isArray(text.captions) ? text.captions : [];
    if (!captions.length) return na("No captions supplied.");
    const maxChars = threshold.maxCharsPerLine || 42;
    const maxLines = threshold.maxLines || 2;
    const violations = [];
    for (const caption of captions) {
      const lines = Array.isArray(caption.lines) ? caption.lines : String(caption.text || "").split("\n");
      if (lines.length > maxLines) violations.push({ id: caption.id, reason: `${lines.length} lines exceeds ${maxLines}` });
      for (const line of lines) {
        if ([...line].length > maxChars) violations.push({ id: caption.id, reason: `${[...line].length} chars exceeds ${maxChars}: ${line}` });
      }
    }
    return violations.length
      ? fail(`${violations.length} caption line violation(s).`, { violations })
      : pass(`${captions.length} caption(s) fit ${maxLines} line(s) and ${maxChars} chars.`, { captions: captions.length });
  },

  captionReadingSpeedCheck(payload, threshold, context) {
    const text = section(payload, "text") || {};
    const captions = Array.isArray(text.captions) ? text.captions : [];
    if (!captions.length) return na("No captions supplied.");
    const reading = context.craft?.text?.reading || {};
    const families = context.familiesById;
    const violations = [];
    let checked = 0;
    for (const caption of captions) {
      const cls = familyClass(caption.family, caption, families);
      if (["word", "accent", "lockup"].includes(cls)) continue;
      const duration = Number(caption.end) - Number(caption.start);
      if (!(duration > 0)) {
        violations.push({ id: caption.id, reason: "non-positive duration" });
        continue;
      }
      const chars = [...String(caption.text || "")].length;
      const cps = chars / duration;
      const limit = cls === "chunk"
        ? (caption.max_cps || threshold.chunkCps || reading.chunk?.reading_speed_cps || 20)
        : (caption.max_cps || threshold.sentenceCps || reading.sentence?.reading_speed_cps_adult || 17);
      checked++;
      if (cps > limit + 0.001) violations.push({ id: caption.id, cps: Number(cps.toFixed(2)), limit, class: cls });
    }
    if (!checked) return pass("Only word/lockup captions; reading-speed limit is not applicable.", { skipped: captions.length });
    return violations.length
      ? fail(`${violations.length} caption(s) exceed reading speed.`, { violations })
      : pass(`${checked} caption(s) are within reading speed.`, { checked });
  },

  captionMinDurationCheck(payload, threshold, context) {
    const text = section(payload, "text") || {};
    const captions = Array.isArray(text.captions) ? text.captions : [];
    if (!captions.length) return na("No captions supplied.");
    const reading = context.craft?.text?.reading || {};
    const violations = [];
    for (const caption of captions) {
      const cls = familyClass(caption.family, caption, context.familiesById);
      if (["word", "accent", "lockup"].includes(cls)) continue;
      const min = cls === "chunk"
        ? (caption.min_duration || threshold.chunkMinDurationSeconds || reading.chunk?.min_duration_seconds || 1.2)
        : (caption.min_duration || threshold.sentenceMinDurationSeconds || reading.sentence?.min_duration_seconds || 0.8);
      const duration = Number(caption.end) - Number(caption.start);
      if (duration < min - 0.001) violations.push({ id: caption.id, duration: Number(duration.toFixed(3)), min });
    }
    return violations.length
      ? fail(`${violations.length} caption(s) are shorter than the minimum hold.`, { violations })
      : pass(`${captions.length} caption(s) meet the minimum hold.`, { captions: captions.length });
  },

  captionGapCheck(payload, threshold) {
    const text = section(payload, "text") || {};
    const captions = [...(Array.isArray(text.captions) ? text.captions : [])].sort((a, b) => Number(a.start) - Number(b.start));
    if (captions.length < 2) return na("Fewer than two captions; no gaps to check.");
    const fps = text.fps || threshold.fps || 24;
    const smallMax = threshold.smallGapMaxFrames ?? 2;
    const largeMin = threshold.largeGapMinFrames ?? 12;
    const violations = [];
    for (let i = 1; i < captions.length; i++) {
      const gapSeconds = Number(captions[i].start) - Number(captions[i - 1].end);
      const frames = Math.round(gapSeconds * fps);
      if (gapSeconds < -0.001) violations.push({ after: captions[i - 1].id, before: captions[i].id, gap_frames: frames, reason: "overlap" });
      else if (frames > smallMax && frames < largeMin) violations.push({ after: captions[i - 1].id, before: captions[i].id, gap_frames: frames, reason: `${frames} frames is between ${smallMax} and ${largeMin}` });
    }
    return violations.length
      ? fail(`${violations.length} caption gap(s) violate the 2-frame-or-half-second rule.`, { violations, fps })
      : pass("Caption gaps are 0-2 frames or at least half a second.", { fps, captions: captions.length });
  },

  textSafeZoneCheck(payload, threshold, context) {
    const text = section(payload, "text") || {};
    const profileId = text.profile || threshold.profile;
    const profile = profileId ? context.craft?.text?.safeZones?.profiles?.[profileId] : null;
    if (!profile) return na(`Unknown or missing safe-zone profile: ${profileId || "none"}.`);
    const layers = Array.isArray(text.layers) ? text.layers : [];
    if (!layers.length) return na("No text layers supplied.");
    const [frameW, frameH] = profile.frame;
    const m = profile.margins;
    const safe = { left: m.left, top: m.top, right: frameW - m.right, bottom: frameH - m.bottom };
    const violations = [];
    for (const layer of layers) {
      if (layer.ignore_safe_zone) continue;
      const b = layer.bbox;
      if (!b) continue;
      if (b.x < safe.left - 0.5 || b.y < safe.top - 0.5 || b.x + b.width > safe.right + 0.5 || b.y + b.height > safe.bottom + 0.5) {
        violations.push({ id: layer.id, role: layer.role, bbox: b, safe });
      }
    }
    return violations.length
      ? fail(`${violations.length} text layer(s) leave the ${profileId} safe zone.`, { violations, safe })
      : pass(`${layers.length} text layer(s) sit inside the ${profileId} safe zone.`, { profile: profileId, safe });
  },

  textContrastCheck(payload, threshold) {
    const text = section(payload, "text") || {};
    const samples = Array.isArray(text.contrast_samples) ? text.contrast_samples : [];
    if (!samples.length) return na("No contrast samples supplied.");
    const minRatio = threshold.minRatio || 4.5;
    function luminance(hex) {
      const clean = String(hex || "").replace("#", "");
      if (!/^[0-9a-fA-F]{6}$/.test(clean)) return null;
      const channels = [0, 2, 4].map((i) => parseInt(clean.slice(i, i + 2), 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
      return 0.2126 * channels[0] + 0.7152 * channels[1] + 0.0722 * channels[2];
    }
    const violations = [];
    for (const sample of samples) {
      const fg = luminance(sample.fg);
      const bg = luminance(sample.bg);
      if (fg === null || bg === null) continue;
      const ratio = (Math.max(fg, bg) + 0.05) / (Math.min(fg, bg) + 0.05);
      if (ratio < minRatio) violations.push({ id: sample.id, ratio: Number(ratio.toFixed(2)), min: minRatio });
    }
    return violations.length
      ? fail(`${violations.length} text sample(s) fall below ${minRatio}:1 contrast.`, { violations })
      : pass(`${samples.length} text sample(s) meet contrast.`, { samples: samples.length });
  },

  overlayCaptionClashCheck(payload, threshold) {
    const text = section(payload, "text") || {};
    const layers = Array.isArray(text.layers) ? text.layers : [];
    if (layers.length < 2) return na("Fewer than two text layers supplied.");
    const overlayRoles = new Set(threshold.overlayRoles || ["lower-third", "callout-pointer", "locator-stamp", "emphasis-sticker", "sequential-labels"]);
    const captions = layers.filter((layer) => String(layer.role || "").startsWith("caption"));
    const overlays = layers.filter((layer) => overlayRoles.has(layer.role));
    const violations = [];
    for (const cap of captions) {
      for (const overlay of overlays) {
        const timeOverlap = Number(cap.start) < Number(overlay.end) && Number(overlay.start) < Number(cap.end);
        if (!timeOverlap) continue;
        const a = cap.bbox;
        const b = overlay.bbox;
        if (!a || !b) continue;
        const overlap = Math.max(0, Math.min(a.x + a.width, b.x + b.width) - Math.max(a.x, b.x))
          * Math.max(0, Math.min(a.y + a.height, b.y + b.height) - Math.max(a.y, b.y));
        if (overlap > 0) violations.push({ caption: cap.id, overlay: overlay.id, overlap_px2: overlap });
      }
    }
    return violations.length
      ? fail(`${violations.length} caption/overlay clash(es) in time and space.`, { violations })
      : pass("No caption and overlay boxes clash while both are visible.", { checked: captions.length * overlays.length });
  },

  overlayEaseCheck(payload, threshold) {
    const text = section(payload, "text") || {};
    const animations = Array.isArray(text.animations) ? text.animations : [];
    if (!animations.length) return na("No animation records supplied.");
    const forbidden = new Set(threshold.forbiddenEases || ["linear"]);
    const exempt = new Set(threshold.exemptRoles || []);
    const violations = animations.filter((a) => forbidden.has(String(a.ease || "").toLowerCase()) && !exempt.has(a.role))
      .map((a) => ({ id: a.id, role: a.role, ease: a.ease }));
    return violations.length
      ? fail(`${violations.length} overlay animation(s) use a forbidden linear ease.`, { violations })
      : pass(`${animations.length} animation(s) use eased keys.`, { animations: animations.length });
  },

  captionFamilyVarietyCheck(payload, threshold, context) {
    const text = section(payload, "text") || {};
    const duration = Number(text.duration_seconds ?? 0);
    const minDuration = threshold.minDurationSeconds ?? context.craft?.text?.reading?.variety?.film_over_seconds ?? 30;
    const minFamilies = threshold.minDistinctFamilies ?? context.craft?.text?.reading?.variety?.min_distinct_families ?? 2;
    if (!duration) return na("No duration supplied for caption family variety.");
    const families = Array.isArray(text.families)
      ? text.families
      : [...new Set((text.captions || []).map((caption) => caption.family).filter(Boolean))];
    if (duration <= minDuration) return pass(`Film is under ${minDuration}s; one caption family is allowed.`, { duration_seconds: duration });
    const distinct = new Set(families.map((entry) => (typeof entry === "string" ? entry : entry?.id)).filter(Boolean));
    return distinct.size >= minFamilies
      ? pass(`Film uses ${distinct.size} caption families (minimum ${minFamilies}).`, { families: [...distinct] })
      : fail(`Film over ${minDuration}s uses only one caption family; use at least ${minFamilies}.`, { families: [...distinct], min: minFamilies });
  },

  audioLoudnessCheck(payload, threshold, context) {
    const audio = section(payload, "audio") || {};
    const targets = context.craft?.audio?.targets?.destinations || {};
    const destination = audio.destination || context.craft?.audio?.targets?.default || "short_form";
    const target = targets[destination];
    if (!target) return na(`Unknown audio destination: ${destination}.`);
    if (typeof audio.integrated_lufs !== "number" || typeof audio.true_peak_dbtp !== "number") return na("No loudness/true-peak measurement supplied.");
    const tolerance = target.tolerance_lu ?? threshold.defaultToleranceLu ?? 1;
    const violations = [];
    if (Math.abs(audio.integrated_lufs - target.integrated_lufs) > tolerance + 0.001) {
      violations.push(`integrated ${audio.integrated_lufs} LUFS is outside ${target.integrated_lufs} +/- ${tolerance}`);
    }
    if (audio.true_peak_dbtp > target.hard_peak_dbtp + 0.001) {
      violations.push(`true peak ${audio.true_peak_dbtp} dBTP exceeds ${target.hard_peak_dbtp}`);
    }
    if (typeof audio.short_term_max_lufs === "number" && target.short_term_max_lufs !== null && audio.short_term_max_lufs > target.short_term_max_lufs + 0.001) {
      violations.push(`short-term max ${audio.short_term_max_lufs} LUFS exceeds ${target.short_term_max_lufs}`);
    }
    return violations.length
      ? fail(`Audio loudness fails ${destination}: ${violations.join("; ")}.`, { destination, target, violations })
      : pass(`Audio meets ${destination} target (${target.integrated_lufs} LUFS, ${target.hard_peak_dbtp} dBTP ceiling).`, { destination, target });
  },

  scriptHookNamesSubjectCheck(payload, threshold) {
    const script = section(payload, "script") || {};
    if (!script.subject || !script.first_words) return na("No subject or opening words supplied.");
    const words = String(script.first_words).toLowerCase().match(/[a-z0-9']+/g) || [];
    const maxWords = threshold.maxWords || 15;
    const opening = words.slice(0, maxWords).join(" ");
    const subjectTokens = (String(script.subject).toLowerCase().match(/[a-z0-9']+/g) || []).filter((token) => token.length > 2);
    const found = subjectTokens.some((token) => opening.includes(token));
    if (found) return pass(`Opening names the subject "${script.subject}" within ${maxWords} words.`, { maxWords });
    if (script.device) return warn(`Opening omits "${script.subject}" but declares device "${script.device}".`, { device: script.device });
    return fail(`Opening does not name "${script.subject}" within ${maxWords} words and declares no device.`, { opening, subject: script.subject });
  },

  scriptDeclaredJoinsCheck(payload, threshold) {
    const script = section(payload, "script") || {};
    const beats = Array.isArray(script.beats) ? script.beats : [];
    if (beats.length < 2) return na("Fewer than two beats supplied.");
    const joins = beats.map((beat) => String(beat.join || "").toLowerCase()).filter(Boolean);
    if (joins.length < 2) return na("No beats declare a join.");
    const andThen = joins.filter((join) => join === "and-then" || join === "and then").length;
    const ratio = andThen / joins.length;
    const max = threshold.maxAndThenRatio ?? 0.5;
    return ratio > max
      ? warn(`${andThen} of ${joins.length} beats join with "and then" (${(ratio * 100).toFixed(0)}% > ${max * 100}%).`, { and_then: andThen, beats: joins.length, ratio })
      : pass(`Only ${andThen} of ${joins.length} beats join with "and then".`, { and_then: andThen, beats: joins.length });
  },

  scriptExplainerWpmBandCheck(payload, threshold) {
    const script = section(payload, "script") || {};
    if (typeof script.runtime_seconds !== "number" || typeof script.words !== "number" || !script.runtime_seconds) return na("No runtime and word count supplied.");
    const wpm = script.words / (script.runtime_seconds / 60);
    const min = threshold.minWpm ?? 135;
    const max = threshold.maxWpm ?? 155;
    if (wpm < min || wpm > max) return warn(`${wpm.toFixed(0)} wpm is outside the explainer band ${min}-${max}.`, { wpm, min, max });
    return pass(`${wpm.toFixed(0)} wpm sits inside the explainer band ${min}-${max}.`, { wpm });
  },

  packageBeforeProductionCheck(payload, threshold) {
    const pkg = section(payload, "package") || {};
    const titles = Array.isArray(pkg.titles) ? pkg.titles.filter((title) => typeof title === "string" && title.trim()) : [];
    const minTitles = threshold.minTitles ?? 3;
    const problems = [];
    if (titles.length < minTitles) problems.push(`${titles.length} title candidates (need ${minTitles})`);
    if (!pkg.thumbnail || typeof pkg.thumbnail !== "object" || !Object.keys(pkg.thumbnail).length) problems.push("no thumbnail concept");
    if (!Array.isArray(pkg.expectation) || !pkg.expectation.length) problems.push("no expectation contract");
    return problems.length
      ? fail(`Package is not ready before production: ${problems.join("; ")}.`, { problems })
      : pass("Three titles, thumbnail concept and expectation contract are present.", { titles: titles.length });
  },

  posterOnePeakCheck(payload, threshold) {
    const poster = section(payload, "poster") || {};
    const elements = Array.isArray(poster.elements) ? poster.elements.filter((e) => typeof e?.size_share === "number") : [];
    if (elements.length < 2) return pass("One or no sized text element; the sheet has a single text peak.", { elements: elements.length });
    const sorted = [...elements].sort((a, b) => b.size_share - a.size_share);
    const ratio = sorted[0].size_share / sorted[1].size_share;
    const minRatio = threshold.minPeakToSecondRatio ?? 2.5;
    const secondAreaShare = (sorted[1].size_share / sorted[0].size_share) ** 2;
    const maxAreaShare = threshold.maxSecondAreaShare ?? 0.6;
    if (ratio + 1e-9 < minRatio || secondAreaShare > maxAreaShare + 1e-9) {
      return fail(`Second-largest text is too close to the peak (ratio ${ratio.toFixed(2)}, area share ${secondAreaShare.toFixed(2)}); need ratio >= ${minRatio} and area share <= ${maxAreaShare}.`, {
        peak: sorted[0].id, second: sorted[1].id, ratio: Number(ratio.toFixed(3)), second_area_share: Number(secondAreaShare.toFixed(3)), minRatio, maxAreaShare,
      });
    }
    return pass(`One clear peak: ${sorted[0].id} is ${ratio.toFixed(2)}x the next text (${(secondAreaShare * 100).toFixed(0)}% of peak area).`, {
      peak: sorted[0].id, second: sorted[1].id, ratio: Number(ratio.toFixed(3)), second_area_share: Number(secondAreaShare.toFixed(3)),
    });
  },

  posterSmallTypeFloorCheck(payload, threshold) {
    const poster = section(payload, "poster") || {};
    const elements = Array.isArray(poster.elements) ? poster.elements.filter((e) => typeof e?.size_share === "number") : [];
    if (!elements.length) return na("No sized poster elements supplied.");
    const exempt = new Set(threshold.exemptRoles || ["credit", "legal", "texture", "fine-print", "name-list", "imprint"]);
    const floor = threshold.minSizeShare ?? 0.017;
    const violations = elements.filter((e) => !exempt.has(e.role) && e.size_share + 1e-9 < floor)
      .map((e) => ({ id: e.id, role: e.role, size_share: Number(e.size_share.toFixed(4)), floor }));
    return violations.length
      ? fail(`${violations.length} readable text element(s) sit below ${(floor * 100).toFixed(1)}% of the short side.`, { violations, floor })
      : pass(`${elements.filter((e) => !exempt.has(e.role)).length} readable element(s) meet the ${(floor * 100).toFixed(1)}% short-side floor.`, { floor });
  },

  posterHeadlineWordsCheck(payload, threshold) {
    const poster = section(payload, "poster") || {};
    const headline = (Array.isArray(poster.elements) ? poster.elements : []).find((e) => e?.role === "headline");
    if (!headline) return na("No headline element supplied.");
    const words = typeof headline.words === "number"
      ? headline.words
      : String(headline.text || "").trim().split(/\s+/).filter(Boolean).length;
    const max = threshold.maxWords ?? 9;
    const min = threshold.minWords ?? 1;
    if (words > max || words < min) {
      return fail(`Headline has ${words} word(s); expected ${min}-${max}.`, { words, min, max });
    }
    return pass(`Headline has ${words} word(s), within ${min}-${max}.`, { words, min, max });
  },

  posterNoSplitHeadlineCheck(payload, threshold) {
    const poster = section(payload, "poster") || {};
    const relation = String(poster.headline_relation || "").toLowerCase();
    const forbidden = new Set((threshold.forbiddenRelations || ["separate-band", "band-above-picture", "split-from-picture"]).map((s) => s.toLowerCase()));
    const headline = (Array.isArray(poster.elements) ? poster.elements : []).find((e) => e?.role === "headline");
    const bandFlag = poster.headline_band_above_picture === true || headline?.band_above_picture === true;
    if (bandFlag || forbidden.has(relation)) {
      return fail(`Headline is split into a separate band above the picture (${relation || "band flag"}).`, { relation, band_above_picture: bandFlag });
    }
    if (!relation) return na("No headline/picture relation supplied.");
    return pass(`Headline stays tied to the picture world (${relation}).`, { relation });
  },

  posterTypefacesMaxCheck(payload, threshold) {
    const poster = section(payload, "poster") || {};
    const elements = Array.isArray(poster.elements) ? poster.elements : [];
    const faces = [...new Set(elements.map((e) => e?.typeface).filter(Boolean).map(String))];
    if (!faces.length) return na("No typefaces declared on poster elements.");
    const max = threshold.maxTypefaces ?? 3;
    return faces.length > max
      ? fail(`Poster uses ${faces.length} typefaces; maximum is ${max}.`, { typefaces: faces, max })
      : pass(`Poster uses ${faces.length} typeface(s) (max ${max}).`, { typefaces: faces, max });
  },

  posterNoBodyInHeroCheck(payload, threshold) {
    const poster = section(payload, "poster") || {};
    const elements = Array.isArray(poster.elements) ? poster.elements : [];
    const bodyRoles = new Set(threshold.bodyRoles || ["body", "paragraph", "deck"]);
    const maxWords = threshold.maxBodyWords ?? 25;
    const maxLargeWords = threshold.maxLargeBodyWords ?? 12;
    const maxSizeShare = threshold.maxBodySizeShare ?? 0.015;
    const bodies = elements.filter((e) => bodyRoles.has(e?.role));
    if (!bodies.length) return pass("No body paragraph in the hero.", { body_elements: 0 });
    const violations = [];
    for (const el of bodies) {
      const words = typeof el.words === "number" ? el.words : String(el.text || "").trim().split(/\s+/).filter(Boolean).length;
      const sizeShare = Number(el.size_share || 0);
      if (words > maxWords) violations.push({ id: el.id, reason: `${words} words exceeds ${maxWords}` });
      else if (sizeShare > maxSizeShare && words > maxLargeWords) violations.push({ id: el.id, reason: `${words} words at size share ${sizeShare} exceeds hero body limit` });
    }
    return violations.length
      ? fail(`${violations.length} body paragraph(s) violate the hero copy limit.`, { violations, maxWords, maxLargeWords, maxSizeShare })
      : pass("Body copy stays within the hero limit.", { body_elements: bodies.length });
  },

  posterSafeMarginCheck(payload, threshold) {
    const poster = section(payload, "poster") || {};
    const elements = Array.isArray(poster.elements) ? poster.elements : [];
    if (!elements.length) return na("No poster elements supplied.");
    const margin = threshold.minMargin ?? 0.045;
    const violations = [];
    for (const el of elements) {
      const box = el?.box;
      if (!box) continue;
      if (box.x < margin - 1e-6 || box.y < margin - 1e-6 || box.x + box.w > 1 - margin + 1e-6 || box.y + box.h > 1 - margin + 1e-6) {
        violations.push({ id: el.id || el.role, role: el.role, box });
      }
    }
    return violations.length
      ? fail(`${violations.length} text block(s) leave the ${(margin * 100).toFixed(1)}% safe margin.`, { violations, margin })
      : pass(`${elements.length} text block(s) sit inside the ${(margin * 100).toFixed(1)}% safe margin.`, { margin });
  },

  posterTextContrastCheck(payload, threshold) {
    const poster = section(payload, "poster") || {};
    const samples = Array.isArray(poster.contrast_samples) ? poster.contrast_samples : [];
    if (!samples.length) return na("No poster contrast samples supplied.");
    const minRatio = threshold.minRatio ?? 4.5;
    const largeMin = threshold.largeTextMinRatio ?? 3.0;
    const largeShare = threshold.largeTextShare ?? 0.06;
    const violations = [];
    for (const sample of samples) {
      const ratio = Number(sample.ratio);
      if (!Number.isFinite(ratio)) continue;
      const large = sample.role === "headline" || Number(sample.size_share || 0) >= largeShare;
      const required = large ? largeMin : minRatio;
      if (ratio + 1e-6 < required) violations.push({ id: sample.id, role: sample.role, ratio, required });
    }
    return violations.length
      ? fail(`${violations.length} text/background pair(s) fall below contrast targets.`, { violations, minRatio, largeMin })
      : pass(`${samples.length} text/background pair(s) meet contrast targets.`, { samples: samples.length, minRatio, largeMin });
  },

  posterNoTextOverlapCheck(payload, threshold) {
    const poster = section(payload, "poster") || {};
    const elements = (Array.isArray(poster.elements) ? poster.elements : []).filter((el) => el?.box);
    if (elements.length < 2) return na("Fewer than two poster elements; no text overlap to check.");
    const minArea = threshold.minOverlapArea ?? 0.0005;
    const violations = [];
    for (let i = 0; i < elements.length; i++) {
      for (let j = i + 1; j < elements.length; j++) {
        const a = elements[i].box;
        const b = elements[j].box;
        const overlapW = Math.max(0, Math.min(a.x + a.w, b.x + b.w) - Math.max(a.x, b.x));
        const overlapH = Math.max(0, Math.min(a.y + a.h, b.y + b.h) - Math.max(a.y, b.y));
        const area = overlapW * overlapH;
        if (area > minArea) violations.push({ a: elements[i].id || elements[i].role, b: elements[j].id || elements[j].role, overlap_area: Number(area.toFixed(5)) });
      }
    }
    return violations.length
      ? fail(`${violations.length} poster text block(s) overlap.`, { violations, minArea })
      : pass(`${elements.length} poster text blocks are clear of one another.`, { checked: elements.length });
  }


};
