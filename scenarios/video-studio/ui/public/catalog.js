// The API owns work identity and versions. Artwork is optional.
window.briefWorks = [];

function catalogMedia(version, role) {
  const mediaRecord = version.media?.find((media) => media.role === role);
  const locations = mediaRecord?.locations?.filter((x) => x.available) || [];
  const location = locations.find((x) => x.managed) || locations[0];
  return location
    ? "/api/v1/locations/" +
        encodeURIComponent(location.id).replace(
          /['()]/g,
          (c) => "%" + c.charCodeAt(0).toString(16),
        ) +
        "/content"
    : "";
}
function catalogThumbnail(version) {
  return (
    (catalogMedia(version, "thumbnail") ||
      catalogMedia(version, "kit-cover") ||
      "missing-thumbnail.svg") + "#"
  );
}

function mergeCatalog(items) {
  const ordered = items
    .slice()
    .sort(
      (a, b) =>
        (artwork[a.id]?.art ?? Infinity) - (artwork[b.id]?.art ?? Infinity),
    );
  works.length = 0;
  window.briefWorks = items.filter((item) => !item.versions?.length);
  for (const item of ordered) {
    if (!item.versions?.length) continue;
    const work = { cuts: [], art: artwork[item.id]?.art };
    works.push(work);
    Object.assign(work, {
      id: item.id,
      title: item.title || item.id,
      summary: item.summary || "",
      kind: item.format_key || item.category || work.kind || "film",
      tags: item.tags || [],
      purpose: item.purpose || "concept",
      updated: item.updated_at,
    });

    for (const version of item.versions) {
      const cut = {
        id: version.id,
        kitCover: catalogMedia(version, "kit-cover"),
        img:
          artwork[item.id]?.frames?.[version.id] || catalogThumbnail(version),
      };
      work.cuts.push(cut);
      Object.assign(cut, {
        version,
        label: version.version_label || version.role || version.id,
        file: "/api/v1/versions/" + encodeURIComponent(version.id) + "/content",
        d: version.duration_seconds || 0,
        size: [version.width || 0, version.height || 0],
        models: version.models || null,
        sha: (version.sha256 || "").slice(0, 12),
        reviews: version.reviews || [],
      });
    }
    work.cuts.sort(
      (a, b) =>
        Date.parse(b.version.created_at) - Date.parse(a.version.created_at),
    );
    work.latest = 0;
  }
}

async function loadCatalog() {
  const items = [];
  while (true) {
    const response = await fetch(
      "/api/v1/works?scope=all&limit=80&offset=" + items.length,
    );
    if (!response.ok)
      throw new Error("Catalog request failed (" + response.status + ")");
    const page = await response.json();
    if (!page.items?.length) break;
    items.push(...page.items);
    if (items.length >= page.total) break;
  }
  mergeCatalog(items);
  await Promise.all(works.flatMap((work) => work.cuts.map(loadMix)));
}

async function loadMix(cut) {
  const url = catalogMedia(cut.version, "delivery-checks");
  if (!url) return;
  try {
    const response = await fetch(url, { signal: AbortSignal.timeout(3000) });
    if (!response.ok) return;
    const receipt = await response.json();
    if (!receipt.sha256 || receipt.sha256 !== cut.version.sha256) return;
    const mix = [receipt.audio?.integrated_lufs, receipt.audio?.true_peak_dbtp];
    if (mix.every(Number.isFinite)) cut.mix = mix;
  } catch {
    // Missing measurements must never prevent playback.
  }
}
