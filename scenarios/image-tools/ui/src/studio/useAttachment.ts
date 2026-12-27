import { useEffect, useRef, useState } from "react";
import { stepsApi } from "../api/steps";
import { explainError } from "../app/problems";
import { useWords } from "../app/words";

export function useAttachment(choose:(ref:string)=>void) {
  const tr=useWords();
  const [error,setError]=useState("");
  const [busy,setBusy]=useState(false);
  const active=useRef<AbortController>();
  useEffect(()=>()=>active.current?.abort(),[]);
  async function attach(files:FileList | null) {
    if (active.current || !files?.length) return;
    const file=files[0];
    if (!file || files.length!==1 || (file.type && !file.type.startsWith("image/"))) {
      setError(tr("Choose one image file."));
      return;
    }
    if (file.size>64*1024*1024) {
      setError(tr("Choose an image up to 64 MiB."));
      return;
    }
    const controller=new AbortController();
    active.current=controller;
    setError("");
    setBusy(true);
    try {
      const asset=await stepsApi.upload(file,controller.signal);
      if (!controller.signal.aborted) choose(asset.ref);
    } catch (reason) {
      if (!controller.signal.aborted) setError(tr(explainError(reason).message));
    } finally {
      active.current=undefined;
      setBusy(false);
    }
  }
  return {busy,error,attach,cancel:()=>active.current?.abort()};
}
