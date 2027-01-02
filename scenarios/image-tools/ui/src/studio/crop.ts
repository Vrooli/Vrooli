import type { Size, Values } from "./model";

export type Rectangle = Size & { x:number; y:number };
export type Handle = "move" | "nw" | "ne" | "sw" | "se";

const clamp=(n:number,a:number,b:number)=>Math.max(a,Math.min(b,Math.round(n)));

// The source is the input to this step, which may itself have been resized,
// rotated or cropped. Translate drag coordinates to source pixels only once.
export function frameOf(params:Values, bounds:Size): Rectangle {
  const width=clamp(Number(params.width)||bounds.width,1,bounds.width);
  const height=clamp(Number(params.height)||bounds.height,1,bounds.height);
  const right=bounds.width-width, bottom=bounds.height-height;
  const x=Number(params.x)||0, y=Number(params.y)||0;
  const gravity=params.gravity;
  if (gravity && !x && !y && typeof gravity==="string") {
    return {width,height,
      x:gravity.includes("right") ? right : gravity.includes("left") ? 0 : Math.floor(right/2),
      y:gravity.includes("bottom") ? bottom : gravity.includes("top") ? 0 : Math.floor(bottom/2)};
  }
  return {width,height,x:clamp(x,0,right),y:clamp(y,0,bottom)};
}

export function centered(bounds:Size,ratio:number):Rectangle {
  const {width:w,height:h}=bounds;
  return frameOf({width:ratio?Math.max(1,Math.floor(h*ratio)):w,
    height:ratio?Math.max(1,Math.floor(w/ratio)):h,gravity:"center"},bounds);
}

export function dragFrame(rect:Rectangle,bounds:Size,handle:Handle,dx:number,dy:number):Rectangle {
  const {x,y,width,height}=rect;
  if (handle==="move") return {...rect,x:clamp(x+dx,0,bounds.width-width),y:clamp(y+dy,0,bounds.height-height)};
  const left=handle[1]==="w"?clamp(x+dx,0,x+width-1):x;
  const right=handle[1]==="e"?clamp(x+width+dx,x+1,bounds.width):x+width;
  const top=handle[0]==="n"?clamp(y+dy,0,y+height-1):y;
  const bottom=handle[0]==="s"?clamp(y+height+dy,y+1,bounds.height):y+height;
  return {x:left,y:top,width:right-left,height:bottom-top};
}
