import { Gamepad2, Hand, Move, PanelsTopLeft } from "lucide-react";
import { ControllerFields } from "./ControllerFields";
import { BrowserContact } from "./BrowserContact";
import { ActionMetadataSchema, NavigateDestinationType } from "@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb";
import { create, clone } from "@bufbuild/protobuf";
import { CheckFields, Numeric, Recovery, WaitFields } from "./StepControls";
import { WorkflowNodeV2Schema, type WorkflowNodeV2 } from "@vrooli/proto-types/browser-automation-studio/v1/workflows/definition_pb";
import { ArrowDown, ArrowUp, Camera, ChevronLeft, ChevronRight, CircleCheck, Clock, CopyPlus, GitBranch, ArrowLeftRight, Globe, Keyboard, List, MousePointer2, Plus, Scan, Trash2, Type, Undo2 } from "lucide-react";
import { useState } from "react";
import { Sheet } from "@/components/Feedback";
import { useTranslation } from "@/i18n";
import type { BrowserProgram, DeviceProgram, DeviceStep, Program } from "./api";
import { browserActions, browserNode, deviceActions, deviceLabel, deviceStep, isWebViewStep, deviceTarget, recordedFrame, gesturePixels, duplicate, edge, incomplete, isSequence, nameOf, reorder, sequentialEdges, targetOf } from "./model";

interface EditProps<P extends Program = Program> {
  program: P;
  edit: (next: Program) => void;
  index: number;
  locked: boolean;
}
function iconFor(kind: string) {
  switch (kind) {
    case "navigate": return Globe;
    case "text": case "input": return Type;
    case "wait": return Clock;
    case "assert": case "webview-visible": case "assert-foreground": case "semantic-assert": return CircleCheck;
    case "observe": case "screenshot": return Camera;
    case "controller": return Gamepad2;
    case "gesture": return Hand;
    case "dragDrop": return Move;
    case "frameSwitch": return PanelsTopLeft;
    case "keyboard": case "key": return Keyboard;
    case "conditional": return GitBranch;
    default: return MousePointer2;
  }
}

