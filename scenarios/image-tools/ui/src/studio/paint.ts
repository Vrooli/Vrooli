interface Point {x:number;y:number}
export type Stroke = { points: Point[]; diameter: number; erase: boolean } | "invert";
export interface Paint {
  strokes: Stroke[];
  diameter: number;
  erase: boolean;
  base?: string;
  sketch?: boolean;
}
export const newPaint = (base?:string, sketch?:boolean): Paint => ({strokes:[],diameter:sketch ? 6 : 38,erase:false,base,sketch});
