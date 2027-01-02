import { useEffect, useState } from "react";
import type { Model } from "../api/models";
import { useModels } from "../house/data";
import { Download } from "lucide-react";
import { ModelDetail } from "../house/ModelDetail";
import { SetupProgress } from "../house/Setup";
import { ongoingSetup, useJobs } from "../house/jobs";
import { modelPath, type Maker } from "./useMaker";
import type { Editor } from "./useEditor";
import "../house/toolkit.css";

// Acquisition and reattachment are identical for the editing model and
// a required review model. Neither path can submit the edit.
function useSetup(editor:Editor,model:Model,operation:string) {
  const [review, setReview] = useState(false);
  const [started, track] = useState("");
  const activity = useJobs();
  const current = ongoingSetup(activity.jobs, model.id)?.id;
  // Retain the id after it leaves the active list so the final receipt
  // refreshes readiness even when another tab started the job.
  useEffect(() => {
    if (current) track(current);
  }, [current]);
  const job = current || started;

  const manage = () => void editor.leave(modelPath(operation, model.id));
  const receipt = job ? <SetupProgress inline key={job} id={job} onRetry={() => track("")}/> :
      review && <ModelDetail model={model} operation={operation} close={() => setReview(false)}
        freeSpace={manage} onStudioStart={id => { track(id); setReview(false); }}/>;
  return {job,receipt,manage,loading:activity.isLoading,open:()=>setReview(true)};
}

export function ReviewSetup({editor,id}:{editor:Editor;id:string}) {
  const catalog=useModels();
  const model=catalog.data?.find(item=>item.id===id && !item.custom);
  if (!model || !model.operations[0]) {
    return <button className="line" disabled={catalog.isLoading} onClick={()=>void editor.leave("/toolkit?tab=models")}>{editor.tr("Manage models")}</button>;
  }
  return <ReviewModel key={id} editor={editor} model={model} operation={model.operations[0]}/>;
}

function ReviewModel({editor,model,operation}:{editor:Editor;model:Model;operation:string}) {
  const {job,receipt,loading,open}=useSetup(editor,model,operation);
  return <>
    {!job && <button className="line" disabled={loading} onClick={open}>{editor.tr("Manage models")}</button>}
    {receipt}
  </>;
}

export function StudioSetup({editor,maker}:{editor:Editor;maker:Maker}) {
  const model=maker.item?.model;
  return model ? <MakerSetup editor={editor} maker={maker} model={model}/> : null;
}

function MakerSetup({editor,maker,model}:{editor:Editor;maker:Maker;model:Model}) {
  const {tr}=editor;
  const {operation,alternative,action,estimate}=maker;
  const {job,receipt,manage,loading,open}=useSetup(editor,model,operation);
  return <>
    <div className="ts-hint">
      <strong><bdi>{maker.name}</bdi></strong>
      {!job && <>
        {maker.status}{estimate && <> · <bdi dir="ltr">≈ {estimate}</bdi></>}
        <div className="ts-next">
          {alternative && <button onClick={() => editor.patch({model:alternative.id})}>
            {tr("Use")} <bdi>{alternative.name || alternative.id}</bdi>
          </button>}
          {action ? <button disabled={loading} onClick={open}>
            {action === "get" && <Download size={16}/>}
            {tr(action === "get" ? "Download" : "Set up")}
          </button> : <button onClick={manage}>{tr("Manage models")}</button>}
          {maker.candidates.length > 1 && <button onClick={() => editor.setSheet("model")}>{tr("Change model")}</button>}
        </div>
      </>}
    </div>
    {receipt}
  </>;
}