const coordinateLabels = {
  x: "xCoordinate", y: "yCoordinate", start_x: "startX", start_y: "startY", end_x: "endX", end_y: "endY",
} as const;
function DeviceFields({ program, edit, index, step }: EditProps<DeviceProgram> & {step: DeviceStep}) {
  const { t } = useTranslation("workbench");
  function replace(next: DeviceStep) {
    const steps = program.definition.steps.slice();
    steps[index] = next;
    edit({ ...program, definition: { ...program.definition, steps } });
  }
  const web = isWebViewStep(step.kind);
  const coords: (keyof typeof coordinateLabels)[] = step.kind === "tap" ? ["x", "y"] : step.kind === "swipe" ? ["start_x", "start_y", "end_x", "end_y"] : [];
  const number = (key: string, label: string, max?: number, min=0) => {
    const value = step.arguments[key];
    return <Numeric key={key} label={label} value={typeof value === "number" ? value : undefined} min={min} max={max}
      step={max === 1 ? 0.001 : 1} change={n => replace({ ...step, arguments: { ...step.arguments, [key]: n } })} />;
  };
  return <>
    <div className="wb-fields">
      <label className="field">{t("action")}<select value={step.kind} onChange={e => replace(deviceStep(e.target.value, step.id, web ? step : program.definition.steps[index-1]))}>
        {!deviceActions.some(a => a === step.kind) && <option value={step.kind}>{nameOf(step.kind)}</option>}
        {deviceActions.map(a => <option value={a} key={a}>{t(a)}</option>)}
      </select></label>
      {["key", "navigate", "launch", "assert-foreground", "semantic-assert", "text"].includes(step.kind) &&
        <label className="field">{t(step.kind === "text" ? "inputRef" : step.kind === "navigate" ? "simAddress" : "target")}
          <input autoComplete="off" value={step.target} onChange={e => replace({ ...step, target: e.target.value })} />
        </label>}
      {web && <>
        <label className="field">{t("webPackage")}
          <input dir="ltr" autoComplete="off" spellCheck={false} value={step.target}
            onChange={e => replace({ ...step, target: e.target.value })} />
        </label>
        {(["origin", "selector"] as const).map(key => {
          const value = step.arguments[key];
          return <label className="field" key={key}>{t(key === "origin" ? "webOrigin" : "selector")}
            <input dir="ltr" autoComplete="off" spellCheck={false} value={typeof value === "string" ? value : ""}
              onChange={e => replace({ ...step, arguments: { ...step.arguments, [key]: e.target.value } })} />
          </label>;
        })}
      </>}
      {step.kind === "wait" && number("settle_ms", t("duration"))}
      {step.kind==="semantic-assert"&&<>
        <label className="field">{t("check")}<select value={step.arguments.selected===true?"selected":"expected"}
          onChange={e=>replace({...step,arguments:e.target.value==="selected"?{selected:true}:{expected:""}})}>
          <option value="expected">{t("expectedValue")}</option>
          <option value="selected">{t("assertSelected")}</option>
        </select></label>
        {step.arguments.selected!==true&&<label className="field">{t("expectedValue")}
          <input value={typeof step.arguments.expected==="string"?step.arguments.expected:""} autoComplete="off"
            onChange={e=>replace({...step,arguments:{expected:e.target.value}})}/>
        </label>}
      </>}
      {step.kind === "swipe" && number("duration_ms", t("duration"))}
      {coords.map(k => number(k, t(coordinateLabels[k]), 1))}
    </div>
    {web && <small>{t("webHint")}</small>}
    {step.kind === "navigate" && <small>{t("simAddressHint")}</small>}
    {step.kind === "semantic-assert" && <small>{t("semanticHint")}</small>}
    {step.kind === "controller" && <ControllerFields step={step} device={program.device_id} replace={replace} />}
    {!!coords.length && <small>{t("coordinates")}</small>}
    {!!coords.length&&<details className="wb-details">
      <summary>{t("expectedScreen")}</summary>
      <div className="wb-fields">{number("width",t("width"),undefined,1)}{number("height",t("height"),undefined,1)}</div>
      <small>{t("expectedScreenHint")}</small>
    </details>}
    {recordedFrame(step) && <small>{t("recordedFrame", {size:recordedFrame(step)})}</small>}
    {step.kind === "text" && <small>{t("inputHint", { example: "{{value}}" })}</small>}
    <details className="wb-details"><summary>{t("timing")}</summary><div className="wb-fields">
      <Numeric label={t("timeout")} value={step.timeout_ms} change={n => replace({ ...step, timeout_ms: n })} />
      {!web && step.kind !== "controller" && step.kind !== "navigate" && <Numeric label={t("retryCount")} value={step.retry_budget ?? 0} max={3} change={n => replace({ ...step, retry_budget: n })} />}
    </div></details>
  </>;
}

