import type { KeyboardEvent } from "react";
import type { Step } from "../api/steps";
import type { Editor } from "./useEditor";

export function coords(point:unknown) {
  const [x=.5,y=.5]=typeof point==="string" && point ? point.split(",").map(Number) : [];
  return {x,y};
}

type Role = "target" | "source";

export function pickFace(editor:Editor,role:Role,x:number,y:number) {
  const unit=(n:number)=>Math.round(Math.min(1,Math.max(0,n))*100000)/100000;
  editor.patch({params:{...editor.step?.params,[role+"_point"]:[unit(x),unit(y)].join(","),
    [role+"_face"]:0,...(role==="target"?{all_faces:false}:{})}});
}

export function moveFace(event:KeyboardEvent,editor:Editor,role:Role) {
  if (!["ArrowUp","ArrowDown","ArrowLeft","ArrowRight"].includes(event.key)) return;
  event.preventDefault();
  event.stopPropagation();
  const {x,y}=coords(editor.step?.params?.[role+"_point"]);
  const delta=event.shiftKey ? .1 : .01;
  pickFace(editor,role,x+(event.key==="ArrowLeft"?-delta:event.key==="ArrowRight"?delta:0),
    y+(event.key==="ArrowUp"?-delta:event.key==="ArrowDown"?delta:0));
}

export function reverseFaces(step:Step,original:string,previous?:Step):Partial<Step> {
  const {source_point,target_point,source_face,target_face,...rest}=step.params??{};
  const from=step.from || (!step.input_ref ? previous?.id : undefined);
  return {
    input_ref:step.reference_ref,from:step.reference_step,
    reference_ref:from && from!=="original"?undefined:step.input_ref || original,
    reference_step:from==="original"?undefined:from,
    params:{...rest,source_point:target_point,target_point:source_point,
      source_face:target_face,target_face:source_face,all_faces:false},
  };
}
