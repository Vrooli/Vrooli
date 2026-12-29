import { useEffect, useMemo, useRef, useState } from "react";
import { EyeOff, Search } from "lucide-react";
import { useQuery } from "@tanstack/react-query";
import { useReturnPoint } from "../app/navigation";
import { useTranslation } from "../i18n";
import { Sheet } from "../app/controls";
import { useWorkspace } from "../app/workspace";
import { canCombine, eachPhoto, getPhoto, getPhotos, photoUrl, titleOf, usePhotos, type Photo } from "../photos/data";
import { useWords } from "../app/words";
import { explainError } from "../app/problems";

interface Picker {
  title?: string;
  onClose: () => void;
  choose: (ids: string[]) => void;
  multiple?: boolean;
  action?: (count:number) => string;
  omit?: string;
  restrict?: string[];
  review?: boolean;
  limit?: number;
}
export function PhotoPicker({ title, choose, onClose, multiple, action, omit, restrict, review, limit }: Picker) {
  const tr = useWords();
  const {libraryId, guest, bringIn} = useWorkspace();
  const {t}=useTranslation();
  const gallery=useReturnPoint();
  const [selection, setIds] = useState<string[]>();
  const [shown,reveal] = useState<string[]>([]);
  const [query, setQuery] = useState("");
  const [busy, setBusy] = useState(false);
  const read=useRef<AbortController>();
  useEffect(()=>()=>read.current?.abort(),[]);
  const [error, setError] = useState("");
  const filters: Record<string,string> = review ? gallery?.filters ?? {} : query.trim() ? {q:query.trim()} : {};
  const photos = usePhotos(filters);
  const {all,selectable,loading,source,skipped}=usePhotoChoices(photos,{restrict,omit,review});
  const covered = (p:Photo)=>p.cover && !shown.includes(p.id);
  const allowed=new Set(review ? all.filter(p=>!covered(p)).map(p=>p.id) : []);
  const ids=review ? (selection ?? all.filter(p=>!p.cover).map(p=>p.id)).filter(id=>allowed.has(id)) : selection ?? [];
  const order=new Map(ids.map((id,i)=>[id,i+1]));
  const term = query.trim().toLowerCase();
  const visible = review && term ? all.filter(p=>!covered(p) && titleOf(p).toLowerCase().includes(term)) : all;
  const toggle = (id:string) => {
    if (!multiple) return choose([id]);
    if (limit && !ids.includes(id) && ids.length>=limit) {setError(tr("Choose up to 32 photos."));return;}
    setError("");
    setIds(ids.includes(id) ? ids.filter(item => item !== id) : [...ids, id]);
  };
  async function selectAll() {
    if (review) return setIds(visible.filter(p=>!covered(p)).map(p=>p.id));
    setBusy(true);
    setError("");
    const controller=new AbortController();
    read.current=controller;
    try {
      const list = all.filter(p=>!covered(p)).map(p => p.id);
      const pages = photos.data?.pages;
      let cursor = pages?.[pages.length - 1]?.next_cursor;
      const seen=new Set<string>();
      while (cursor && !controller.signal.aborted && (!limit || list.length<=limit)) {
        if (seen.has(cursor)) throw new Error(tr("Could not load more photos."));
        seen.add(cursor);
        const next = await getPhotos(libraryId, {...filters, cursor},controller.signal);
        list.push(...next.assets.filter(selectable).filter(p=>!covered(p)).map(p => p.id));
        cursor = next.next_cursor;
      }
      if (controller.signal.aborted) return;
      if (limit && list.length>limit) setError(tr("Choose up to 32 photos."));
      else setIds([...new Set(list)]);
    } catch (reason) { if(!controller.signal.aborted)setError(tr(explainError(reason).message)); }
    finally { setBusy(false);read.current=undefined; }
  }
  return <Sheet title={title ?? tr("Pick a photo")} wide onClose={onClose}>
    <div className="ts-picker">
      {review && all.some(p=>p.cover) && <p className="soft">{t("photos.reviewBatch")}</p>}
      {(!review || all.length>10) && <label className="find"><Search size={17}/><input aria-label={tr("Search photos")} placeholder={tr("Search photos")} type="search" value={query} disabled={busy} onChange={e => setQuery(e.target.value)}/></label>}
      {multiple && <div className="ts-actions">
        <strong aria-live="polite">{ids.length} {tr("chosen")}</strong>
        <button className="chip" disabled={busy || loading || !!source.error} onClick={()=>void selectAll()}>{tr("All")}</button>
        <button className="chip" disabled={busy} onClick={()=>{setIds([]);setError("");}}>{tr("None")}</button>
        <span className="gap"/>
        <button className="solid" disabled={busy || loading || !!source.error || !ids.length || guest} onClick={()=>choose(ids)}>{action?.(ids.length) ?? tr("Choose")}</button>
      </div>}
      {(loading || photos.isFetchingNextPage || busy) && <p role="status">{tr("Loading…")}{busy && <button className="line" onClick={()=>read.current?.abort()}>{tr("Cancel")}</button>}</p>}
      {error && <p role="alert">{error}</p>}
      {source.error && <p role="alert">{tr(explainError(source.error).message)} <button className="line" onClick={()=>void source.refetch()}>{tr("Try again")}</button></p>}
      {review && !loading && !source.error && skipped && <p role="status">{t("photos.batchSkipped")}</p>}
      {review && !!term && !visible.length && <p role="status">{tr("No photos match")}</p>}
      {!review && !photos.isLoading && !photos.error && !all.length && !photos.hasNextPage && <p>{tr("No photos here.")} <button className="line" onClick={()=>{onClose();bringIn();}}>{tr("Bring in photos")}</button></p>}
      <div className="ts-grid">
        {visible.map(p => covered(p) ? <button key={p.id} onClick={()=>reveal([...shown,p.id])}><EyeOff size={18}/>{tr("Show this photo")}</button> : <button key={p.id} disabled={busy || loading || guest} onClick={()=>toggle(p.id)} aria-pressed={multiple ? order.has(p.id):undefined}>
          <img src={photoUrl(libraryId, p.id, true)} loading="lazy" alt={titleOf(p)} onError={e=>{ const img=e.currentTarget;if(!img.dataset.original){img.dataset.original="1";img.src=photoUrl(libraryId,p.id);} }}/>
          {multiple && <i aria-hidden="true">{order.get(p.id)}</i>}
        </button>)}
      </div>
      {!review && photos.hasNextPage && <button className="line" disabled={photos.isFetchingNextPage} onClick={()=>void photos.fetchNextPage()}>{tr("Show more")}</button>}
    </div>
  </Sheet>;
}


