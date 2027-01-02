import { isHold } from "./controller";
import { formatController } from "@/live/controller";
import { clone, create, toJsonString } from "@bufbuild/protobuf";
import { ActionType, ConditionalType, FrameSwitchAction, GestureType, NavigateDestinationType, SwipeDirection, WaitState } from "@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb";
import { AssertionMode } from "@vrooli/proto-types/browser-automation-studio/v1/base/shared_pb";
import {
  WorkflowDefinitionV2Schema, WorkflowNodeV2Schema, WorkflowEdgeV2Schema,
  type WorkflowDefinitionV2, type WorkflowNodeV2, type WorkflowEdgeV2,
} from "@vrooli/proto-types/browser-automation-studio/v1/workflows/definition_pb";
import { i18n } from "@/i18n";
import type { BrowserProgram, DeviceProgram, DeviceStep, Program } from "./api";

export const browserActions = ["navigate", "click", "input", "wait", "assert", "scroll", "keyboard", "hover", "dragDrop", "gesture", "screenshot", "conditional"] as const;
export const touchKinds = [
  [GestureType.SWIPE, "swipe"],
  [GestureType.LONG_PRESS, "longPress"],
  [GestureType.DOUBLE_TAP, "doubleTap"],
] as const;
export const directions = [
  [SwipeDirection.UP, "directionUp"], [SwipeDirection.RIGHT, "directionRight"],
  [SwipeDirection.DOWN, "directionDown"], [SwipeDirection.LEFT, "directionLeft"],
] as const;
export const deviceActions = [
  "observe", "navigate", "key", "tap", "swipe", "controller", "text", "wait", "launch", "assert-foreground", "assert-frame-different",
  "semantic-assert", "webview-visible", "webview-click", "media-play", "media-pause", "media-stop", "media-next", "media-previous",
] as const;
export function nameOf(kind: string) {
  if (kind === "frameSwitch") return i18n.t("workbench:frameSwitch");
  const key = [...browserActions, ...deviceActions].find(k => k === kind);
  return key ? i18n.t(key, { ns: "workbench" }) : kind === "needs-review" ? i18n.t("workbench:needsReview") : kind;
}

export type BrowserAction = typeof browserActions[number];
export function isWebViewStep(kind: string) {
  return kind === "webview-visible" || kind === "webview-click";
}

export function deviceStep(kind: string, id: string = crypto.randomUUID(), previous?: DeviceStep): DeviceStep {
  if (isWebViewStep(kind)) {
    const sameApp = previous && isWebViewStep(previous.kind) ? previous : undefined;
    return {
      id, kind, timeout_ms: 12_000, target: sameApp?.target ?? "",
      arguments: { origin: sameApp?.arguments.origin ?? "", selector: "" },
    };
  }
  let args: Record<string, unknown> = {};
  if (kind === "controller") return {id,kind,target:"",timeout_ms:12_000,arguments:{duration_ms:250}};
  if (kind === "wait") args = { settle_ms: 500 };
  if (kind === "tap") args = { x: 0.5, y: 0.5 };
  if (kind === "swipe") args = { start_x: 0.5, start_y: 0.8, end_x: 0.5, end_y: 0.2, duration_ms: 300 };
  const target = kind === "text" ? "{{value}}" : "";
  return { id, kind, target, arguments: args, timeout_ms: 10_000 };
}
export function browserNode(kind: string, id: string = crypto.randomUUID()): WorkflowNodeV2 {
  const build = (action: Parameters<typeof create<typeof WorkflowNodeV2Schema>>[1]) => create(WorkflowNodeV2Schema, { ...action, id });
  switch (kind) {
    case "navigate": return build({ action: { type: ActionType.NAVIGATE, params: { case: "navigate", value: { destinationType: NavigateDestinationType.URL } } } });
    case "click": return build({ action: { type: ActionType.CLICK, params: { case: "click", value: {} } } });
    case "dragDrop": return build({action:{type:ActionType.DRAG_DROP, params:{case:"dragDrop",value:{}}}});
    case "gesture": return build({action:{type:ActionType.GESTURE, params:{case:"gesture",value:{
      gestureType:GestureType.SWIPE, selector:"", direction:SwipeDirection.UP, distance:120, durationMs:300, traceLabel:"swipe",
    }}}});
    case "input": return build({ action: { type: ActionType.INPUT, params: { case: "input", value: { value: "{{value}}" } } } });
    case "wait": return build({ action: { type: ActionType.WAIT, params: { case: "wait", value: { waitFor: { case: "durationMs", value: 500 } } } } });
    case "assert": return build({ action: { type: ActionType.ASSERT, params: { case: "assert", value: { mode: AssertionMode.VISIBLE } } } });
    case "scroll": return build({ action: { type: ActionType.SCROLL, params: { case: "scroll", value: { deltaY: 300 } } } });
    case "keyboard": return build({ action: { type: ActionType.KEYBOARD, params: { case: "keyboard", value: {} } } });
    case "hover": return build({ action: { type: ActionType.HOVER, params: { case: "hover", value: {} } } });
    case "screenshot": return build({ action: { type: ActionType.SCREENSHOT, params: { case: "screenshot", value: {} } } });
    case "conditional": return build({ action: { type: ActionType.CONDITIONAL, params: { case: "conditional", value: { conditionType: ConditionalType.ELEMENT } } } });
    default: return build({});
  }
}

