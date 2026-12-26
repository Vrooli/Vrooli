import { useCallback, useEffect, useRef, useState } from "react";
import { ResolveResponse_Disposition } from "@vrooli/proto-types/device-control/v1/desktop/desktop_pb";
import { desktopClient, operatorHeaders } from "../../api/desktop";
import { useDesktopSession, type DesktopSession } from "./useDesktopSession";

const numbers = "zero one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen".split(" ");
function normalizePosition(input: string) {
  // Interpret numbers only in the position slot, never in the dictated body.
  const slot = /^focus\s/i.test(input)
    ? /(\s+at\s+position\s+)([a-z]+)(?=[.!?]?$)/i
    : /^(dictate\s+at\s+position\s+)([a-z]+)(?=\s)/i;
  return input.replace(slot, (all: string, prefix: string, word: string) => {
    const n = numbers.indexOf(word.toLowerCase());
    return n === -1 ? all : prefix + String(n);
  });
}
const focus = /^focus\s+(.+?)\s+in\s+(.+?)(?:\s+at\s+(start|end|position\s+\d+))?[.!?]?$/i;
const dictate = /^dictate(?:\s+at\s+(start|end|position\s+\d+))?\s+([\s\S]+)$/i;
const release = /^(?:return to portal|stop dictation)[.!?]?$/i;
const normalize = (name: string) => name.trim().replace(/\s+/g, " ").toLowerCase();
const expires = (time?: { seconds: bigint }) => Number(time?.seconds ?? 0n) * 1000;
type Target = {
  active: DesktopSession;
  applicationId: string;
  applicationRevision: string;
  processId: number;
  until: number;
  name: string;
  fingerprint: string;
  offset: string | undefined;
  expectedEnd?: number;
  application: string;
  spoken: boolean;
};

export function isDesktopCommand(text: string, focused: boolean) {
  const input = text.trim();
  return focus.test(input) || (focused && (release.test(input) || /^dictate\b/i.test(input)));
}