function BrowserFields({ program, edit, index, node, locked }: EditProps<BrowserProgram> & {node: WorkflowNodeV2}) {
  const { t } = useTranslation("workbench");
  const flow = program.definition;
  const params = node.action?.params;
  const kind = params?.case ?? "needs-review";
  const scenario = params?.case==="navigate" && (!!params.value.scenario || params.value.destinationType===NavigateDestinationType.SCENARIO);
  const sequence = isSequence(flow);
  function replace(next: WorkflowNodeV2, rebuild = false) {
    const nodes = flow.nodes.slice();
    nodes[index] = next;
    edit({ ...program, definition: { ...flow, nodes, edges: rebuild ? sequentialEdges(nodes, flow.edges, flow.nodes) : flow.edges } });
  }
  const change = (apply: (n: WorkflowNodeV2) => void) => {
    const n = clone(WorkflowNodeV2Schema, node);
    apply(n); replace(n);
  };
  function setTarget(text: string) {
    change(n => {
      const p = n.action?.params;
      switch (p?.case) {
        case "navigate": if (scenario) p.value.scenarioPath = text; else p.value.url = text; break;
        case "click": case "hover": case "input": case "assert": case "focus": case "blur": p.value.selector = text; break;
        case "keyboard": p.value.key = text; break;
        case "conditional": if (p.value.expression !== undefined) p.value.expression = text;
          else if (p.value.variable !== undefined) p.value.variable = text;
          else p.value.selector = text;
          break;
      }
    });
  }
  const nextNode = flow.nodes[index + 1];
  const paths = flow.edges.filter(e => e.source === node.id);
  const primary = paths.find(e => e.target === nextNode?.id)?.label ?? "true";
  const alternate = primary === "true" ? "false" : "true";
  const alternateTarget = paths.find(e => e.label === alternate)?.target;
  return <>
    <div className="wb-fields">
      <label className="field">{t("action")}<select value={kind} disabled={locked || !sequence}
        onChange={e => replace(browserNode(e.target.value, node.id), true)}>
        {!browserActions.some(a => a === kind) && <option value={kind}>{nameOf(kind)}</option>}
        {browserActions.map(a => <option value={a} key={a}>{t(a)}</option>)}
      </select></label>
      {params?.case === "wait" && <WaitFields wait={params.value} change={change} />}
      {params?.case==="navigate" && <>
        <label className="field">{t("navigationType")}
          <select value={scenario?"scenario":"url"} onChange={e=>change(n=>{
            const p=n.action?.params;
            if(p?.case!=="navigate")return;
            const local=e.target.value==="scenario";
            p.value.destinationType=local?NavigateDestinationType.SCENARIO:NavigateDestinationType.URL;
            p.value.url="";p.value.scenario=local?"":undefined;p.value.scenarioPath=local?"/":undefined;
          })}><option value="url">{t("url")}</option><option value="scenario">{t("localScenario")}</option></select>
        </label>
        {scenario&&<label className="field">{t("scenarioName")}
          <input dir="ltr" autoComplete="off" value={params.value.scenario??""} onChange={e=>change(n=>{
            const p=n.action?.params;if(p?.case==="navigate")p.value.scenario=e.target.value;
          })}/><small>{t("scenarioExample")}</small>
        </label>}
      </>}
      {["navigate", "click", "input", "assert", "keyboard", "conditional", "hover", "focus", "blur"].includes(kind) &&
        <label className="field">{params?.case === "navigate" ? t(scenario ? "scenarioRoute" : "url") :
          kind === "keyboard" || kind === "conditional" ? t("target") : t("selector")}
          <input dir="auto" autoComplete="off" value={params?.case === "navigate" && scenario ? params.value.scenarioPath ?? "" : params?.case === "click" ? params.value.selector : targetOf(node)}
            onChange={e => setTarget(e.target.value)} />
        </label>}
      <BrowserContact node={node} change={change}/>
      {params?.case === "input" &&
        <label className="field">{t("value")}<input autoComplete="off" value={params.value.value}
          onChange={e => change(n => { const p = n.action?.params; if (p?.case === "input") p.value.value = e.target.value; })} />
        </label>}
      {params?.case === "assert" && <CheckFields check={params.value} change={change} />}
      {params?.case === "scroll" && (["deltaX", "deltaY"] as const).map(k =>
        <Numeric key={k} label={k} value={params.value[k]} min={-120000} change={v => change(n => {
          const p = n.action?.params; if (p?.case === "scroll") p.value[k] = v;
        })} />)}
      {kind === "conditional" && sequence && <>
        <span>{t(primary === "true" ? "yes" : "no")} · {nextNode ? t("selectStep", { value: index + 2 }) : t("stop")}</span>
        <label className="field">{t(alternate === "true" ? "yes" : "no")}<select value={alternateTarget ?? ""} onChange={e => {
          const edges = flow.edges.filter(item => !(item.source === node.id && item.label === alternate));
          if (e.target.value) edges.push(edge(node.id, e.target.value, alternate));
          edit({ ...program, definition: { ...flow, edges } });
        }}>
          <option value="">{t("stop")}</option>
          {flow.nodes.slice(index + 1).map((item, i) =>
            <option key={item.id} value={item.id}>{t("selectStep", { value: i + index + 2 })} · {targetOf(item)}</option>)}
        </select></label>
        {nextNode && <button onClick={() => {
          const edges = flow.edges.map(e => e.source !== node.id ? e : { ...e, label: e.label === "true" ? "false" : "true" });
          edit({ ...program, definition: { ...flow, edges } });
        }}><ArrowLeftRight size={17}/>{t("swapBranches")}</button>}
      </>}
    </div>
    {params?.case === "input" && <small>{t("inputHint", { example: "{{value}}" })}</small>}
    {node.action && <label className="field">{t("stepName")}
      <input value={node.action.metadata?.label ?? ""} maxLength={120} autoComplete="off" placeholder={nameOf(kind)}
        onChange={e => change(n => {
          if (!n.action) return;
          n.action.metadata ??= create(ActionMetadataSchema);
          n.action.metadata.label=e.target.value || undefined;
        })}/>
    </label>}
    <Recovery change={change} node={node} />
  </>;
}

