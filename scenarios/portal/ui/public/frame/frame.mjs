import { DEFAULT_FRAME_APP, nextPhotoIndex, restoreFrameApp, validateFrameImage } from "./frame-model.mjs";
import { frameStore } from "./frame-store.mjs";

const $ = (id) => document.getElementById(id);
const views = { photos: $("photo-view"), widgets: $("widgets-view"), apps: $("apps-view"), manage: $("manage-view") };
function readLastApp() { try { return restoreFrameApp(localStorage.getItem("vrooli-frame-last-app")); } catch { return DEFAULT_FRAME_APP; } }
function readWidgetPrefs() {
  try {
    const parsed = JSON.parse(localStorage.getItem("vrooli-frame-widgets") ?? "{}");
    return { weather: parsed.weather !== false, home: parsed.home !== false, vrooli: parsed.vrooli !== false };
  } catch { return { weather: true, home: true, vrooli: true }; }
}
const initialApp = readLastApp();
const state = { app: initialApp, previousApp: initialApp, photos: [], index: 0, overlay: false, slideshow: true, widgets: readWidgetPrefs(), urls: new Map(), suppressStageClick: false };
// Give a touch gesture on the full-screen photo button to the frame instead
// of letting the button's click handler consume it as a tap.
let toastTimer = 0;
let slideTimer = 0;

function showToast(message) {
  const toast = $("toast");
  toast.textContent = message;
  toast.classList.add("visible");
  window.clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => toast.classList.remove("visible"), 2400);
}

function setApp(app, remember = true) {
  if (!Object.hasOwn(views, app) || app === "manage") return;
  if (state.app !== "manage") state.previousApp = state.app;
  state.app = app;
  if (remember && (app === "photos" || app === "widgets")) { try { localStorage.setItem("vrooli-frame-last-app", app); } catch { showToast("This browser cannot save the last open view."); } }
  render();
}

function showManage() {
  state.previousApp = state.app;
  state.app = "manage";
  state.overlay = false;
  render();
  renderPhotoList();
}

function render() {
  for (const [name, view] of Object.entries(views)) view.hidden = name !== state.app;
  $("photo-overlay").hidden = !state.overlay || state.photos.length === 0;
  $("toggle-slideshow").textContent = state.slideshow ? "Pause slideshow" : "Play slideshow";
  $("toggle-slideshow").disabled = state.photos.length < 2;
  $("photo-empty").hidden = state.photos.length > 0;
  $("empty-manage").hidden = state.app !== "photos" || state.photos.length > 0;
  $("current-photo").hidden = state.photos.length === 0;
  $("photo-caption").hidden = state.photos.length === 0;
  if (state.photos.length > 0) {
    state.index = Math.min(state.index, state.photos.length - 1);
    const photo = state.photos[state.index];
    if (photo) {
      const image = $("current-photo");
      const oldUrl = state.urls.get(photo.id);
      const url = oldUrl || URL.createObjectURL(photo.blob);
      state.urls.set(photo.id, url);
      if (image.src !== url) image.src = url;
      image.alt = photo.name;
      $("photo-name").textContent = photo.name;
      $("photo-count").textContent = `${state.index + 1} of ${state.photos.length} · Stored on this browser`;
      $("photo-caption").textContent = photo.name;
    }
  }
  $("widget-date").textContent = new Intl.DateTimeFormat(undefined, { weekday: "long", month: "long", day: "numeric" }).format(new Date());
  document.querySelectorAll("[data-widget]").forEach((widget) => { widget.hidden = state.widgets[widget.dataset.widget] === false; });
  document.querySelectorAll("[data-widget-toggle]").forEach((input) => { input.checked = state.widgets[input.dataset.widgetToggle] !== false; });
  const resume = state.app === "apps" || state.app === "manage" ? state.previousApp : state.app;
  $("last-opened").textContent = `Last opened · ${resume.charAt(0).toUpperCase()}${resume.slice(1)}`;
  document.querySelectorAll("[data-app]").forEach((button) => button.classList.toggle("selected", button.dataset.app === state.previousApp));
  document.body.dataset.view = state.app;
  window.clearInterval(slideTimer);
  if (state.app === "photos" && state.photos.length > 1 && state.slideshow && !state.overlay) {
    slideTimer = window.setInterval(() => {
      state.index = nextPhotoIndex(state.index, state.photos.length, 1);
      render();
    }, 8000);
  }
}

