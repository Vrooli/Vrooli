import { type ReactNode, useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Image } from "lucide-react";
import { requestRaw } from "@/api/client";
import { Failure, Loading, Sheet } from "@/components/Feedback";
import { useTranslation } from "@/i18n";

interface Props {
  src:string;
  title:string;
  digest?:string;
  preview?:boolean;
  label?:ReactNode;
  compact?:boolean;
  review?:(sha256:string)=>ReactNode;
}

export function Evidence(props:Props) {
  const {t}=useTranslation("workbench");
  const [show, setShow] = useState(false);
  const {compact, title, label}=props;
  return <>
    {!props.preview && <button type="button" className={compact ? "ghost icon" : undefined}
      aria-label={compact ? t("viewEvidence") + " · " + title : undefined} onClick={() => setShow(true)}>
      {compact ? <Image size={18} /> : label ?? t("viewEvidence")}
    </button>}
    {(props.preview||show) && <VisibleEvidence {...props} key={props.src} show={show} setShow={setShow}/>}
  </>;
}

// Mount the private blob only for an open viewer or requested preview. Closing
// the last view revokes its object URL and removes its data from the cache.
function VisibleEvidence({src,title,digest,preview,review,show,setShow}:Props & {show:boolean;setShow:(v:boolean)=>void}) {
  const { t } = useTranslation("workbench");
  const [url, setUrl] = useState("");
  const [loaded, setLoaded] = useState("");
  const image = useQuery({
    queryKey: ["workbench", "evidence", src, digest, !!review], retry: false, gcTime: 0, refetchOnWindowFocus:false,
    queryFn: async ({ signal }) => {
      if (!/^\/api\/v1\/(?:browser\/screenshots|evidence|verifications)\/[A-Za-z0-9/_.-]+$/.test(src) || src.includes("..")) {
        throw new Error(t("notAvailable"));
      }
      const blob = await (await requestRaw(src, {signal,cache:"no-store",redirect:"error"})).blob();
      if (!/^image\/(png|jpeg|webp)$/i.test(blob.type)) throw new Error(t("notAvailable"));
      let actual:string|undefined;
      if (digest || review) {
        const hash = await crypto.subtle.digest("SHA-256", await blob.arrayBuffer());
        actual = Array.from(new Uint8Array(hash), n => n.toString(16).padStart(2, "0")).join("");
        if (digest && actual !== digest) throw new Error(t("invalidEvidence"));
      }
      return {blob,actual};
    },
  });
  useEffect(() => {
    if (!image.data) return;
    const href = URL.createObjectURL(image.data.blob);
    setUrl(href);
    return () => URL.revokeObjectURL(href);
  }, [image.data]);
  return <>
    {preview && <div className="wb-capture">
      {image.isLoading && <Loading />}<Failure error={image.error} retry={() => void image.refetch()} />
      {url && <button type="button" aria-label={t("viewEvidence") + " · " + title} onClick={() => setShow(true)}>
        <img src={url} alt={title} onLoad={()=>setLoaded(url)} />
        <span className="row"><Image size={15}/>{title}</span>
      </button>}
    </div>}
    {url && loaded===url && image.data?.actual && review?.(image.data.actual)}
    {show && <Sheet title={title} close={() => setShow(false)}>
      {image.isLoading && <Loading />}<Failure error={image.error} retry={() => void image.refetch()} />
      {url && <img src={url} alt={title} />}
    </Sheet>}
  </>;
}

