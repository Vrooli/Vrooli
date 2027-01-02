import {
  AlignJustify, Aperture, ArrowUpRight, Pill, Blend, BookImage, Box, Brush, Copy, Crop, Cuboid, Eraser, Film, FlipHorizontal2,
  Focus, Frame, Grid2X2, Grip, Image, ImagePlus, Info, Layers, Maximize, MessageSquare, Minimize, PaintBucket, Pen, PenTool, Pipette,
  Plus, Redo2, RotateCw, ScanText, Scissors, Search, Shapes, Shirt, Sparkles, Split, Square, Stamp, Sun, Tag, Type, Users, Waves,
  Wand2, Accessibility, type LucideIcon,
} from "lucide-react";

const icons: Record<string, LucideIcon> = {
  light: Sun, crop: Crop, fix: Pill, change: Wand2, effect: Grip, all: Grid2X2, add: Plus,
  ink: PaintBucket, look: Aperture, drop: Pipette, eraser: Eraser, brush: Brush, plus: Plus, spark: Sparkles, copy: Copy, say: MessageSquare,
  wider: Maximize, scissors: Scissors, photos: Image, shirt: Shirt, grid: Grip, pose: Accessibility, split: Split, size: Minimize,
  wand: Wand2, detail: Focus, mend: Pill, people: Users, apart: Layers, depth: Cuboid, cube: Box, read: ScanText, info: Info, find: Search,
  tag: Tag, text: Type, outline: Square, out: ArrowUpRight, curve: PenTool, before: Blend, wave: Waves, lines: AlignJustify,
  flip: FlipHorizontal2, book: BookImage, film: Film, redo: Redo2, made: ImagePlus, rotate: RotateCw, stamp: Stamp, sketch: Pen, frame: Frame,
};

export function ToolIcon({icon, size = 18}: {icon: string; size?: number}) {
  const Icon = icons[icon] ?? Shapes;
  return <Icon size={size} strokeWidth={1.65} aria-hidden="true" />;
}
