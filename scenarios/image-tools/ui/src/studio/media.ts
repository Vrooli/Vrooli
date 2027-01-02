import { blobUrl } from "../api/client";
import { photoUrl } from "../photos/data";

export function mediaUrl(library: string, ref: string, small = false) {
  if (!ref) return "";
  return ref.startsWith("library:") ? photoUrl(library, ref.slice(8), small) : blobUrl(ref);
}

export async function mediaBytes(url: string) {
  const response = await fetch(url, {cache:"no-store"});
  if (!response.ok) throw new Error("Cannot reach this picture. Your steps are safe.");
  return response.blob();
}

export async function loadImage(url: string): Promise<HTMLImageElement> {
  const image = new Image();
  image.src = url;
  await image.decode();
  return image;
}

export async function toPNG(canvas: HTMLCanvasElement) {
  return new Promise<Blob>((resolve, reject) => canvas.toBlob(bytes =>
    bytes ? resolve(bytes) : reject(new Error("Could not draw this image.")), "image/png"));
}

// Sampling a tiny image keeps the choice of ideas local and cheap. Points are
// measured on the actual photo, independent of filenames and library metadata.
export function sample(image:HTMLImageElement) {
  const canvas=document.createElement("canvas");
  canvas.width=canvas.height=32;
  const ctx=canvas.getContext("2d");
  if(!ctx)return;
  ctx.drawImage(image,0,0,32,32);
  const pixels=ctx.getImageData(0,0,32,32).data;
  let light=0,colour=0,weight=0;
  for(let i=0;i<pixels.length;i+=4) {
    const r=pixels[i]??0,g=pixels[i+1]??0,b=pixels[i+2]??0;
    const alpha=(pixels[i+3]??0)/255;
    light+=(.2126*r+.7152*g+.0722*b)*alpha;
    colour+=(Math.max(r,g,b)-Math.min(r,g,b))*alpha;
    weight+=alpha;
  }
  if(weight>0)return {dark:light/weight<114,monochrome:colour/weight<8};
}
