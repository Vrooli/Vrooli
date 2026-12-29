import { useQuery } from "@tanstack/react-query";
import { adaptersClient, getEvidence, listAdapters } from "../api/evidence";
import type { CandidateModel } from "../api/models";
import { toolById } from "../api/tools.generated";
import type { Step } from "../api/steps";
import { readinessLabel, remote, setupAction, size } from "../house/modelStatus";
import { bytes, useOperation } from "../house/data";
import { formatNumber } from "../i18n/format";
import type { Editor } from "./useEditor";

export type Ingredient = {adapter_id:string;scale:number;conditioning_image_key?:string};
export function ingredients(step:Step) {
  const adapters=step.params?.adapters;
  if(!Array.isArray(adapters)) return [];
  return adapters.filter((entry:unknown):entry is Ingredient=>
    !!entry && typeof entry==="object" && "adapter_id" in entry && typeof entry.adapter_id==="string");
}
export function useStyles(enabled=true) {
  return useQuery({queryKey:["studio-adapters"],enabled,queryFn:()=>listAdapters(), retry:false,staleTime:30000,gcTime:0});
}

export const localReady = (item:CandidateModel) =>
  !!item.model?.id && item.readyState==="ready" && !remote(item.model);

export const canSetUp = (item:CandidateModel) =>
  !!setupAction(item) || item.readyState==="installing" || item.readyState==="installed";

export function modelPath(operation:string,id?:string) {
  const query=new URLSearchParams({tab:"models",operation});
  if (id) query.set("model",id);
  return "/toolkit?"+query.toString();
}

export function useMaker(e:Editor, step:Step) {
  const tool=toolById[step.tool];
  const operation=tool?.runs || step.tool;
  const pinned=step.model || (tool?.model!=="auto" ? tool?.model : undefined);
  const models=useOperation(operation);
  const evidence=useQuery({
    queryKey:["model-evidence",operation,pinned],
    queryFn:()=>getEvidence(operation,pinned),retry:false,staleTime:60000,
  });
  const candidates=models.data?.candidates ?? [];
  // A general instruction model cannot honour a point in a group photo.
  // Prefer a dedicated local candidate before offering an incompatible edit.
  const precise=tool===toolById.face_swap && !!(step.params?.target_point || step.params?.source_point || step.params?.all_faces);
  const dedicated=precise ? candidates.filter(c=>c.model?.backend==="onnxruntime") : [];
  const recommended=dedicated.find(localReady) || dedicated.find(canSetUp);
  const model=pinned || recommended?.model?.id || evidence.data?.model_id || models.data?.selectedId || candidates.find(localReady)?.model?.id ||
    candidates.find(canSetUp)?.model?.id;
  const item=candidates.find(c=>c.model?.id===model);
  const added=ingredients(step);
  const required=[...(tool?.adapters??[]),...(step.reference_ref || step.reference_step ? tool?.optional_adapters?.reference??[]:[])];
  const needsAdapters=!!(added.length || required.length);
  const catalog=useStyles(needsAdapters);
  const fit=useQuery({queryKey:["compatible",model],enabled:!!model && needsAdapters, retry:false,
    queryFn:()=>adaptersClient.listCompatibleAdapters({modelId:model}),staleTime:30000,gcTime:0});
  const clash=fit.data && added.find(a=>!fit.data.adapters.some(candidate=>a.adapter_id===candidate.id));
  const unavailable=required.find(id=>{
    const entry=catalog.data?.find(a=>a.id===id);
    return !entry?.enabled || !entry.ready || !entry.install?.installed || !fit.data?.adapters.some(a=>a.id===id);
  });
  const measured=evidence.data?.model_id===model ? evidence.data : undefined;
  const wait=measured?.estimated_seconds;
  const timing=wait && wait>0 ? formatNumber(wait>90 ? Math.ceil(wait/60) : Math.ceil(wait),{
    style:"unit",unit:wait>90?"minute":"second",unitDisplay:"short",
  }) : "";
  const hosted=item?.model && remote(item.model);
  const checking=models.isPending || (!pinned && evidence.isPending);
  const failed=models.isError || (needsAdapters && (fit.isError || catalog.isError));
  const status=item ? e.tr(readinessLabel(item)) : "";
  const action=item && setupAction(item);
  const download=action==="get" && item?.model && !measured?.local_file ? measured?.model_bytes || size(item.model) : 0;
  const name=item?.model?.name || model || e.tr("Choose a model");
  const gate=checking ? e.tr("Checking models…") :
    failed ? e.tr("Could not check which models are ready.") :
    hosted ? e.tr("Choose a local model.") :
    item?.readyState==="insufficient" && item.fit?.fitClass!=="no_gpu" ? e.tr("This model needs more memory. Pick a smaller one.") :
    item?.readyState==="disabled" ? e.tr("Enable this model in Toolkit.") :
    !item ? e.tr("Choose a model") :
    precise && item.model?.backend==="diffusers" ?
      e.tr("Choose a dedicated face swap model to select faces.") :
    !localReady(item) ? status :
    needsAdapters && (fit.isPending || catalog.isPending) ? e.tr("Checking what fits…") :
    unavailable ? (catalog.data?.find(a=>a.id===unavailable)?.name || unavailable)+" · "+e.tr("Get styles, outlines or depth in Toolkit") :
    clash ? e.tr("These do not work together. Remove the style or change the model.") : "";
  const alternative=(precise?dedicated:candidates).find(c=>c.model?.id!==model && localReady(c))?.model;
  function refresh() {
    if (models.isError) void models.refetch();
    if (catalog.isError) void catalog.refetch();
    if (fit.isError) void fit.refetch();
  }
  return {
    item,action,name,model,operation,candidates,ready:!!item && localReady(item),download,
    setup:!!item && canSetUp(item) && gate===status,estimate:download && gate===status ? bytes(download) : "",
    timing,gate,clash,hosted,checking,failed,status,refresh,alternative,unavailable,
    checkingFit:needsAdapters && !!model && (fit.isPending || catalog.isPending),
  };
}
export type Maker = ReturnType<typeof useMaker>;
