import { useEffect, useRef, useState } from "react";
import { Check, EyeOff, Search } from "lucide-react";
import { Sheet } from "../app/controls";
import { useWorkspace } from "../app/workspace";
import { getPhotos, isVideo, photoUrl, titleOf, usePhotos, type Photo } from "../photos/data";
import { useWords } from "../app/words";
import { explainError } from "../app/problems";

interface Picker {
  title?: string;
  onClose: () => void;
  choose: (ids: string[]) => void;
  multiple?: boolean;
  action?: string;
  omit?: string;
  restrict?: string[];
  limit?: number;
}
export function PhotoPicker({ title, choose, onClose, multiple, action, omit, restrict, limit }: Picker) {
  const tr = useWords();
  const {libraryId, bringIn} = useWorkspace();
  const [ids, setIds] = useState<string[]>([]);
  const [shown,reveal] = useState<string[]>([]);
  const [query, setQuery] = useState("");
  const [busy, setBusy] = useState(false);
  const read=useRef<AbortController>();
  useEffect(()=>()=>read.current?.abort(),[]);
  const [error, setError] = useState("");
  const filters: Record<string,string> = query.trim() ? {q:query.trim()} : {};
  const photos = usePhotos(filters);
  const selectable = (p: Photo) => p.id !== omit && !isVideo(p) && (!restrict?.length || restrict.includes(p.id));
  const all = photos.data?.pages.flatMap(p => p.assets).filter(selectable) ?? [];
  const covered = (p:Photo)=>p.cover && !shown.includes(p.id);
  const toggle = (id:string) => {
    if (!multiple) return choose([id]);
    if (limit && !ids.includes(id) && ids.length>=limit) {setError(tr("Choose up to 32 photos."));return;}
    setError("");
    setIds(selected => selected.includes(id) ? selected.filter(item => item !== id) : [...selected, id]);
  };
  async function selectAll() {
    setBusy(true);
    setError("");
    const controller=new AbortController();
    read.current=controller;
    try {
      const list = all.filter(p=>!covered(p)).map(p => p.id);
      const pages = photos.data?.pages;
      let cursor = pages?.[pages.length - 1]?.next_cursor;
      const seen=new Set<string>();
      while (cursor && (!limit || list.length<=limit)) {
        if (seen.has(cursor)) throw new Error(tr("Could not load more photos."));
        seen.add(cursor);
        const next = await getPhotos(libraryId, {...filters, cursor},controller.signal);
        list.push(...next.assets.filter(selectable).filter(p=>!covered(p)).map(p => p.id));
        cursor = next.next_cursor;
      }
      if (limit && list.length>limit) setError(tr("Choose up to 32 photos."));
      else setIds([...new Set(list)]);
    } catch (reason) { if(!controller.signal.aborted)setError(tr(explainError(reason).message)); }
    finally { setBusy(false);read.current=undefined; }
  }
  return <Sheet title={title ?? tr("Pick a photo")} wide onClose={onClose}>
    <div className="ts-picker">
      <label className="find"><Search size={17}/><input aria-label={tr("Search photos")} placeholder={tr("Search photos")} type="search" value={query} disabled={busy} onChange={e => setQuery(e.target.value)}/></label>
      {multiple && <div className="ts-actions">
        <strong>{ids.length} {tr("chosen")}</strong>
        <button className="chip" disabled={busy || photos.isLoading || !!photos.error} onClick={()=>void selectAll()}>{tr("All")}</button>
        <button className="chip" disabled={busy} onClick={()=>{setIds([]);setError("");}}>{tr("None")}</button>
        <span className="gap"/>
        <button className="solid" disabled={busy || !ids.length} onClick={()=>choose(ids)}>{action ?? tr("Choose")}</button>
      </div>}
      {(photos.isLoading || photos.isFetchingNextPage || busy) && <p role="status">{tr("Loading…")}{busy && <button className="line" onClick={()=>read.current?.abort()}>{tr("Cancel")}</button>}</p>}
      {error && <p role="alert">{error}</p>}
      {photos.error && <p role="alert">{tr(explainError(photos.error).message)} <button className="line" onClick={()=>void photos.refetch()}>{tr("Try again")}</button></p>}
      {!photos.isLoading && !photos.error && !all.length && !photos.hasNextPage && <p>{tr("No photos here.")} <button className="line" onClick={()=>{onClose();bringIn();}}>{tr("Bring in photos")}</button></p>}
      <div className="ts-grid">
        {all.map(p => covered(p) ? <button key={p.id} onClick={()=>reveal([...shown,p.id])}><EyeOff size={18}/>{tr("Show this photo")}</button> : <button key={p.id} disabled={busy} onClick={()=>toggle(p.id)} aria-pressed={multiple ? ids.includes(p.id):undefined}>
          <img src={photoUrl(libraryId, p.id, true)} loading="lazy" alt={titleOf(p)} onError={e=>{ const img=e.currentTarget;if(!img.dataset.original){img.dataset.original="1";img.src=photoUrl(libraryId,p.id);} }}/>
          {multiple && <i>{ids.includes(p.id) && <Check size={14}/>}</i>}
        </button>)}
      </div>
      {photos.hasNextPage && <button className="line" disabled={photos.isFetchingNextPage} onClick={()=>void photos.fetchNextPage()}>{tr("Show more")}</button>}
    </div>
  </Sheet>;
}
