import { useState } from "react";
import { Check, EyeOff, Search } from "lucide-react";
import { Sheet } from "../app/controls";
import { useWorkspace } from "../app/workspace";
import { getPhotos, isVideo, photoUrl, titleOf, usePhotos, type Photo } from "../photos/data";
import { useWords } from "../app/words";
import { errorText } from "./model";

interface Picker {
  title?: string;
  onClose: () => void;
  choose: (ids: string[]) => void;
  multiple?: boolean;
  action?: string;
  omit?: string;
  restrict?: string[];
}
export function PhotoPicker({ title, choose, onClose, multiple, action, omit, restrict }: Picker) {
  const tr = useWords();
  const {libraryId, bringIn} = useWorkspace();
  const [ids, setIds] = useState<string[]>([]);
  const [shown,reveal] = useState<string[]>([]);
  const [query, setQuery] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const filters: Record<string,string> = query.trim() ? {q:query.trim()} : {};
  const photos = usePhotos(filters);
  const selectable = (p: Photo) => p.id !== omit && !isVideo(p) && (!restrict?.length || restrict.includes(p.id));
  const all = photos.data?.pages.flatMap(p => p.assets).filter(selectable) ?? [];
  const covered = (p:Photo)=>p.cover && !shown.includes(p.id);
  const toggle = (id:string) => {
    if (!multiple) return choose([id]);
    setIds(selected => selected.includes(id) ? selected.filter(item => item !== id) : [...selected, id]);
  };
  async function selectAll() {
    setBusy(true);
    setError("");
    try {
      const list = all.filter(p=>!covered(p)).map(p => p.id);
      const pages = photos.data?.pages;
      let cursor = pages?.[pages.length - 1]?.next_cursor;
      while (cursor) {
        const next = await getPhotos(libraryId, {...filters, cursor});
        list.push(...next.assets.filter(selectable).filter(p=>!covered(p)).map(p => p.id));
        cursor = next.next_cursor;
      }
      setIds(list);
    } catch (reason) { setError(errorText(reason)); }
    finally { setBusy(false); }
  }
  return <Sheet title={title ?? tr("Pick a photo")} wide onClose={onClose}>
    <div className="ts-picker">
      <label className="find"><Search size={17}/><input aria-label={tr("Search photos")} placeholder={tr("Search photos")} type="search" value={query} disabled={busy} onChange={e => setQuery(e.target.value)}/></label>
      {multiple && <div className="ts-actions">
        <strong>{ids.length} {tr("chosen")}</strong>
        <button className="chip" disabled={busy} onClick={()=>void selectAll()}>{tr("All")}</button>
        <button className="chip" disabled={busy} onClick={()=>setIds([])}>{tr("None")}</button>
        <span className="gap"/>
        <button className="solid" disabled={busy || !ids.length} onClick={()=>choose(ids)}>{action ?? tr("Choose")}</button>
      </div>}
      {photos.isLoading && <p role="status">{tr("Loading…")}</p>}
      {(error || photos.error) && <p role="alert">{error || photos.error?.message}</p>}
      {!photos.isLoading && !all.length && !photos.hasNextPage && <p>{tr("No photos here.")} <button className="line" onClick={()=>{onClose();bringIn();}}>{tr("Bring in photos")}</button></p>}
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
