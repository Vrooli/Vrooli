import type { HouseSpec, NoteSpec, RoomSpec, View, World } from "@vrooli/house-world";
import { createContext, useContext, useEffect, useRef } from "react";

export type HousePackage = Pick<typeof import("@vrooli/house-world"), "houses" | "places" | "kinds"> & typeof import("@vrooli/house-world/react");

/** What a screen wants the picture to show. Leaving the screen takes it back. */
export interface Scene {
  view?: View;
  /** Rooms in a gold frame. */
  spot?: string[];
  /** The other rooms go quiet. */
  only?: boolean;
  /** An app that is not here yet, drawn where it would go. */
  preview?: RoomSpec;
  /** Another house than the one that stands here, for as long as this screen is open. */
  house?: Pick<HouseSpec, "shape" | "rooms">;
  /** The stars of the constellation. */
  stars?: boolean;
  /** What the computer itself has, beside the house. */
  annex?: boolean;
  /** What was found, written where it stands. The page says the same. */
  notes?: NoteSpec[];
  /** A balloon goes by. */
  balloon?: boolean;
  /** The doors are shut. */
  closed?: boolean;
  /** No light is on. */
  dark?: boolean;
}

interface PictureApi {
  /** Absent while it loads, and for good when it cannot load. Every screen works without it. */
  house?: HousePackage;
  /** It will not come any more. */
  missing: boolean;
  world: World | null;
  setWorld: (world: World | null) => void;
  scene: Scene;
  setScene: (scene: Scene) => void;
}

export const NOTHING: Scene = {};
export const PictureContext = createContext<PictureApi | undefined>(undefined);

export function usePicture(): PictureApi {
  const picture = useContext(PictureContext);
  if (!picture) throw new Error("usePicture needs a PictureProvider above it");
  return picture;
}

/** Say what the picture should show for as long as this screen is open. */
export function useScene(scene: Scene): void {
  const { setScene } = usePicture();
  // New object literals are common. Publish the current typed scene only
  // when its contents change, without round-tripping through JSON.
  const key = JSON.stringify(scene);
  const latest = useRef(scene);
  useEffect(() => { latest.current = scene; }, [scene]);
  useEffect(() => {
    setScene(latest.current);
    return () => { setScene(NOTHING); };
  }, [key, setScene]);
}
