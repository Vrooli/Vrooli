import { isHold } from "./controller";
import type { RecordedAction, Recording } from "@/api/surfaces";
import { i18n } from "@/i18n";
import { saveProgram, send, type DeviceProgram } from "./api";
import { deviceProgram, deviceStep, publicDestination } from "./model";

// Never turn a missing coordinate into a click at zero. Reviewer-visible
// incomplete steps preserve the order of actions that could not be captured.
function coordinate(value: number | undefined, size: number | undefined) {
  if (value === undefined || !Number.isFinite(value) || !size || !Number.isFinite(size) || value < 0 || value >= size) return undefined;
  // The Android adapter truncates at the target pixel, and the swipe
  // endpoint is transmitted to six decimal places. Round toward the inside
  // of the captured pixel, retaining exact zero and common fractions.
  let units = Math.round(value / size * 1_000_000);
  if (Math.floor(units / 1_000_000 * size) < Math.floor(value)) units++;
  return units / 1_000_000;
}
function toDeviceStep(event: RecordedAction) {
  const frame = {width:event.width, height:event.height};
  const x = coordinate(event.x, event.width);
  const y = coordinate(event.y, event.height);
  const x2 = coordinate(event.x2, event.width);
  const y2 = coordinate(event.y2, event.height);
  if (event.action === "navigate") {
    const target = !event.redacted && publicDestination(event.url) ? event.url : undefined;
    return { ...deviceStep("navigate"), target:target ?? "" };
  }
  if (event.action === "type") return { ...deviceStep("text"), target: "{{value_" + String(event.seq) + "}}" };
  if (!event.redacted) {
    if (event.action === "controller" && isHold(event)) {
      const {buttons, axes, duration_ms} = event;
      return {...deviceStep("controller"), arguments:{buttons, axes, duration_ms}};
    }
    if (event.action === "tap" && x !== undefined && y !== undefined) {
      return { ...deviceStep("tap"), arguments: { ...frame, x, y } };
    }
    if (event.action === "swipe" && x !== undefined && y !== undefined && x2 !== undefined && y2 !== undefined) {
      return { ...deviceStep("swipe"), arguments: { ...frame, start_x: x, start_y: y, end_x: x2, end_y: y2, duration_ms: event.duration_ms ?? 300 } };
    }
    if (event.action === "key" && event.key) return { ...deviceStep("key"), target: event.key };
    if (event.action === "media" && event.media && /^(play|pause|stop|next|previous)$/.test(event.media)) {
      return deviceStep("media-" + event.media);
    }
  }
  return { ...deviceStep("needs-review"), target: event.action };
}

// Sequence numbers also name runtime inputs. Reordering or reusing a number
// could silently send one masked field's input to another field.
function checkTimeline(events: RecordedAction[]) {
  let previous = -1;
  for (const event of events) {
    if (!Number.isSafeInteger(event.seq) || event.seq <= previous || !Number.isFinite(Date.parse(event.at))) {
      throw new Error(i18n.t("workbench:invalidTimeline"));
    }
    previous = event.seq;
  }
}

function recordingName(recording: Recording) {
  return i18n.t("workbench:recording") + " · " + new Date(recording.started_at).toLocaleString(i18n.language);
}

export function fromDeviceRecording(recording: Recording): DeviceProgram {
  if (recording.kind === "browser" || recording.state !== "stopped" || !recording.events.length || !recording.id) {
    throw new Error(i18n.t("workbench:invalidRecording"));
  }
  checkTimeline(recording.events);
  const program = deviceProgram(recordingName(recording),recording.events.map(toDeviceStep));
  program.recording_id = recording.id;
  program.device_id = recording.device_id ?? "";
  return program;
}

function draftPath(id:string) {
  return "/library?program=" + encodeURIComponent(id);
}
export async function createRecordingProgram(recording: Recording) {
  // Studio references a private, stopped timeline. The server resolves it
  // again, even if the live profile is gone or the client retried a save.
  if (recording.kind === "browser") {
    if (!recording.id || recording.state !== "stopped") throw new Error(i18n.t("workbench:invalidRecording"));
    const saved = await send<{id:string}>("recordings/program",{recording_id:recording.id,name:recordingName(recording)});
    return draftPath(saved.id);
  }
  const saved = await saveProgram(fromDeviceRecording(recording));
  return draftPath(saved.id);
}

