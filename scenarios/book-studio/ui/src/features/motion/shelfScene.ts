/**
 * The Rive side of the bookshelf. The host owns layout (features/bookshelf/
 * shelfLayout.ts) and passes rectangles in CSS px; the `shelf` scene draws
 * books and boards as objects and flies a book whenever its `x` or `y`
 * changes. Contract: ui/motion/README.md ("Shelf: contract").
 */
import type { Rive, ViewModel, ViewModelInstance, ViewModelInstanceList } from "@rive-app/canvas";

import type { RiveRuntime } from "./riveRuntime";

export interface SceneRect { x: number; y: number; w: number; h: number; depth: number }
export interface SceneBoard { x: number; y: number; width: number }
export interface SceneBook {
  key: string;
  coverUrl: string;
  rect: SceneRect;
  isProof: boolean;
  /** Fallback spine colour as #rrggbb, used when the cover's edge cannot be sampled. */
  spine: string | null;
}
export type ShelfThemeName = "light" | "dark";

type Argb = readonly [number, number, number, number];

/** The scene's designed theme values (ARGB). Proof marks stay dark in both: they are printed on paper. */
const THEMES: Record<ShelfThemeName, Record<string, number>> = {
  light: { boardTop: 0xffe6e3dd, boardFront: 0xffd3d0c9, boardEdge: 0x59141414, shadow: 0x6b000000, pageLine: 0x24000000, sideShade: 0x2e000000, ink: 0xff17191d, accent: 0xff17191d, proofInk: 0xff17191d },
  dark: { boardTop: 0xff2c2b28, boardFront: 0xff1f1e1c, boardEdge: 0x59edebe6, shadow: 0xa6000000, pageLine: 0x2e000000, sideShade: 0x47000000, ink: 0xffedebe6, accent: 0xffedebe6, proofInk: 0xff17191d },
};
const PAPER: Record<ShelfThemeName, Argb> = { light: [0xff, 0xf4, 0xf1, 0xea], dark: [0xff, 0xee, 0xeb, 0xe3] };
const DEFAULT_SPINE: Argb = [0xff, 0x6e, 0x6a, 0x62];
const STAGGER_MS = 55;
const STAGGER_TOTAL_MS = 700;
const BOARD_RETIRE_MS = 260;
const SPINE_SHADE = 0.86;
/** A book grows to about 1.2 times its size in flight; keep that much resolution in hand. */
const FLIGHT_SCALE_ROOM = 1.25;

function sameRect(a: SceneRect, b: SceneRect): boolean {
  return a.x === b.x && a.y === b.y && a.w === b.w && a.h === b.h && a.depth === b.depth;
}

function setNumber(instance: ViewModelInstance, name: string, value: number) {
  const property = instance.number(name);
  if (property) property.value = value;
}

function setBoolean(instance: ViewModelInstance, name: string, value: boolean) {
  const property = instance.boolean(name);
  if (property) property.value = value;
}

function setRect(instance: ViewModelInstance, rect: SceneRect) {
  // Size first: writing x or y is what starts the flight.
  setNumber(instance, "w", rect.w);
  setNumber(instance, "h", rect.h);
  setNumber(instance, "depth", rect.depth);
  setNumber(instance, "x", rect.x);
  setNumber(instance, "y", rect.y);
}

function hexToArgb(hex: string | null): Argb | null {
  const match = hex ? /^#?([0-9a-f]{6})$/i.exec(hex.trim()) : null;
  if (!match?.[1]) return null;
  const value = Number.parseInt(match[1], 16);
  return [0xff, (value >> 16) & 0xff, (value >> 8) & 0xff, value & 0xff];
}

/** The spine cloth: the average colour of the cover's left edge, a touch darker. */
async function sampleSpine(bytes: Uint8Array<ArrayBuffer>): Promise<Argb | null> {
  if (typeof createImageBitmap !== "function" || typeof OffscreenCanvas !== "function") return null;
  try {
    const bitmap = await createImageBitmap(new Blob([bytes]));
    const context = new OffscreenCanvas(1, 1).getContext("2d");
    if (!context) { bitmap.close(); return null; }
    context.drawImage(bitmap, 0, 0, Math.max(2, Math.round(bitmap.width / 25)), bitmap.height, 0, 0, 1, 1);
    const [red = 0, green = 0, blue = 0] = context.getImageData(0, 0, 1, 1).data;
    bitmap.close();
    return [0xff, Math.round(red * SPINE_SHADE), Math.round(green * SPINE_SHADE), Math.round(blue * SPINE_SHADE)];
  } catch {
    return null;
  }
}

/**
 * The canvas runtime draws a downscaled image without filtering, so a large
 * cover shown small breaks up its thin type. Resample once with the browser's
 * high-quality filter to about the largest size the cover is drawn at.
 */
