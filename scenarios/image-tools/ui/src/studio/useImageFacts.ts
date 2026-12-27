import { useQuery } from "@tanstack/react-query";
import { loadImage, sample } from "./media";

// A late decode must never set the next picture's dimensions. Cache the
// measurements by source, without retaining decoded images in query data.
export function useImageFacts(url:string) {
  return useQuery({
    queryKey:["studio-image",url],enabled:!!url,staleTime:Infinity,retry:false,gcTime:0,
    queryFn:async()=>{
      const image=await loadImage(url);
      return {size:{width:image.naturalWidth,height:image.naturalHeight},tone:sample(image)};
    },
  });
}
