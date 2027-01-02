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
  // The mounted input owns file gestures. A dialog over the editor must
  // never let the hidden canvas receive a paste or trigger library import.
  const [dropping,setDropping]=useState(false);
  const zone=useRef<HTMLElement|null>(null);
  function bind(node:HTMLElement|null) {zone.current=node;}
  useEffect(()=>{
    function accepts() {
      const node=zone.current;
      return node && !node.closest("[hidden]") && (!document.querySelector("dialog[open]") || node.closest("dialog[open]"));
    }
    function paste(event:ClipboardEvent) {
      const files=event.clipboardData?.files;
      if (event.defaultPrevented || !files?.length || !files[0]?.type.startsWith("image/") || !accepts()) return;
      event.preventDefault();
      void attach(files);
    }
    function receive(event:DragEvent) {
      const data=event.dataTransfer;
      if (!data?.types.includes("Files") || !accepts() || !(event.target instanceof Node) || !zone.current?.contains(event.target)) return;
      event.preventDefault();
      event.stopPropagation();
      data.dropEffect="copy";
      setDropping(event.type==="dragover");
      if (event.type==="drop") void attach(data.files);
    }
    function leave(event:DragEvent) {
      if (!(event.relatedTarget instanceof Node && zone.current?.contains(event.relatedTarget))) setDropping(false);
    }
    document.addEventListener("paste",paste);
    document.addEventListener("dragover",receive);
    document.addEventListener("drop",receive);
    document.addEventListener("dragleave",leave);
    return ()=>{
      document.removeEventListener("paste",paste);
      document.removeEventListener("dragover",receive);
      document.removeEventListener("drop",receive);
      document.removeEventListener("dragleave",leave);
    };
  });
  return {busy,error,attach,bind,dropping,cancel:()=>active.current?.abort()};
}