export const edge = (source: string, target: string, label?: string) =>
  create(WorkflowEdgeV2Schema, { id: crypto.randomUUID(), source, target, label });

// The visual editor accepts a contiguous path with optional forward skips.
// Whichever branch continues to the next step remains that branch on reorder.
// Advanced graphs retain their full native definition and use source editing.
export function isSequence(flow: WorkflowDefinitionV2) {
  const order = new Map(flow.nodes.map((n, i) => [n.id, i]));
  if (order.size !== flow.nodes.length) return false;
  const continuation = new Set<string>(), seen = new Map<string,Set<string>>();
  for (const e of flow.edges) {
    const from = order.get(e.source), to = order.get(e.target);
    if (from === undefined || to === undefined || e.sourceHandle || e.targetHandle || to <= from) return false;
    const branch = flow.nodes[from]?.action?.params.case === "conditional";
    if (branch ? (e.label !== "true" && e.label !== "false") : !!e.label) return false;
    const labels = seen.get(e.source) ?? new Set<string>();
    if (labels.has(e.label ?? "")) return false;
    labels.add(e.label ?? "");
    seen.set(e.source,labels);
    if (to === from + 1) continuation.add(e.source);
  }
  return continuation.size === Math.max(0, flow.nodes.length - 1);
}

export function sequentialEdges(nodes: WorkflowNodeV2[], old: WorkflowEdgeV2[], before = nodes) {
  const next = new Map(before.map((node,i) => [node.id,before[i+1]?.id]));
  const branches = new Map<string, WorkflowEdgeV2[]>();
  for (const e of old) {
    const edges = branches.get(e.source) ?? [];
    edges.push(e);
    branches.set(e.source,edges);
  }
  const ids = new Set(nodes.map(n => n.id));
  return nodes.flatMap((node,i) => {
    const following = nodes[i+1];
    const conditional = node.action?.params.case === "conditional";
    const outgoing = branches.get(node.id) ?? [];
    const main = outgoing.find(e => e.target === next.get(node.id));
    const label = conditional ? main?.label || "true" : undefined;
    const result: WorkflowEdgeV2[] = [];
    if (following) result.push(main?.target === following.id && (main.label || undefined) === label
      ? main : edge(node.id, following.id, label));
    if (conditional) result.push(...outgoing.filter(e => e !== main && !!e.label && ids.has(e.target)));
    return result;
  });
}

export function duplicate(program: Program, index: number): Program {
  const id = crypto.randomUUID();
  if (program.kind === "device") {
    const steps = program.definition.steps.slice(), current = steps[index];
    if (!current) return program;
    const copied = structuredClone(current);
    copied.id = id;
    delete copied.idempotency_key;
    steps.splice(index + 1, 0, copied);
    return { ...program, definition: { ...program.definition, steps } };
  }
  const flow = program.definition, current = flow.nodes[index];
  if (!current || !isSequence(flow)) return program;
  const nodes = flow.nodes.slice();
  const copied = clone(WorkflowNodeV2Schema, current);
  copied.id = id;
  nodes.splice(index + 1, 0, copied);
  const edges = sequentialEdges(nodes, flow.edges, flow.nodes);
  if (current.action?.params.case === "conditional") {
    const branch = edges.find(e => e.source === current.id && e.target === copied.id);
    for (const e of flow.edges.filter(e => e.source === current.id)) {
      if (e.label === branch?.label) {
        const main = edges.find(item => item.source === copied.id);
        if (main) main.label = e.label;
      } else edges.push(edge(copied.id, e.target, e.label));
    }
  }
  return { ...program, definition: { ...flow, nodes, edges } };
}