async function loadPhotos() {
  try {
    const photos = await frameStore.list();
    const ids = new Set(photos.map((photo) => photo.id));
    for (const [id, url] of state.urls) if (!ids.has(id)) { URL.revokeObjectURL(url); state.urls.delete(id); }
    state.photos = photos;
    state.index = Math.min(state.index, Math.max(0, photos.length - 1));
    render();
    renderPhotoList();
  } catch (error) {
    showToast(error instanceof Error && error.message === "local_storage_unavailable" ? "This browser does not provide local photo storage." : "Could not open the local photo album.");
  }
}

function renderPhotoList() {
  const list = $("photo-list");
  list.replaceChildren();
  for (const photo of state.photos) {
    const item = document.createElement("li");
    item.className = "photo-item";
    const name = document.createElement("span");
    name.textContent = photo.name;
    const actions = document.createElement("div");
    actions.className = "photo-actions";
    const exportCopy = document.createElement("button");
    exportCopy.type = "button";
    exportCopy.textContent = "Download copy";
    exportCopy.setAttribute("aria-label", `Download a copy of ${photo.name}`);
    exportCopy.addEventListener("click", () => {
      const url = URL.createObjectURL(photo.blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = photo.name;
      document.body.append(link);
      link.click();
      link.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 1500);
    });
    const remove = document.createElement("button");
    remove.type = "button";
    remove.textContent = "Remove copy";
    remove.setAttribute("aria-label", `Remove ${photo.name} from this frame`);
    remove.addEventListener("click", async () => {
      if (!window.confirm(`Remove the stored copy of “${photo.name}” from this browser? Your original file will not be changed.`)) return;
      await frameStore.remove(photo.id);
      await loadPhotos();
    });
    actions.append(exportCopy, remove);
    item.append(name, actions);
    list.append(item);
  }
}

async function importPhotos(fileList) {
  const files = [...fileList];
  const rejected = [];
  const additions = [];
  for (const file of files) {
    const result = validateFrameImage(file);
    if (!result.ok) { rejected.push(file.name); continue; }
    const id = globalThis.crypto?.randomUUID?.() ?? `${Date.now()}-${Math.random().toString(36).slice(2)}`;
    additions.push({ id, name: file.name, type: file.type, size: file.size, addedAt: Date.now(), blob: file });
  }
  await frameStore.putMany(additions);
  const added = additions.length;
  $("import-status").textContent = `${added} photo${added === 1 ? "" : "s"} copied into this browser’s local album${rejected.length ? `; ${rejected.length} unsupported file${rejected.length === 1 ? "" : "s"} skipped` : ""}.`;
  await loadPhotos();
}

function setOverlay(value) {
  state.overlay = Boolean(value) && state.photos.length > 0;
  render();
}

function movePhoto(direction) {
  state.index = nextPhotoIndex(state.index, state.photos.length, direction);
  render();
}

$("photo-stage").addEventListener("click", () => {
  if (state.suppressStageClick) { state.suppressStageClick = false; return; }
  setOverlay(!state.overlay);
});
$("empty-manage").addEventListener("click", showManage);
$("photo-overlay").addEventListener("click", (event) => { if (event.target === $("photo-overlay")) setOverlay(false); });
$("previous-photo").addEventListener("click", () => movePhoto(-1));
$("next-photo").addEventListener("click", () => movePhoto(1));
$("toggle-slideshow").addEventListener("click", () => { state.slideshow = !state.slideshow; render(); });
$("manage-photos").addEventListener("click", showManage);
$("frame-home").addEventListener("click", () => setApp("apps"));
$("widgets-home").addEventListener("click", () => setApp("apps"));
$("manage-home").addEventListener("click", () => setApp("apps"));
$("manage-back").addEventListener("click", () => setApp(state.previousApp));
$("edit-widgets").addEventListener("click", () => { $("widget-preferences").hidden = !$("widget-preferences").hidden; });
document.querySelectorAll("[data-widget-toggle]").forEach((input) => input.addEventListener("change", () => {
  const key = input.dataset.widgetToggle;
  state.widgets[key] = input.checked;
  try { localStorage.setItem("vrooli-frame-widgets", JSON.stringify(state.widgets)); }
  catch { showToast("This browser cannot save widget preferences."); }
  render();
}));
$("photo-files").addEventListener("change", async (event) => {
  const input = event.currentTarget;
  try { await importPhotos(input.files ?? []); }
  catch { $("import-status").textContent = "The browser could not save these files. Check local storage space and try again."; }
  input.value = "";
});
$("persist-storage").addEventListener("click", async () => {
  if (!navigator.storage?.persist) {
    $("storage-state").textContent = "This browser cannot request protected local storage; keep original photos elsewhere.";
    return;
  }
  try {
    const granted = await navigator.storage.persist();
    $("storage-state").textContent = granted
      ? "Browser granted persistent storage for this site. Keep original photos elsewhere too."
      : "Browser did not grant persistent storage; it may clear this album. Download a copy or keep originals elsewhere.";
  } catch {
    $("storage-state").textContent = "The browser could not confirm storage protection; keep original photos elsewhere.";
  }
});
document.querySelectorAll("[data-app]").forEach((button) => button.addEventListener("click", () => setApp(button.dataset.app)));