export function useDesktopCommands(scope = "") {
  const { store, active, uncertain, account } = useDesktopSession();
  const [target, select] = useState<Target>();
  const latestScope = useRef(scope);
  latestScope.current = scope;
  useEffect(() => { select(undefined); }, [scope]);
  const pending = useRef(false);
  const voiceEpoch = useRef(0);
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; };
  }, []);
  const allowed = () => {
    const state = store.getSnapshot();
    return latestScope.current === scope && mounted.current && active?.control && state.active === active && account && state.account === account &&
      account.expires > Date.now() && active.expires > Date.now() && !state.uncertain && store.canObserve(active.ref);
  };
  const focused = Boolean(target && target.active === active && target.until > Date.now() && allowed());
  useEffect(() => {
    if (!target) return;
    if (target.active !== active || uncertain) { select(undefined); return; }
    const timer = setTimeout(() => select(undefined), Math.max(0, target.until - Date.now()));
    return () => clearTimeout(timer);
  }, [target, active, uncertain]);

  async function route(text: string, source: "typed" | "speech" | "followup" = "typed"): Promise<"applied" | "failed" | "unhandled"> {
    const epoch = voiceEpoch.current;
    const live = () => allowed() && (source === "typed" || (!document.hidden && epoch === voiceEpoch.current));
    const raw = text.trim();
    const direct = source === "followup" && focused && target?.spoken && target.offset &&
      !isDesktopCommand(raw, true) && !/^(?:stop|send|submit|open|launch|focus|return|ask portal|browser task|run browser task|cancel)\b/i.test(raw);
    const input = direct ? raw : normalizePosition(raw);
    if (!direct && !isDesktopCommand(input, Boolean(target))) return "unhandled";
    if (pending.current) return "failed";
    select(undefined);
    if (release.test(input)) return "applied";
    if (!active || !account || !live()) return "failed";
    const session = active.ref;
    const options = { headers: operatorHeaders(account.token) };
    const selection = focus.exec(input);
    const insertion = direct ? [raw, undefined, raw] : dictate.exec(input);
    // A malformed spoken offset must never become literal text at the old offset.
    if (!direct && insertion && !insertion[1] && /^at\s+(?:position|start|end)\b/i.test(insertion[2] ?? "")) return "failed";
    let destination = target;
    pending.current = true;
    let dispatched = false;
    try {
      if (selection?.[1] && selection[2]) {
        const catalog = await desktopClient.applications({ session }, options);
        const name = normalize(selection[2]);
        const apps = catalog.applications.filter(app => normalize(app.name) === name);
        const app = apps[0];
        if (apps.length !== 1 || !app?.applicationId || !app.processId || !catalog.revision) return "failed";
        destination = { active, applicationId: app.applicationId, applicationRevision: catalog.revision,
          processId: app.processId, until: expires(catalog.expiresAt), name: normalize(selection[1]),
          application: app.name, spoken: source !== "typed", fingerprint: "", offset: selection[3] };
      } else if (!focused || !insertion?.[2] || insertion[2].length > 4096) return "failed";
      if (!destination || !live()) return "failed";
      const { applicationId, applicationRevision, until, name, processId, fingerprint, offset } = destination;
      const location = insertion?.[1] ?? offset;
      const atEnd = location && normalize(location) === "end";
      const requestedPosition = location && normalize(location) === "start" ? 0 : Number(location?.split(/\s+/)[1]);
      if (!atEnd && (location || insertion) && (!Number.isInteger(requestedPosition) || requestedPosition > 2147483647)) return "failed";
      if (until <= Date.now()) return "failed";
      // Observations are short lived. Refresh within the same lease and catalog,
      // then bind the new opaque ID to the originally selected accessibility object.
      const frame = await desktopClient.observe({ session, applicationId, applicationRevision }, options);
      const observation = frame.semantic;
      if (!live() || !observation?.revision || observation.processId !== processId || !frame.geometryRevision ||
          expires(observation.expiresAt) <= Date.now()) return "failed";
      const fields = observation.elements.filter(field => field.editable && normalize(field.name) === name);
      const field = fields[0];
      if (fields.length !== 1 || !field?.elementId || !field.windowId || !field.fingerprint ||
          (fingerprint && fingerprint !== field.fingerprint)) return "failed";
      // Use the helper's Unicode offset. Unknown lengths from older helpers
      // cannot be interpreted as empty, and a changed draft cancels the turn.
      const end = field.endOffset;
      if (destination.expectedEnd !== undefined && end !== destination.expectedEnd) return "failed";
      if (atEnd && end === undefined) return "failed";
      const position = atEnd ? end : requestedPosition;
      if (position === undefined || position > 2147483647 || (end !== undefined && position > end)) return "failed";
      const observationRevision = observation.revision;
      const geometryRevision = frame.geometryRevision;
      const resolved = await desktopClient.resolve({ session, selector: { observationRevision, windowId: field.windowId,
        name: field.name, editableOnly: true, refreshEpoch: observation.refreshEpoch } }, options);
      if (!live() || resolved.disposition !== ResolveResponse_Disposition.UNIQUE ||
          resolved.elementIds.length !== 1 || resolved.elementIds[0] !== field.elementId ||
          resolved.observationRevision !== observationRevision || resolved.geometryRevision !== geometryRevision ||
          Math.min(until, expires(observation.expiresAt), expires(resolved.expiresAt)) <= Date.now()) return "failed";
      if (selection) {
        const inferStart = !offset && end === 0;
        select({ ...destination, fingerprint: field.fingerprint,
          offset: atEnd ? `position ${end}` : inferStart ? "start" : offset,
          expectedEnd: end });
        return "applied";
      }
      if (!insertion?.[2]) return "failed";
      const commandId = crypto.randomUUID();
      dispatched = true;
      const { receipt } = await desktopClient.act({ session, commandId, geometryRevision, action: { action: {
        case: "text", value: { text: insertion[2], elementId: field.elementId, observationRevision, position }
      } } }, options);
      if (receipt?.commandId !== commandId || receipt.outcome !== "applied") {
        store.setUncertain(true, session);
        return "failed";
      }
      return live() ? "applied" : "failed";
    } catch {
      if (dispatched) store.setUncertain(true, session);
      return "failed";
    } finally { pending.current = false; }
  }
  const spokenTarget = focused && target?.spoken && target.offset
    ? { app: target.application, field: target.name, position: normalize(target.offset) === "start" ? "0" : target.offset.split(/\s+/)[1] }
    : undefined;
  const cancelSpoken = useCallback(() => {
    voiceEpoch.current++;
    select(current => current?.spoken ? undefined : current);
  }, []);
  return { route, focused, spokenTarget, cancelSpoken };
}
