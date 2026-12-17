import { useState } from "react";
import { Trash2 } from "lucide-react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "react-router-dom";
import { DeviceControlApiError, request } from "@/api/client";
import { Loading, Sheet } from "@/components/Feedback";
import { useTranslation } from "@/i18n";
import { RunID } from "./RunFailure";
import { keys } from "./api";

interface Preview {
  execution_id:string;
  artifact_files:number;
  artifact_bytes:number;
  artifact_sha256:string;
  artifact_path_sha256:string;
  external_evidence:number;
  status:string;
  ready:unknown;
}
const digest=/^[0-9a-f]{64}$/;
function eligible(p:Preview,id:string,status:string) {
  return p.execution_id===id && p.ready===true && p.status===status && p.external_evidence===0 &&
    Number.isSafeInteger(p.artifact_files) && p.artifact_files>=0 &&
    Number.isSafeInteger(p.artifact_bytes) && p.artifact_bytes>=0 &&
    digest.test(p.artifact_sha256) && digest.test(p.artifact_path_sha256);
}

function reason(err:unknown, applied:boolean) {
  if (err instanceof DeviceControlApiError) {
    if (err.status===401||err.status===403) return "erasePermission";
    if (err.status===412) return "eraseChanged";
    if (err.status===404) return "eraseMissing";
    if (err.status===409) return "eraseBlocked";
  }
  return applied?"eraseUnconfirmed":"eraseUnavailable";
}

// Use the existing private, exact-purge owner. A preview has no effect and a
// missing acknowledgement always needs a new inventory before another attempt.
export function RunErasure({id,title,status,back}:{id:string;title:string;status:string;back:string}) {
  const {t,i18n}=useTranslation("workbench");
  const navigate=useNavigate(),cache=useQueryClient();
  const [open,show]=useState(false);
  const [confirmation,type]=useState("");
  const prefix="/api/v1/browser/executions/"+encodeURIComponent(id);
  const preview=useMutation({
    retry:false, gcTime:0,
    mutationFn:()=>request<Preview>(prefix+"/purge-preview",{method:"POST",body:"{}"}),
  });
  const item=preview.data;
  const ready=item && eligible(item,id,status);
  const apply=useMutation({
    retry:false, gcTime:0,
    mutationFn:async()=>{
      if (!item||!ready||confirmation!==id) throw new Error();
      const result=await request<Preview & {deleted:unknown}>(prefix+"/purge",{
        method:"POST",body:JSON.stringify({confirmation,preview:item}),
      });
      if (result.deleted!==true || !eligible(result,id,status) || result.artifact_sha256!==item.artifact_sha256 ||
          result.artifact_path_sha256!==item.artifact_path_sha256 || result.artifact_files!==item.artifact_files ||
          result.artifact_bytes!==item.artifact_bytes) throw new Error();
    },
    onSuccess:()=>{
      cache.removeQueries({queryKey:[...keys.executions,id]});
      cache.removeQueries({queryKey:[...keys.origins,id]});
      cache.removeQueries({queryKey:["workbench","timeline",id]});
      cache.removeQueries({queryKey:keys.executions,exact:true});
      cache.removeQueries({queryKey:keys.origins,exact:true});
      // Erasure retires paired reports and unlinks subsequent rechecks.
      cache.removeQueries({queryKey:keys.releases});
      navigate(back,{replace:true,state:{erased:true}});
    },
  });
  function review(){
    type("");apply.reset();show(true);preview.mutate();
  }
  function close(){
    if (apply.isPending) return;
    type("");show(false);preview.reset();apply.reset();
  }
  const error=apply.error??preview.error;
  return <>
    <div className="row wrap wb-erase">
      <small className="grow">{t("eraseScope")}</small>
      <button type="button" className="ghost" onClick={review}><Trash2 size={16}/>{t("eraseReview")}</button>
    </div>
    {open&&<Sheet title={t("eraseReview")} close={close}>
      <div className="stack">
        <h3>{title}</h3>
        {preview.isPending&&<Loading/>}
        {(error||preview.isSuccess&&!ready)&&<p role="alert" className="wb-hint">
          {t(error?reason(error,!!apply.error):item?.external_evidence?"eraseExternal":"eraseUnavailable")}
        </p>}
        {ready && !error && <>
          <p>{item.artifact_files===0?t("eraseRemaining"):t("eraseCount",{
            files:item.artifact_files.toLocaleString(i18n.language),
            size:item.artifact_bytes.toLocaleString(i18n.language),
          })}</p>
          <p className="wb-hint">{t("eraseWarning")}</p>
          <RunID id={id}/>
          <label className="field">{t("eraseConfirm")}
            <textarea rows={2} className="wb-confirm-id" value={confirmation} disabled={apply.isPending} dir="ltr" autoComplete="off" autoCapitalize="off"
              spellCheck={false} maxLength={id.length+1} onChange={e=>type(e.target.value)}/>
          </label>
        </>}
        <div className="row wrap">
          <button type="button" disabled={apply.isPending} onClick={close}>{t("cancel")}</button>
          {error?<button type="button" onClick={review}>{t("eraseRefresh")}</button>:
            ready&&<button type="button" className="danger" disabled={confirmation!==id||apply.isPending}
              onClick={()=>apply.mutate()}>{t(apply.isPending?"erasePending":"eraseApply")}</button>}
        </div>
      </div>
    </Sheet>}
  </>;
}
