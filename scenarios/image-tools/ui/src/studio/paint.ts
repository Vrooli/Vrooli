interface Point {x:number;y:number}
export type Stroke = { points: Point[]; diameter: number; erase: boolean } | "invert";
export interface Paint {
  strokes: Stroke[];
  undone?: Stroke[];
  saving?: boolean;
  diameter: number;
  erase: boolean;
  base?: string;
  sketch?: boolean;
}
export const newPaint = (base?:string, sketch?:boolean): Paint => ({strokes:[],diameter:sketch ? 6 : 38,erase:false,base,sketch});

export function changeStroke(paint:Paint, redo=false):Paint {
  const {strokes,undone=[]}=paint;
  const mark=redo ? undone.at(-1) : strokes.at(-1);
  if (paint.saving || !mark) return paint;
  return redo ? {...paint,strokes:[...strokes,mark],undone:undone.slice(0,-1)} :
    {...paint,strokes:strokes.slice(0,-1),undone:[...undone,mark]};
}