export const waitStates = {
  [WaitState.VISIBLE]: "assertVisible", [WaitState.HIDDEN]: "assertHidden",
  [WaitState.ATTACHED]: "assertExists", [WaitState.DETACHED]: "assertNotExists",
} as const;

export const assertionChoices = {
  [AssertionMode.EXISTS]: "assertExists",
  [AssertionMode.NOT_EXISTS]: "assertNotExists",
  [AssertionMode.VISIBLE]: "assertVisible",
  [AssertionMode.HIDDEN]: "assertHidden",
  [AssertionMode.TEXT_EQUALS]: "textEquals",
  [AssertionMode.TEXT_CONTAINS]: "textContains",
  [AssertionMode.ATTRIBUTE_EQUALS]: "attributeEquals",
  [AssertionMode.ATTRIBUTE_CONTAINS]: "attributeContains",
} as const;
export const attributeCheck = (mode: AssertionMode) =>
  mode === AssertionMode.ATTRIBUTE_EQUALS || mode === AssertionMode.ATTRIBUTE_CONTAINS;
export const expectedCheck = (mode: AssertionMode) =>
  attributeCheck(mode) || mode === AssertionMode.TEXT_EQUALS || mode === AssertionMode.TEXT_CONTAINS;

export function browserProgram(name: string, nodes = [browserNode("navigate")]): BrowserProgram {
  return {
    id: crypto.randomUUID(), name, version: 0, device_id: "", recording_id: "", updated_at: 0, step_count: nodes.length, kind: "browser",
    definition: create(WorkflowDefinitionV2Schema, { nodes, edges: sequentialEdges(nodes, []), settings: { viewportWidth: 1440, viewportHeight: 900 } }),
  };
}
export function deviceProgram(name: string, steps = [deviceStep("observe")]): DeviceProgram {
  return {
    id: crypto.randomUUID(), name, version: 0, device_id: "", recording_id: "", updated_at: 0, step_count: steps.length, kind: "device",
    definition: { steps },
  };
}

export function targetOf(n: WorkflowNodeV2): string {
  const p = n.action?.params;
  switch (p?.case) {
    case "navigate": return p.value.scenario ? p.value.scenario + (p.value.scenarioPath ?? "") : p.value.url;
    case "click": return (p.value.clickCount ?? 1) > 1 ? p.value.selector + " ×" + String(p.value.clickCount) : p.value.selector;
    case "input": case "hover": case "assert": case "focus": case "blur": return p.value.selector ?? "";
    case "dragDrop": {
      const d = p.value;
      const x = d.targetSelector ? d.targetOffsetX : d.offsetX;
      const y = d.targetSelector ? d.targetOffsetY : d.offsetY;
      const offset = x || y ? i18n.t("workbench:screenPixels", { size: [x ?? 0, y ?? 0].join(", ") }) : "";
      return [d.sourceSelector, "→", d.targetSelector, offset].filter(Boolean).join(" ");
    }
    case "gesture": {
      const g = p.value;
      const label = touchKinds.find(([kind]) => kind === g.gestureType)?.[1];
      const direction = directions.find(([dir]) => dir === g.direction)?.[1];
      return [
        label ? i18n.t(label,{ns:"workbench"}) : GestureType[g.gestureType],
        g.selector ?? i18n.t("workbench:viewportCenter"),
        direction && i18n.t(direction,{ns:"workbench"}),
        g.distance && i18n.t("workbench:screenPixels",{size:String(g.distance)}),
        g.durationMs && i18n.t("workbench:ms",{value:g.durationMs}),
      ].filter(Boolean).join(" · ");
    }
    case "frameSwitch": return p.value.action === FrameSwitchAction.ENTER
      ? p.value.selector ?? p.value.frameId ?? p.value.frameUrl ?? ""
      : i18n.t(p.value.action === FrameSwitchAction.PARENT ? "workbench:frameParent" : "workbench:frameTop");
    case "wait": return String(p.value.waitFor.value ?? "");
    case "keyboard": return p.value.key ?? p.value.keys.join(" ");
    case "conditional": return p.value.selector ?? p.value.expression ?? p.value.variable ?? "";
    case "scroll": return [p.value.deltaX ?? 0, p.value.deltaY ?? 0].join(", ");
    default: return n.action?.metadata?.label ?? "";
  }
}

// Keep the immutable ID for selection, routing and diagnostics. A guest's
// suffix is a display aid when several temporary targets share one name.
export function deviceLabel(id: string) {
  return /^emulator-avd-[a-f0-9]{32}$/.test(id)
    ? i18n.t("workbench:androidEmulator") + " · " + id.slice(-8) : id;
}