async function resampleCover(bytes: Uint8Array<ArrayBuffer>, drawnHeight: number): Promise<Uint8Array<ArrayBuffer>> {
  if (typeof createImageBitmap !== "function" || typeof OffscreenCanvas !== "function") return bytes;
  try {
    const source = await createImageBitmap(new Blob([bytes]));
    const height = Math.ceil(drawnHeight * Math.max(1, window.devicePixelRatio || 1) * FLIGHT_SCALE_ROOM);
    if (source.height <= height) { source.close(); return bytes; }
    const scaled = await createImageBitmap(source, {
      resizeWidth: Math.max(1, Math.round((source.width * height) / source.height)),
      resizeHeight: height,
      resizeQuality: "high",
    });
    source.close();
    const surface = new OffscreenCanvas(scaled.width, scaled.height);
    surface.getContext("2d")?.drawImage(scaled, 0, 0);
    scaled.close();
    return new Uint8Array(await (await surface.convertToBlob({ type: "image/png" })).arrayBuffer());
  } catch {
    return bytes;
  }
}

interface LiveBook { instance: ViewModelInstance; rect: SceneRect }

export class ShelfScene {
  private readonly rive: Rive;
  private readonly root: ViewModelInstance;
  private readonly bookModel: ViewModel;
  private readonly boardModel: ViewModel;
  private readonly bookList: ViewModelInstanceList;
  private readonly boardList: ViewModelInstanceList;
  private readonly books = new Map<string, LiveBook>();
  private readonly pending = new Set<string>();
  private order: string[] = [];
  private boards: ViewModelInstance[] = [];
  private flightTimers: number[] = [];
  private boardTimers: number[] = [];
  private latest = new Map<string, SceneRect>();
  private additions: Promise<void> = Promise.resolve();
  private paper: Argb = PAPER.light;
  private disposed = false;

  private constructor(private readonly runtime: RiveRuntime, rive: Rive) {
    const root = rive.viewModelInstance;
    const bookModel = rive.viewModelByName("Book");
    const boardModel = rive.viewModelByName("Board");
    const bookList = root?.list("books");
    const boardList = root?.list("boards");
    if (!root || !bookModel || !boardModel || !bookList || !boardList) throw new Error("The shelf scene does not match its contract");
    this.rive = rive;
    this.root = root;
    this.bookModel = bookModel;
    this.boardModel = boardModel;
    this.bookList = bookList;
    this.boardList = boardList;
  }

  static create(runtime: RiveRuntime, canvas: HTMLCanvasElement, buffer: ArrayBuffer, stateMachine: string): Promise<ShelfScene> {
    return new Promise((resolve, reject) => {
      const rive: Rive = new runtime.Rive({
        buffer,
        canvas,
        autoplay: true,
        autoBind: true,
        stateMachine,
        enableSettling: true,
        layout: new runtime.Layout({ fit: runtime.Fit.Layout, alignment: runtime.Alignment.TopLeft }),
        onLoad: () => {
          try {
            rive.resizeDrawingSurfaceToCanvas();
            resolve(new ShelfScene(runtime, rive));
          } catch (error) {
            rive.cleanup();
            reject(error instanceof Error ? error : new Error(String(error)));
          }
        },
        onLoadError: () => { reject(new Error("The shelf scene failed to load")); },
      });
    });
  }

  resize(): void {
    if (!this.disposed) this.rive.resizeDrawingSurfaceToCanvas();
  }

  setTheme(name: ShelfThemeName): void {
    for (const [key, argb] of Object.entries(THEMES[name])) {
      const property = this.root.color(key);
      if (property) property.value = argb;
    }
    this.paper = PAPER[name];
    for (const book of this.books.values()) book.instance.color("paperColor")?.argb(...this.paper);
  }

  /**
   * Make the scene match the shelf. New books fade in where they stand and
   * removed ones leave. Books that stay either fly to their new rectangle
   * (`fly`: the arrangement changed) or jump to it (a resize, or a cover's
   * proportions arriving).
   */
  sync(wanted: readonly SceneBook[], boards: readonly SceneBoard[], fly: boolean): void {
    if (this.disposed) return;
    const keep = new Set(wanted.map((book) => book.key));
    for (const key of [...this.books.keys()]) if (!keep.has(key)) this.removeBook(key);

    const rects = new Map<string, SceneRect>();
    this.latest = rects;
    for (const book of wanted) {
      rects.set(book.key, book.rect);
      if (!this.books.has(book.key) && !this.pending.has(book.key)) this.addBook(book);
    }
    if (fly) {
      this.setBoards(boards);
      this.regroup(rects);
    } else {
      this.snap(rects, boards);
    }
  }

  setHovered(key: string, hovered: boolean): void {
    const book = this.books.get(key);
    if (book) setBoolean(book.instance, "hovered", hovered);
  }

  dispose(): void {
    if (this.disposed) return;
    this.disposed = true;
    this.clearFlight();
    for (const timer of this.boardTimers) window.clearTimeout(timer);
    this.rive.cleanup();
  }

