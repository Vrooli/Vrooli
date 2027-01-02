// Location changes affect the registry, independently of the creative verdict.
function mediaLocations(cut) {
  const locations = (cut.version?.media || []).flatMap(
    (media) => media.locations || [],
  );
  if (!locations.length) return;
  const section = document.createElement("details");
  section.className = "receipt";
  section.innerHTML =
    "<summary>Media locations (" + locations.length + ")</summary>";
  for (const location of locations) {
    const row = document.createElement("div");
    row.innerHTML =
      datum(location.label || location.scheme, location.uri) +
      datum("Last check", location.available ? "Available" : "Unavailable");
    for (const [operation, label] of [
      ["verify", "Verify"],
      ["promote", "Keep managed copy"],
      ["promote-asset", "Send to Asset Studio"],
    ]) {
      if (
        (operation === "promote" && location.managed) ||
        (operation === "promote-asset" && location.scheme === "asset")
      )
        continue;
      const action = document.createElement("button");
      action.textContent = label;
      action.onclick = async () => {
        const payload = {};
        if (operation === "promote-asset") {
          payload.alt_text = window.prompt(
            "Accessible description for Asset Studio",
            w.title,
          );
          if (!payload.alt_text?.trim()) return;
          payload.strategy = "rendered";
        }
        action.disabled = true;
        try {
          const res = await fetch(
            "/api/v1/locations/" +
              encodeURIComponent(location.id) +
              "/" +
              operation,
            {
              method: "POST",
              headers: { "Content-Type": "application/json" },
              body: JSON.stringify(payload),
            },
          );
          const result = await res.json();
          if (!res.ok || result.verification_error)
            throw Error(
              result.error?.message ||
                result.verification_error ||
                "Location update failed",
            );
          toast(
            operation === "verify" ? "Location verified" : "Copy registered",
          );
          const updated = await fetch(
            "/api/v1/versions/" + encodeURIComponent(cut.id),
          );
          if (updated.ok) {
            cut.version = await updated.json();
            if (c === cut && tab === "Inputs") inputs();
          }
        } catch (error) {
          toast(error.message);
        } finally {
          action.disabled = false;
        }
      };
      row.append(action);
    }
    section.append(row);
  }
  $("pane").append(section);
}

// Sample unindexed cuts on demand. A cover is never a timeline.
function filmstrip(cut, video, scrubber) {
  if (!cut.img.endsWith("#")) return;
  const apply = () => {
    if (!scrubber.isConnected) return;
    scrubber.style.backgroundImage = "url(" + cut.strip + ")";
    document
      .querySelectorAll("#shots .frame")
      .forEach(
        (el) => (el.style.backgroundImage = scrubber.style.backgroundImage),
      );
  };
  if (cut.strip) return apply();
  const source = document.createElement("video");
  source.muted = true;
  source.playsInline = true;
  const canvas = document.createElement("canvas");
  canvas.width = 1600;
  canvas.height = 90;
  const ctx = canvas.getContext("2d");
  let i = 0;
  function seekNext() {
    if (!video.isConnected || i === 10) {
      source.removeAttribute("src");
      source.load();
      if (i === 10) {
        cut.strip = canvas.toDataURL("image/jpeg", 0.8);
        apply();
      }
      return;
    }
    source.currentTime = (source.duration * (i + 0.5)) / 10;
  }
  source.onloadedmetadata = () => {
    if (Number.isFinite(source.duration) && source.duration > 0) seekNext();
  };
  source.onseeked = () => {
    const scale = Math.min(160 / source.videoWidth, 90 / source.videoHeight);
    const width = source.videoWidth * scale,
      height = source.videoHeight * scale;
    ctx.drawImage(
      source,
      160 * i + (160 - width) / 2,
      (90 - height) / 2,
      width,
      height,
    );
    i++;
    seekNext();
  };
  source.src = cut.file;
}