export function recordedFrame(s: DeviceStep) {
  const {width, height} = s.arguments;
  if ((s.kind !== "tap" && s.kind !== "swipe") || typeof width !== "number" || typeof height !== "number" ||
    !Number.isInteger(width) || !Number.isInteger(height) || width <= 0 || height <= 0) return;
  return String(width) + " × " + String(height);
}

// Use the Android adapter's normalized-to-pixel rule for both the editor
// diagram and the list a person approves. The far edge is the last pixel.
function validCoordinates(s: DeviceStep) {
  const keys=s.kind==="tap"?["x","y"]:["start_x","start_y","end_x","end_y"];
  return keys.every(k=>{
    const value=s.arguments[k];
    return typeof value==="number" && Number.isFinite(value) && value>=0 && value<=1;
  });
}

export function gesturePixels(s: DeviceStep): string | undefined {
  if (!recordedFrame(s)||!validCoordinates(s)) return;
  const a=s.arguments;
  const pixel=(position:unknown,size:unknown)=>Math.min(Number(size)-1,Math.floor(Number(position)*Number(size)));
  const point=(x:unknown,y:unknown)=>[pixel(x,a.width),pixel(y,a.height)].join(", ");
  return s.kind==="tap"?point(a.x,a.y):point(a.start_x,a.start_y)+" → "+point(a.end_x,a.end_y);
}

export function deviceTarget(s: DeviceStep): string {
  const a = s.arguments;
  switch (s.kind) {
    case "webview-visible": case "webview-click":
      return [s.target, a.origin, a.selector].filter(Boolean).join(" · ");
    case "controller": return isHold(a) ? formatController(a) : i18n.t("workbench:needsReview");
    case "semantic-assert": return [s.target, a.selected===true ? i18n.t("workbench:assertSelected") :
      typeof a.expected==="string"?a.expected:""].filter(Boolean).join(" · ");
    case "tap": return [a.x, a.y].join(", ");
    case "swipe": return [a.start_x, a.start_y].join(", ") + " → " + [a.end_x, a.end_y].join(", ") + " · " + i18n.t("workbench:ms", {value: typeof a.duration_ms === "number" ? a.duration_ms : 300});
    case "wait": return String(typeof a.settle_ms === "number" ? a.settle_ms : 25) + " ms";
    default: return s.target;
  }
}
export function sourceText(p: Program) {
  return p.kind === "browser"
    ? toJsonString(WorkflowDefinitionV2Schema, p.definition, { prettySpaces: 2 })
    : JSON.stringify(p.definition, null, 2);
}
export const inputPattern = /^[A-Za-z][a-zA-Z0-9_]{0,63}$/;

export function appendInput(p: Program, inputName: string): Program {
  if (!inputPattern.test(inputName)) return p;
  const ref = "{{" + inputName + "}}";
  if (p.kind === "device") {
    return { ...p, definition: { ...p.definition, steps: [...p.definition.steps, { ...deviceStep("text"), target: ref }] } };
  }
  if (!isSequence(p.definition)) return p;
  const input = browserNode("input");
  if (input.action?.params.case === "input") input.action.params.value.value = ref;
  const nodes = [...p.definition.nodes, input];
  return { ...p, definition: { ...p.definition, nodes, edges: sequentialEdges(nodes,p.definition.edges) } };
}

export function protectedInputs(definition: WorkflowDefinitionV2) {
  return definition.nodes.some(n => n.action?.params.case === "input" && n.action.params.value.isSensitive);
}

export function inputNames(text: string) {
  const names = new Set<string>();
  for (const match of text.matchAll(/\{\{([A-Za-z][a-zA-Z0-9_]{0,63})\}\}/g)) {
    if (match[1]) names.add(match[1]);
  }
  return [...names];
}

export function parameters(p: Program) {
  const text = p.kind === "browser" ? sourceText(p) : p.definition.steps.filter(s => s.kind === "text").map(s => s.target).join("\n");
  return inputNames(text);
}