  /**
   * Covers decode in parallel, but rows are added in the order they were asked
   * for: a later row paints on top, so adding each book when its own decode
   * happened to finish would change the paint order from load to load.
   */
  private addBook(book: SceneBook): void {
    this.pending.add(book.key);
    const prepared = this.prepareCover(book);
    this.additions = this.additions.then(async () => {
      const cover = await prepared;
      try {
        if (this.disposed || !this.pending.has(book.key)) { cover?.image.unref(); return; }
        if (!cover) return;
        const instance = this.bookModel.instance();
        // The shelf may have been re-laid while the cover was loading.
        const rect = this.latest.get(book.key) ?? book.rect;
        setRect(instance, rect);
        instance.color("spineColor")?.argb(...cover.spine);
        instance.color("paperColor")?.argb(...this.paper);
        setBoolean(instance, "isProof", book.isProof);
        const property = instance.image("cover");
        if (property) property.value = cover.image;
        cover.image.unref(); // the view model holds its own reference
        this.bookList.addInstance(instance);
        this.books.set(book.key, { instance, rect });
        this.order.push(book.key);
      } finally {
        this.pending.delete(book.key);
      }
    });
  }

  /** Fetch, sample and decode one cover. Null when it cannot be used; the DOM layer keeps drawing that book. */
  private async prepareCover(book: SceneBook): Promise<{ image: Awaited<ReturnType<RiveRuntime["decodeImage"]>>; spine: Argb } | null> {
    try {
      const response = await fetch(book.coverUrl, { credentials: "same-origin" });
      if (!response.ok) return null;
      const bytes = new Uint8Array(await response.arrayBuffer());
      const spine = (await sampleSpine(bytes)) ?? hexToArgb(book.spine) ?? DEFAULT_SPINE;
      const image = await this.runtime.decodeImage(await resampleCover(bytes, book.rect.h));
      return { image, spine };
    } catch {
      return null;
    }
  }

  private removeBook(key: string): void {
    this.pending.delete(key);
    const book = this.books.get(key);
    if (!book) return;
    this.bookList.removeInstance(book.instance);
    this.books.delete(key);
    this.order = this.order.filter((item) => item !== key);
  }

  /** Reuse board rows in order (they glide), fade new ones in, fade surplus ones out before removing. */
  private setBoards(boards: readonly SceneBoard[]): void {
    const moving = (this.root.number("motion")?.value ?? 1) > 0;
    while (this.boards.length > boards.length) {
      const retired = this.boards.pop();
      if (!retired) break;
      setBoolean(retired, "retired", true);
      this.boardTimers.push(window.setTimeout(() => { if (!this.disposed) this.boardList.removeInstance(retired); }, moving ? BOARD_RETIRE_MS : 0));
    }
    boards.forEach((board, index) => {
      const existing = this.boards[index];
      const instance = existing ?? this.boardModel.instance();
      setNumber(instance, "x", board.x);
      setNumber(instance, "y", board.y);
      setNumber(instance, "width", board.width);
      if (!existing) {
        this.boardList.addInstance(instance);
        this.boards.push(instance);
      }
    });
  }

  /** Staggered writes in the reading order of the targets; only books whose rectangle changed take part. */
  private regroup(rects: ReadonlyMap<string, SceneRect>): void {
    this.clearFlight();
    const movers = [...rects.entries()]
      .filter(([key, rect]) => { const book = this.books.get(key); return book !== undefined && !sameRect(book.rect, rect); })
      .sort((a, b) => a[1].y - b[1].y || a[1].x - b[1].x);
    // Movers paint above the books that stay, later departures on top.
    const moving = new Set(movers.map(([key]) => key));
    this.reorder([...this.order.filter((key) => !moving.has(key)), ...movers.map(([key]) => key)]);
    const step = Math.min(STAGGER_MS, STAGGER_TOTAL_MS / Math.max(1, movers.length - 1));
    movers.forEach(([key, rect], index) => {
      const book = this.books.get(key);
      if (!book) return;
      book.rect = rect;
      const apply = () => { if (!this.disposed) setRect(book.instance, rect); };
      if (index === 0) apply();
      else this.flightTimers.push(window.setTimeout(apply, Math.round(index * step)));
    });
  }

  /** Re-lay everything with no motion: a resize is not a regroup. */
  private snap(rects: ReadonlyMap<string, SceneRect>, boards: readonly SceneBoard[]): void {
    this.clearFlight();
    const motion = this.root.number("motion");
    const previous = motion?.value ?? 1;
    if (motion) motion.value = 0;
    this.setBoards(boards);
    for (const [key, rect] of rects) {
      const book = this.books.get(key);
      if (!book || sameRect(book.rect, rect)) continue;
      book.rect = rect;
      setRect(book.instance, rect);
    }
    // Restore after the scene has advanced a frame with the snapped values.
    requestAnimationFrame(() => requestAnimationFrame(() => { if (!this.disposed && motion) motion.value = previous || 1; }));
  }

  private reorder(keys: readonly string[]): void {
    keys.forEach((key, index) => {
      const current = this.order.indexOf(key);
      if (current === index || current < 0) return;
      this.bookList.swap(index, current);
      const displaced = this.order[index];
      if (displaced === undefined) return;
      this.order[index] = key;
      this.order[current] = displaced;
    });
  }

  /** Cancel staggered writes that have not happened yet; each book's latest rectangle is applied by the caller. */
  private clearFlight(): void {
    for (const timer of this.flightTimers) window.clearTimeout(timer);
    this.flightTimers = [];
  }
}