let pointerStart = null;
$("frame").addEventListener("pointerdown", (event) => {
  const target = event.target instanceof Element ? event.target : null;
  const onPhotoStage = state.app === "photos" && Boolean(target?.closest("#photo-stage"));
  const startsInExitZone = event.clientY > window.innerHeight - 48;
  if (!onPhotoStage && !startsInExitZone && target?.closest("button,a,input,label")) return;
  pointerStart = { x: event.clientX, y: event.clientY, height: window.innerHeight, onPhotoStage };
}, { passive: true });
$("frame").addEventListener("pointerup", (event) => {
  if (!pointerStart) return;
  const start = pointerStart;
  pointerStart = null;
  const dx = event.clientX - start.x;
  const dy = event.clientY - start.y;
  if (start.y > start.height - 48 && dy < -70) {
    if (start.onPhotoStage) {
      state.suppressStageClick = true;
      window.setTimeout(() => { state.suppressStageClick = false; }, 0);
    }
    setApp("apps");
    return;
  }
  if (start.onPhotoStage && state.app === "photos" && Math.abs(dx) > 70 && Math.abs(dx) > Math.abs(dy) * 1.2) {
    state.suppressStageClick = true;
    window.setTimeout(() => { state.suppressStageClick = false; }, 0);
    movePhoto(dx < 0 ? 1 : -1);
    return;
  }
}, { passive: true });
document.addEventListener("keydown", (event) => {
  if (event.key === "ArrowLeft" && state.app === "photos") { event.preventDefault(); movePhoto(-1); }
  else if (event.key === "ArrowRight" && state.app === "photos") { event.preventDefault(); movePhoto(1); }
  else if (event.key === "Escape" || event.key === "Backspace") { event.preventDefault(); setApp("apps"); }
});

function updateClock() { $("clock").textContent = new Intl.DateTimeFormat(undefined, { hour: "numeric", minute: "2-digit" }).format(new Date()); }
updateClock();
window.setInterval(updateClock, 30_000);

if (navigator.storage?.estimate) {
  void navigator.storage.estimate().then((estimate) => {
    const used = Number.isFinite(estimate.usage) ? `${Math.round(estimate.usage / 1024 / 1024)} MB used` : "usage unknown";
    const quota = Number.isFinite(estimate.quota) ? `${Math.round(estimate.quota / 1024 / 1024)} MB available by browser policy` : "quota unknown";
    $("storage-state").textContent = `Browser storage: ${used}; ${quota}. Keep original files elsewhere too.`;
  }).catch(() => { $("storage-state").textContent = "Browser storage quota is unavailable; local persistence is not guaranteed."; });
} else {
  $("storage-state").textContent = "Browser storage quota is unavailable; local persistence is not guaranteed.";
}

if ("serviceWorker" in navigator && location.protocol !== "file:") {
  void navigator.serviceWorker.register("./sw.js", { scope: "./" }).catch(() => showToast("Offline shell could not be cached on this browser."));
}

render();
void loadPhotos();

window.addEventListener("pagehide", () => {
  for (const url of state.urls.values()) URL.revokeObjectURL(url);
  state.urls.clear();
});