export function incomplete(p: Program): number[] {
  if (p.kind === "browser") {
    return p.definition.nodes.flatMap((n, i) => {
      const params = n.action?.params;
      if (!params?.case) return [i];
      switch (params.case) {
        case "assert":
          if (!params.value.selector.trim() || params.value.mode === AssertionMode.UNSPECIFIED) return [i];
          if (attributeCheck(params.value.mode) && !params.value.attributeName?.trim()) return [i];
          if (expectedCheck(params.value.mode) && !params.value.expected?.kind.case) return [i];
          return [];
        case "wait":
          if (!params.value.waitFor.case || (params.value.waitFor.case === "selector" && !params.value.waitFor.value.trim())) return [i];
          return [];
        case "click": return params.value.selector.trim() ? [] : [i];
        case "frameSwitch": return params.value.action !== FrameSwitchAction.ENTER || targetOf(n).trim() ? [] : [i];
        case "dragDrop": {
          const d = params.value;
          return d.sourceSelector.trim() && (d.targetSelector?.trim() || d.offsetX || d.offsetY) ? [] : [i];
        }
        case "gesture": {
          const g = params.value;
          if (g.selector !== undefined && !g.selector.trim()) return [i];
          if (g.gestureType === GestureType.SWIPE && (!g.direction || g.distance === 0)) return [i];
          return g.gestureType ? [] : [i];
        }
        case "hover": case "input": case "navigate": case "keyboard": case "conditional":
          return targetOf(n).trim() ? [] : [i];
        case "scroll": return params.value.deltaY === undefined && params.value.deltaX === undefined &&
          params.value.y === undefined && params.value.x === undefined ? [i] : [];
        default: return [];
      }
    });
  }
  let web: { index: number; app: string; origin: string } | undefined;
  return p.definition.steps.flatMap((s, i) => {
    if (isWebViewStep(s.kind)) {
      const { origin, selector } = s.arguments;
      if (!/^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$/.test(s.target) || s.target.length > 255 ||
        !!s.retry_budget || !!s.idempotency_key || Object.keys(s.arguments).length !== 2 ||
        typeof origin !== "string" || origin.length > 512 || !/^https?:\/\//.test(origin) ||
        typeof selector !== "string" || !/^(#[A-Za-z][A-Za-z0-9_-]{0,79}|\[data-testid="[A-Za-z0-9_-]{1,80}"\])$/.test(selector)) return [i];
      try {
        const url = new URL(origin);
        if (url.origin !== origin || url.port === "0") return [i];
      } catch { return [i]; }
      if (web && (web.index+1 !== i || web.app !== s.target || web.origin !== origin)) return [i];
      web = { index: i, app: s.target, origin };
      return [];
    }
    if (s.kind === "navigate" && (!publicDestination(s.target) || !!s.retry_budget || Object.keys(s.arguments).length)) return [i];
    if (s.kind === "controller" && (!isHold(s.arguments) || !!s.retry_budget || !!s.target || (s.timeout_ms > 0 && s.timeout_ms <= s.arguments.duration_ms))) return [i];
    if (s.kind === "needs-review" || !s.kind) return [i];
    if (s.kind === "text" && !/^\{\{[A-Za-z][A-Za-z_0-9]{0,63}\}\}$/.test(s.target)) return [i];
    if (["assert-foreground", "launch", "key", "semantic-assert"].includes(s.kind) && !s.target.trim()) return [i];
    if (s.kind==="semantic-assert" && s.arguments.selected!==true &&
      (typeof s.arguments.expected!=="string" || !s.arguments.expected.trim())) return [i];
    if (s.kind!=="tap"&&s.kind!=="swipe") return [];
    if (("width" in s.arguments || "height" in s.arguments) && !recordedFrame(s)) return [i];
    return validCoordinates(s)?[]:[i];
  });
}

export function reorder(p: Program, index: number, delta: number) {
  function moved<T>(items: T[]) {
    const next = items.slice();
    const [item] = next.splice(index, 1);
    if (item && delta) next.splice(index + delta, 0, item);
    return next;
  }
  if (p.kind === "browser") {
    if (!isSequence(p.definition)) return p;
    const nodes = moved(p.definition.nodes);
    const definition = { ...p.definition, nodes, edges: sequentialEdges(nodes, p.definition.edges, p.definition.nodes) };
    return isSequence(definition) ? { ...p, definition } : p;
  }
  return { ...p, definition: { ...p.definition, steps: moved(p.definition.steps) } };
}

export function publicDestination(value?: string) {
  if (!value || /[?#\\]/.test(value)) return undefined;
  try {
    const url = new URL(value);
    if (!/^https?:$/.test(url.protocol) || url.username || url.password) return undefined;
    const path = decodeURIComponent(url.pathname);
    if (path.split("/").some(segment => segment.length > 32 || /[@;=?#]/.test(segment) ||
      /^(api-key|auth|callback|challenge|confirmation|credential|invitation|invite|login-link|magic-link|oauth|password|recover|recovery|reset|reset-password|session|sso|token|verify)$/i.test(segment))) return undefined;
    return url.href;
  } catch { return undefined; }
}

