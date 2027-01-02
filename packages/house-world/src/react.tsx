/** The two React pieces: the house as an element, and one thumbnail. React is an optional peer. */
import { useEffect, useRef, useState, type CSSProperties } from 'react';
import { createWorld, flatThumbnail } from './index.js';
import type { HouseSpec, Inset, Pick, ThumbSpec, View, World, WorldOptions } from './types.js';

export interface HouseWorldProps {
  house: HouseSpec;
  view?: View;
  highlight?: string[];
  dimOthers?: boolean;
  panel?: Inset;
  reducedMotion?: boolean;
  labels?: WorldOptions['labels'];
  onPick(pick: Pick): void;
  onHover?: WorldOptions['onHover'];
  onPlan?: WorldOptions['onPlan'];
  /** The world itself, for what is not a prop: `send`, `travel`, `celebrate`, thumbnails. `null` on the way out. */
  onWorld?(world: World | null): void;
  className?: string;
  style?: CSSProperties;
}

const FRONT: View = { at: 'front' };

/** Fills its own box. Give the element a size. */
export function HouseWorld(props: HouseWorldProps) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const [world, setWorld] = useState<World | null>(null);
  const latest = useRef(props);
  latest.current = props;

  useEffect(() => {
    const first = latest.current;
    const made = createWorld(canvas.current!, {
      onPick: (p) => latest.current.onPick(p),
      onHover: (p) => latest.current.onHover?.(p),
      onPlan: (p) => latest.current.onPlan?.(p),
      panel: first.panel,
      reducedMotion: first.reducedMotion,
      labels: first.labels,
    });
    setWorld(made);
    latest.current.onWorld?.(made);
    return () => {
      latest.current.onWorld?.(null);
      made.dispose();
      setWorld(null);
    };
  }, []);

  const { house, view = FRONT, highlight, dimOthers, panel, reducedMotion } = props;
  const viewKey = JSON.stringify(view);
  const litKey = JSON.stringify([highlight ?? [], dimOthers ?? false]);
  useEffect(() => world?.setHouse(house), [world, house]);
  useEffect(() => world?.look(view), [world, viewKey]);
  useEffect(() => world?.highlight(highlight ?? [], { dimOthers }), [world, litKey]);
  useEffect(() => {
    if (panel) world?.setPanel(panel);
  }, [world, panel?.left, panel?.bottom, panel?.top]);
  useEffect(() => {
    if (reducedMotion !== undefined) world?.setReducedMotion(reducedMotion);
  }, [world, reducedMotion]);

  return (
    <div className={props.className} style={{ position: 'relative', ...props.style }}>
      <canvas ref={canvas} style={{ position: 'absolute', inset: 0, width: '100%', height: '100%' }} />
    </div>
  );
}

export interface ThumbProps {
  /** Without a world the picture is drawn flat. */
  world?: World | null;
  thumb: ThumbSpec;
  width: number;
  height: number;
  className?: string;
}

/** Decoration: put the name next to it as text. */
export function Thumb({ world, thumb, width, height, className }: ThumbProps) {
  const [picture, setPicture] = useState<ImageBitmap | string | null>(null);
  const canvas = useRef<HTMLCanvasElement>(null);
  const key = JSON.stringify(thumb);

  useEffect(() => {
    let current = true;
    const scale = Math.min(2, globalThis.devicePixelRatio || 1);
    const [w, h] = [Math.round(width * scale), Math.round(height * scale)];
    if (!world) setPicture(flatThumbnail(thumb, w, h));
    else
      void world.thumbnail(thumb, w, h).then((made) => {
        if (current) setPicture(made);
      });
    return () => {
      current = false;
    };
  }, [world, key, width, height]);

  useEffect(() => {
    if (!picture || typeof picture === 'string' || !canvas.current) return;
    canvas.current.width = picture.width;
    canvas.current.height = picture.height;
    canvas.current.getContext('2d')?.drawImage(picture, 0, 0);
  }, [picture]);

  const style = { width, height, display: 'block' };
  if (typeof picture === 'string') return <img className={className} style={style} src={picture} alt="" />;
  return <canvas ref={canvas} className={className} style={style} aria-hidden="true" />;
}