// Position the diagram in screen coordinates even in right-to-left locales.
// It visualizes the authored gesture without requiring or retaining a frame.
function Gesture({ step }: { step: DeviceStep }) {
  const { t } = useTranslation("workbench");
  const a = step.arguments;
  const swipe = step.kind === "swipe";
  const recorded = recordedFrame(step);
  const width = recorded ? Number(a.width) : 1;
  const height = recorded ? Number(a.height) : 1;
  const scale = 172 / Math.max(width, height);
  const w = width * scale, h = height * scale;
  const x = Number(swipe ? a.start_x : a.x) * w, y = Number(swipe ? a.start_y : a.y) * h;
  const endX = Number(a.end_x) * w, endY = Number(a.end_y) * h;
  const angle = Math.atan2(endY - y, endX - x) * 180 / Math.PI;
  return <div className="wb-gesture">
    <svg aria-hidden="true" viewBox={[-12,-12,w+24,h+24].join(" ")} width={w+24} height={h+24}>
      <rect width={w} height={h} rx={8} fill="#0a2720" fillOpacity=".82" stroke="#9ecbbf" strokeWidth="1.5"/>
      <path d={`M0 ${h/2} H${w} M${w/2} 0 V${h}`} stroke="#b0dec8" strokeOpacity=".44" strokeDasharray="2 4"/>
      {swipe && <g stroke="currentColor" strokeWidth={2.5} fill="none" strokeLinecap="round" strokeLinejoin="round">
        <line x1={x} y1={y} x2={endX} y2={endY}/>
        <path transform={`translate(${endX} ${endY}) rotate(${angle})`} d="M-8 -6 L0 0 L-8 6"/>
      </g>}
      <circle cx={x} cy={y} r={9} fill="currentColor" fillOpacity=".22" stroke="currentColor"/>
      <circle cx={x} cy={y} r={3} fill="currentColor"/>
    </svg>
    <div>
      <strong>{nameOf(step.kind)}</strong>
      <span dir="ltr">{gesturePixels(step)??deviceTarget(step)}</span>
      {recorded && <div>{t("screenPixels", { size:recorded })}{swipe && " · "+t("ms",{value:Number(a.duration_ms) || 300})}</div>}
    </div>
  </div>;
}