function usePhotoChoices(photos: ReturnType<typeof usePhotos>, {restrict,omit,review}: Pick<Picker, "restrict" | "omit" | "review">) {
  const {libraryId,guest}=useWorkspace();
  const targets=useMemo(()=>new Set(restrict?.filter(id=>id!==omit)),[restrict,omit]);
  const available=useMemo(()=>photos.data?.pages.flatMap(p=>p.assets) ?? [],[photos.data]);
  // Reuse the originating gallery. After a refresh its older pages may no
  // longer be cached. Read just the missing targets, never the whole library.
  const cached=useMemo(()=>new Map(review ? available.filter(p=>targets.has(p.id)).map(p=>[p.id,p]) : []),[available,review,targets]);
  const missing=review ? [...targets].filter(id=>!cached.has(id)) : [];
  const extra=useQuery({
    queryKey:["library",libraryId,"batch-targets",guest,missing],
    enabled:!guest && !!missing.length && photos.isSuccess && !photos.isFetching,
    queryFn:async({signal})=>{
      const found:Photo[]=[];
      await eachPhoto(missing,async id=>{
        try {
          const p=await getPhoto(libraryId,id,signal);
          if(p.library_id===libraryId && p.id===id) found.push(p);
        } catch (reason) {
          if (explainError(reason).kind!=="missing") throw reason;
        }
      },signal);
      return found;
    },retry:false,gcTime:0,
  });
  const source=extra.error ? extra : photos;
  const loading=photos.isLoading || !!review && (photos.isFetching || !!missing.length && extra.isPending && !photos.error && !guest);
  const selectable = (p: Photo) => p.id !== omit && canCombine(p) && (!restrict || targets.has(p.id));
  const recovered=new Map(extra.data?.map(p=>[p.id,p]));
  const all=(review ? [...targets].flatMap(id=>cached.get(id) ?? recovered.get(id) ?? []) : available).filter(selectable);
  return {all,selectable,loading,source,skipped:targets.size>all.length};
}
