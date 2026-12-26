import { useQuery } from "@tanstack/react-query";
import { adaptersClient, getEvidence, listAdapters } from "../api/evidence";
import { listOperationModels } from "../api/models";
import { toolById } from "../api/tools.generated";
import { type Step } from "../api/steps";
import type { Editor } from "./useEditor";

export type Ingredient = {adapter_id:string;scale:number;conditioning_image_key?:string};
export function ingredients(step:Step) {
  const adapters=step.params?.adapters;
  if(!Array.isArray(adapters)) return [];
  return adapters.filter((entry:unknown):entry is Ingredient=>
    !!entry && typeof entry==="object" && "adapter_id" in entry && typeof entry.adapter_id==="string");
}
export function useStyles() {
  return useQuery({queryKey:["studio-adapters"],queryFn:()=>listAdapters(), retry:false,staleTime:30000});
}
export function useModels(tool:string) {
  const operation=toolById[tool]?.runs || tool;
  return useQuery({queryKey:["operation-models",operation],queryFn:()=>listOperationModels(operation),retry:false,staleTime:15000});
}
export function local(backend?:string) {
  return !/openrouter|byok|remote|cloud/i.test(backend ?? "");
}

function readiness(e:Editor, state?:string) {
  if(state==="insufficient")return e.tr("This model needs more memory. Pick a smaller one.");
  if(state==="disabled")return e.tr("Enable this model in Toolkit.");
  if(state==="ready") return "";
  return e.tr("Choose a ready model or get one in Toolkit.");
}

export function useMaker(e:Editor, step:Step) {
  const models=useModels(step.tool);
  const catalog=useStyles();
  const tool=toolById[step.tool];
  const operation=tool?.runs || step.tool;
  const pinned=step.model || tool?.model;
  const evidence=useQuery({
    queryKey:["model-evidence",operation,pinned],
    queryFn:()=>getEvidence(operation,pinned),retry:false,staleTime:60000,
  });
  const model=pinned || evidence.data?.model_id || models.data?.selectedId;
  const item=models.data?.candidates.find(c=>c.model?.id===model);
  const added=ingredients(step);
  const required=[...(tool?.adapters??[]),...(step.reference_ref || step.reference_step ? tool?.optional_adapters?.reference??[]:[])];
  const needsAdapters=!!(added.length || required.length);
  const fit=useQuery({queryKey:["compatible",model],enabled:!!model && needsAdapters, retry:false,
    queryFn:()=>adaptersClient.listCompatibleAdapters({modelId:model}),staleTime:30000});
  const clash=fit.data && added.find(a=>!fit.data.adapters.some(candidate=>a.adapter_id===candidate.id));
  const unavailable=required.find(id=>{
    const entry=catalog.data?.find(a=>a.id===id);
    return !entry?.enabled || !entry.ready || !entry.install?.installed || !fit.data?.adapters.some(a=>a.id===id);
  });
  const wait=evidence.data?.estimated_seconds;
  const timing=wait ? (wait>90 ? String(Math.ceil(wait/60))+" min" : String(Math.ceil(wait))+" s") : e.tr("Time not measured yet");
  const gate=models.isPending ? e.tr("Checking models…") : models.error?.message ||
    (!local(item?.model?.backend)?e.tr("Choose a local model."):readiness(e,item?.readyState)) ||
    (needsAdapters && (fit.isPending || catalog.isPending) ? e.tr("Checking what fits…") : "") ||
    fit.error?.message ||
    (unavailable ? (catalog.data?.find(a=>a.id===unavailable)?.name || unavailable)+" · "+e.tr("Get styles, outlines or depth in Toolkit") : "") ||
    (clash ? e.tr("These do not work together. Remove the style or change the model.") : "");
  return {name:item?.model?.name || model || e.tr("Choose a model"), timing,gate,clash,reason:evidence.data?.reason};
}
export type Maker = ReturnType<typeof useMaker>;

