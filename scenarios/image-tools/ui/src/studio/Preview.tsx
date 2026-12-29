import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { stepsApi, type Step } from "../api/steps";
import { toolById } from "../api/tools.generated";
import { useWorkspace } from "../app/workspace";
import { mediaUrl } from "./media";
import { editable, light } from "./model";
import { ToolIcon } from "./ToolIcon";
import { applyLight } from "./light";

interface Pixels {
  original: ImageData;
  adjusted: ImageData;
  settings?: string;
}

// Decode once per source at preview size. On slider movement only the small
// array changes, while the renderer keeps the original at full resolution.
function Tone({source, step, size}: {source:string; step:Step; size:number}) {
  const canvas=useRef<HTMLCanvasElement>(null);
  const photo=useRef<HTMLImageElement>(null);
  const pixels=useRef<Pixels>();
  function paint() {
    const image=photo.current, node=canvas.current;
    if (!node || !image?.naturalWidth || !image.complete) return;
    const settings=JSON.stringify(step.params??{});
    if (pixels.current?.settings===settings) return;
    const context=node.getContext("2d",{willReadFrequently:true});
    if (!context) return;
    if (!pixels.current) {
      const k=Math.min(1,size/Math.max(image.naturalWidth,image.naturalHeight));
      node.width=Math.max(1,Math.round(image.naturalWidth*k));
      node.height=Math.max(1,Math.round(image.naturalHeight*k));
      context.drawImage(image,0,0,node.width,node.height);
      pixels.current={original:context.getImageData(0,0,node.width,node.height),
        adjusted:context.createImageData(node.width,node.height)};
    }
    const {original,adjusted}=pixels.current;
    applyLight(original.data,adjusted.data,step.params??{});
    context.putImageData(adjusted,0,0);
    pixels.current.settings=settings;
  }
  useLayoutEffect(paint);
  return <canvas className="ts-tone" ref={canvas}>
    <img ref={photo} src={source} alt="" onLoad={paint}/>
  </canvas>;
}

function Rendered({source, step, size}: {source: string; step: Step; size: number}) {
  const {libraryId} = useWorkspace();
  const preview = useQuery({
    queryKey: ["studio-preview", libraryId, source, {...editable(step), id: undefined}, size],
    // A continuous gesture should cost one server preview once it settles.
    // Keep the last pixels on screen for this same source and tool only.
    placeholderData: keepPreviousData,
    queryFn: async ({signal}) => {
      if (size>256) {
        await new Promise<void>((resolve,reject)=>{
          const timer=window.setTimeout(resolve,90);
          signal.addEventListener("abort",()=>{
            window.clearTimeout(timer);
            reject(new DOMException("Preview superseded","AbortError"));
          },{once:true});
        });
      }
      return stepsApi.preview(source,step,size,signal);
    },
    staleTime: 60000, gcTime: 30000, retry: false,
  });
  const [url, setUrl] = useState("");
  useEffect(() => {
    if (!preview.data) {setUrl("");return;}
    const next = URL.createObjectURL(preview.data);
    setUrl(next);
    return () => URL.revokeObjectURL(next);
  }, [preview.data]);
  const tool = toolById[step.tool];
  if (preview.isError && size <= 256) return <ToolIcon icon={tool?.icon ?? "all"} size={24}/>;
  return <img src={url || mediaUrl(libraryId, source)} draggable={false} alt="" />;
}

function CropPreview({url,step}:{url:string;step:Step}) {
  const [photo,measure]=useState<{width:number;height:number}>();
  const w=Number(step.params?.width),h=Number(step.params?.height);
  const x=Number(step.params?.x || 0),y=Number(step.params?.y || 0);
  const valid=photo && w>0 && h>0 && x+w<=photo.width && y+h<=photo.height;
  const pct=(n:number)=>String(100*n)+"%";
  return <span style={{position:"absolute",inset:0,overflow:"hidden"}}>
    <img src={url} alt="" draggable={false}
      onLoad={ev=>measure({width:ev.currentTarget.naturalWidth,height:ev.currentTarget.naturalHeight})}
      style={valid?{left:pct(-x/w),top:pct(-y/h),right:"auto",bottom:"auto",width:pct(photo.width/w),height:pct(photo.height/h),maxWidth:"none"}:undefined}/>
  </span>;
}

interface Props {
  source: string;
  step?: Step;
  size?: number;
  alt?: string;
}
export function Preview({source, step, size = 256, alt=""}: Props) {
  const {libraryId} = useWorkspace();
  const url = mediaUrl(libraryId, source);
  if (!url) return null;
  const original = <img draggable={false} src={url} alt={alt}/>;
  if (!step || step.off) return original;
  const tool = toolById[step.tool];
  // A made image needs its own release check. Avoid sending an extra
  // render through the reviewers for each intermediate text or logo.
  if (tool?.engine !== "compute" || tool.act!=="adjust") return original;
  if (tool === toolById.crop && size===1024 && !step.params?.gravity) return <CropPreview key={url} url={url} step={step}/>;
  if (tool === light) {
    const image = <Tone key={url+String(size)} source={url} size={Math.min(640,size)} step={step}/>;
    if (!step.mask_ref) return image;
    return <>{original}<div className="ts-masked" style={{maskImage: "url("+mediaUrl(libraryId,step.mask_ref)+")"}}>{image}</div></>;
  }
  if (tool === toolById.filter && !step.mask_ref) {
    const name = step.params?.filter;
    if (name === "grayscale" || name === "sepia" || name === "invert") {
      return <img draggable={false} src={url} alt={alt} style={{filter: name+"(1)"}}/>;
    }
  }
  return <Rendered key={JSON.stringify([libraryId,source,step.tool,size])} source={source} step={step} size={size}/>;
}
