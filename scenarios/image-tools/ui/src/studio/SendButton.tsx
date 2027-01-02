import { LoaderCircle, Upload } from "lucide-react";
import type { Editor } from "./useEditor";

export function SendButton({editor:e, className}:{editor:Editor;className?:string}) {
  if (e.video) return null;
  return <button className={className} disabled={e.blank || e.busy || !!e.old.length || e.sending}
    aria-busy={e.sending} onClick={()=>void e.send()}>
    {e.sending ? <LoaderCircle className="ts-working" size={16}/> : <Upload size={16}/>}
    {e.tr(e.sending?"Preparing files…":"Send out")}
  </button>;
}