// Upload only the browser fields the authoring contract can represent.
// Unknown fields, raw typed values and private key presses stay off the wire.
function importedEvent(event: RecordedAction) {
  const {seq,at,action,redacted,width,height,x,y,x2,y2,duration_ms,delta_x,delta_y} = event;
  return {seq,at,action,redacted,width,height,x,y,x2,y2,duration_ms,delta_x,delta_y,
    selector:action === "type" || (!redacted && ["click","tap","swipe","long-press","double-tap","drag"].includes(action)) ? event.selector : undefined,
    frame_path:redacted ? undefined : event.frame_path,
    ...(!redacted && action==="drag" && {target_selector:event.target_selector,target_offset_x:event.target_offset_x,target_offset_y:event.target_offset_y}),
    url:action === "navigate" && !redacted ? publicDestination(event.url) : undefined,
    key:action === "key" && !redacted && /^(Enter|Tab|Backspace|Delete|Escape|ArrowUp|ArrowDown|ArrowLeft|ArrowRight|Home|End|PageUp|PageDown|Space)$/.test(event.key ?? "")
      ? event.key : undefined,
  };
}

const validAction = (value: unknown): value is RecordedAction => {
  if (!value || typeof value !== "object" ||
    !("action" in value && typeof value.action === "string" && /^(navigate|click|tap|key|type|scroll|swipe|media|property|controller|drag|long-press|double-tap)$/.test(value.action)) ||
    !("seq" in value && typeof value.seq === "number") ||
    !("at" in value && typeof value.at === "string")) return false;
  if (value.action === "controller" && !isHold(value)) return false;
  return Object.entries(value).every(([key, field]) => {
    if (["width", "height", "duration_ms"].includes(key)) {
      return typeof field === "number" && Number.isSafeInteger(field) && field >= 0 && field < 1e6;
    }
    if (["x", "y", "x2", "y2", "delta_x", "delta_y"].includes(key)) {
      return typeof field === "number" && Number.isFinite(field) && Math.abs(field) < 1e6;
    }
    if (key === "frame_path") return Array.isArray(field) && field.length <= 8 && field.every(s => typeof s === "string" && s.length <= 512);
    if (key === "target_offset_x" || key === "target_offset_y") return typeof field === "number" && Number.isInteger(field) && Math.abs(field) <= 8192;
    if (["url", "key", "selector", "media", "target_selector"].includes(key)) return typeof field === "string" && field.length <= 4096;
    return key !== "redacted" || typeof field === "boolean";
  });
};

function validRecording(value: unknown): value is Recording {
  return !!value && typeof value === "object" &&
    "state" in value && value.state === "stopped" && "id" in value && typeof value.id === "string" &&
    "kind" in value && typeof value.kind === "string" && ["browser", "device", "emulator", "desktop", "tv"].includes(value.kind) &&
    "surface_id" in value && typeof value.surface_id === "string" &&
    (!("device_id" in value) || typeof value.device_id === "string") &&
    "started_at" in value && typeof value.started_at === "string" && Number.isFinite(Date.parse(value.started_at)) &&
    "events" in value && Array.isArray(value.events) && value.events.length <= 1000 && value.events.every(validAction);
}

export async function importRecording(source: File | { draft: unknown }) {
  const failure = new Error(i18n.t("workbench:invalidExport"));
  let value: unknown;
  if ("draft" in source) {
    value = source.draft;
  } else {
    if (source.size > 2 * 1024 * 1024) throw failure;
    try { value = JSON.parse(await source.text()); } catch { throw failure; }
  }
  if (!validRecording(value) || !value.id || !value.events.length) throw failure;
  checkTimeline(value.events);
  for (const event of value.events) {
    if (event.action === "controller" && value.kind === "browser") throw failure;
    if (event.action === "type" || event.key?.length === 1) event.redacted = true;
    if (event.url) {
      let url: URL;
      try { url = new URL(event.url); } catch { throw failure; }
      if (!["https:", "http:"].includes(url.protocol) || url.search || url.hash || url.username || url.password) {
        event.redacted = true;
      }
    }
  }
  if (value.kind !== "browser") return createRecordingProgram(value);
  const saved = await send<{id:string}>("recordings/program",{
    name:recordingName(value),events:value.events.map(importedEvent),interrupted:value.interrupted === true,
  });
  return draftPath(saved.id);
}
