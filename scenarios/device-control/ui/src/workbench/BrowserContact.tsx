import { create } from "@bufbuild/protobuf";
import {
  FrameSwitchAction, GestureParamsSchema, GestureType, SwipeDirection,
  type DragDropParams, type GestureParams,
} from "@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb";
import type { WorkflowNodeV2 } from "@vrooli/proto-types/browser-automation-studio/v1/workflows/definition_pb";
import { useTranslation } from "@/i18n";
import { Numeric } from "./StepControls";
import { directions, targetOf, touchKinds } from "./model";

type Change = (apply: (node: WorkflowNodeV2) => void) => void;

export function BrowserContact({node, change}: {node: WorkflowNodeV2; change: Change}) {
  const { t } = useTranslation("workbench");
  const p = node.action?.params;
  switch (p?.case) {
    case "click":
      return <label className="field">{t("clickCount")}
        <select value={p.value.clickCount ?? 1} onChange={e => change(n => {
          const params = n.action?.params;
          if (params?.case === "click") params.value.clickCount = Number(e.target.value);
        })}>
          <option value={1}>{t("singleClick")}</option>
          <option value={2}>{t("doubleClick")}</option>
          <option value={3}>{t("tripleClick")}</option>
        </select>
      </label>;
    case "frameSwitch":
      return p.value.action === FrameSwitchAction.ENTER && p.value.selector != null
        ? <label className="field">{t("frameSelector")}
            <input dir="ltr" autoComplete="off" value={p.value.selector} onChange={e => change(n => {
              const params = n.action?.params;
              if (params?.case === "frameSwitch") params.value.selector = e.target.value;
            })} />
          </label>
        : <span>{targetOf(node)}</span>;
    case "dragDrop":
      return <DragFields drag={p.value} change={change}/>;
    case "gesture":
      return <GestureFields gesture={p.value} change={change}/>;
    default:
      return null;
  }
}

function DragFields({drag, change}: {drag:DragDropParams; change: Change}) {
  const {t} = useTranslation("workbench");
  function update(apply:(d:DragDropParams) => void) {
    change(n => {
      const params = n.action?.params;
      if (params?.case === "dragDrop") apply(params.value);
    });
  }
  const relative = !drag.targetSelector && (drag.offsetX !== undefined || drag.offsetY !== undefined);
  const axes = relative ? ["offsetX","offsetY"] as const : ["targetOffsetX","targetOffsetY"] as const;
  return <>
    <label className="field">{t("dragSource")}
      <input dir="ltr" autoComplete="off" value={drag.sourceSelector}
        onChange={e => update(d => { d.sourceSelector = e.target.value; })}/>
    </label>
    {!relative && <label className="field">{t("dropTarget")}
      <input dir="ltr" autoComplete="off" value={drag.targetSelector ?? ""}
        onChange={e => update(d => { d.targetSelector = e.target.value; })}/>
    </label>}
    {axes.map((axis, i) => <Numeric key={axis} label={t(i === 0 ? "offsetX" : "offsetY")}
      min={-8192} max={8192} value={drag[axis] ?? 0} change={v => update(d => { d[axis] = v; })}/>)}
    <small>{t(relative ? "offsetFromSource" : "offsetFromTarget")}</small>
  </>;
}

function GestureFields({gesture:g, change}: {gesture:GestureParams; change:Change}) {
  const {t} = useTranslation("workbench");
  function update(apply:(params:GestureParams) => void) {
    change(n => {
      const params = n.action?.params;
      if (params?.case === "gesture") apply(params.value);
    });
  }
  const swipe = g.gestureType === GestureType.SWIPE;
  const hold = g.gestureType === GestureType.LONG_PRESS;
  if (!touchKinds.some(([kind]) => kind === g.gestureType)) return <span>{GestureType[g.gestureType]}</span>;
  return <>
    <label className="field">{t("gesture")}
      <select value={g.gestureType} onChange={e => change(n => {
        const params = n.action?.params;
        if (params?.case !== "gesture") return;
        const gestureType = touchKinds.find(([kind]) => String(kind) === e.target.value)?.[0];
        if (!gestureType) return;
        const generated = !g.traceLabel || ["swipe","long-press","double-tap"].includes(g.traceLabel);
        const label = gestureType === GestureType.LONG_PRESS ? "long-press" : gestureType === GestureType.DOUBLE_TAP ? "double-tap" : "swipe";
        params.value = create(GestureParamsSchema, { gestureType, selector: g.selector, traceLabel:generated ? label : g.traceLabel,
          ...(gestureType === GestureType.SWIPE && { direction:SwipeDirection.UP, distance:120, durationMs:300 }),
          ...(gestureType === GestureType.LONG_PRESS && { durationMs:650 }),
        });
      })}>
        {touchKinds.map(([kind,key]) => <option key={kind} value={kind}>{t(key)}</option>)}
      </select>
    </label>
    <label className="field">{t("selector")}
      <input dir="ltr" autoComplete="off" value={g.selector ?? ""} placeholder={g.selector === undefined ? t("viewportCenter") : undefined}
        onChange={e => update(p => { p.selector = e.target.value; })}/>
    </label>
    {swipe && <>
      <label className="field">{t("swipeDirection")}
        <select value={g.direction} onChange={e => update(p => {p.direction = Number(e.target.value);})}>
          {directions.map(([dir,key]) => <option key={dir} value={dir}>{t(key)}</option>)}
        </select>
      </label>
      <Numeric label={t("swipeDistance")} value={g.distance} min={1} max={8192}
        change={v => update(p => { p.distance = v; })}/>
    </>}
    {(swipe || hold) && <Numeric key={g.gestureType} label={t("duration")} value={g.durationMs}
      min={hold ? 500 : 1} max={4000} change={v => update(p => { p.durationMs = v; p.stepDelayMs = undefined; })}/>}
    <small>{t(swipe ? "swipeHint" : "touchHint")}</small>
  </>;
}