export function Steps({ program, edit, locked, index, select, undo }: EditProps & { select: (i: number) => void; undo?: () => void }) {
  const { t } = useTranslation("workbench");
  const [open, setOpen] = useState<"list" | "insert">();
  const [before, setBefore] = useState(false);
  const steps = program.kind === "browser" ? program.definition.nodes.map(n =>
    ({ id: n.id, kind: n.action?.params.case ?? "needs-review", target: targetOf(n) })) :
    program.definition.steps.map(s => ({ id: s.id, kind: s.kind, target: deviceTarget(s) }));
  const missing = incomplete(program);
  const step = steps[index];
  const node = program.kind === "browser" ? program.definition.nodes[index] : undefined;
  const device = program.kind === "device" ? program.definition.steps[index] : undefined;
  const Icon = iconFor(step?.kind ?? "");
  const sequence = program.kind === "device" || isSequence(program.definition);
  const editable = !locked && sequence;
  const insert = (kind: string) => {
    const at = Math.min(index + (before ? 0 : 1), steps.length);
    if (program.kind === "browser") {
      const nodes = program.definition.nodes.slice();
      nodes.splice(at, 0, browserNode(kind));
      edit({ ...program, definition: { ...program.definition, nodes, edges: sequentialEdges(nodes, program.definition.edges, program.definition.nodes) } });
    } else {
      const list = program.definition.steps.slice();
      list.splice(at, 0, deviceStep(kind, undefined, list[at-1]));
      edit({ ...program, definition: { ...program.definition, steps: list } });
    }
    select(at); setBefore(false); setOpen(undefined);
  };
  function move(delta: number) {
    const next = reorder(program, index, delta);
    if (next === program) return;
    edit(next);
    select(Math.max(0, Math.min(index + delta, steps.length - (delta ? 1 : 2))));
  }
  const list = <div className="wb-sequence">
    <div className="row">
      <h3 className="grow">{t("sequence")} <small>· {steps.length}</small></h3>
      {editable && <button className="ghost" onClick={() => setOpen("insert")}><Plus size={16} />{t("insert")}</button>}
    </div>
    {steps.map((item, i) => {
      const Glyph = iconFor(item.kind);
      return <button key={item.id} className="wb-step" data-kind={item.kind} aria-pressed={i === index}
        onClick={() => { select(i); setOpen(undefined); }}>
        <small>{String(i + 1).padStart(2, "0")}</small>
        <span className="wb-glyph"><Glyph size={19} /></span>
        <span className="grow"><strong>{nameOf(item.kind)}</strong><small>{missing.includes(i) ? t("needsReview") : item.target}</small></span>
        <ChevronRight size={14} className="back-arrow" />
      </button>;
    })}
  </div>;
  return <div className="wb-editor">
    <aside className="wb-desktop panel">{list}</aside>
    <div className="stack">
      {step ? <>
        <div className="wb-preview">
          <div className="row"><Scan size={16} /><span className="grow">{t("preview")}</span>
            <button className="wb-mobile ghost" onClick={() => setOpen("list")}><List size={17} />{t("steps")}</button>
            <span className="wb-desktop">{deviceLabel(program.device_id) || t(program.kind)}</span>
          </div>
          <div className="wb-stage">
            {device && (device.kind === "tap" || device.kind === "swipe") && !missing.includes(index)
              ? <Gesture step={device}/> : <>
                <Icon size={34} aria-hidden />
                <strong>{node?.action?.metadata?.label || nameOf(step.kind)}</strong>
                <span>{step.target || t("selectStep", { value: index + 1 })}</span>
              </>}
          </div>
          <div className="row">
            <button className="ghost icon" aria-label={t("previousStep")} disabled={!index} onClick={() => select(index - 1)}><ChevronLeft className="back-arrow" size={17} /></button>
            <div className="wb-bars grow" aria-hidden>{steps.map((s, i) => <span key={s.id} data-active={i <= index} />)}</div>
            <button className="ghost icon" aria-label={t("nextStep")} disabled={index >= steps.length - 1} onClick={() => select(index + 1)}><ChevronRight className="back-arrow" size={17} /></button>
            <span>{index + 1} / {steps.length}</span>
          </div>
        </div>
        <div className="panel stack">
          <div className="row"><span className="wb-glyph"><Icon size={19} /></span><h3 className="grow">{nameOf(step.kind)} <small>· {t("selectStep", { value: index + 1 })}</small></h3>
            {editable && <>
              <button className="ghost icon" disabled={!index} aria-label={t("moveUp")} onClick={() => move(-1)}><ArrowUp size={17} /></button>
              <button className="ghost icon" disabled={index >= steps.length - 1} aria-label={t("moveDown")} onClick={() => move(1)}><ArrowDown size={17} /></button>
            </>}
          </div>
          {missing.includes(index) && <p className="wb-hint">{t("missingTarget")}</p>}
          {!sequence && <p className="muted">{t("advancedGraph")}</p>}
          <fieldset key={step.id} disabled={locked} className="stack">
            {node && program.kind === "browser" && <BrowserFields program={program} edit={edit} node={node} index={index} locked={locked} />}
            {device && program.kind === "device" && <DeviceFields program={program} edit={edit} step={device} index={index} locked={locked} />}
          </fieldset>
          {!locked && <div className="row wrap">
            {editable && <button onClick={() => setOpen("insert")}><Plus size={16} />{t("insertStep")}</button>}
            {editable && <button className="ghost" onClick={() => {
              edit(duplicate(program,index)); select(index+1);
            }}><CopyPlus size={16}/>{t("duplicate")}</button>}
            {undo && <button className="ghost" onClick={undo}><Undo2 size={16} />{t("undo")}</button>}
            {editable && <button className="ghost danger icon" aria-label={t("removeStep")} onClick={() => move(0)}><Trash2 size={16} /></button>}
          </div>}
        </div>
      </> : <div className="panel blank">
        <h2>{t("noSteps")}</h2>
        {editable && <button className="primary" onClick={() => setOpen("insert")}><Plus size={16} />{t("insert")}</button>}
        {undo && <button className="ghost" onClick={undo}><Undo2 size={16} />{t("undo")}</button>}
      </div>}
    </div>
    {open && <Sheet title={t(open === "insert" ? "insert" : "steps")} close={() => { setOpen(undefined); setBefore(false); }}>
      {open === "list" ? list : <div className="stack">
        {!!steps.length && <div className="segments">
          <button className="ghost" aria-pressed={!before} onClick={() => setBefore(false)}>{t("insertAfter")}</button>
          <button className="ghost" aria-pressed={before} onClick={() => setBefore(true)}>{t("insertBefore")}</button>
        </div>}
        <div className="wb-fields">{(program.kind === "browser" ? browserActions : deviceActions).map(k => {
        const Glyph = iconFor(k);
        return <button className="menurow" key={k} onClick={() => insert(k)}><Glyph size={17} />{t(k)}</button>;
      })}</div></div>}
    </Sheet>}
  </div>;
}
